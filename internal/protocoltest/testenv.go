package protocoltest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/tingly-dev/tingly-box/ai"
	"github.com/tingly-dev/tingly-box/internal/appconfig"
	serverconfig "github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/guardrails"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/protocol/sse"
	"github.com/tingly-dev/tingly-box/internal/protocolserver/servertool"
	"github.com/tingly-dev/tingly-box/internal/server"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// TestEnv wires a real gateway Server (with the full transform pipeline) to a
// VirtualServer (mock provider). It manages config, routing rules, and provides
// SendAs() for full round-trip testing.
//
// **Routing Architecture**:
//
//	Client Request → Gateway (/tingly/{scenario}/v1/...)
//	              → Protocol Transform
//	              → Provider Request (virtual-server-url/v1/...)
//	              → VirtualServer (mock provider response)
//
// The gateway handles /tingly/{scenario}/v1/... routes, transforms the request
// to provider format, and forwards to the virtual server which speaks provider
// native APIs (/v1/chat/completions, /v1/messages, etc.).
type TestEnv struct {
	appConfig     *appconfig.AppConfig
	gateway       *server.Server   // the gateway instance behind gatewayServer
	gatewayServer *httptest.Server // real HTTP server; every request traverses it
	virtual       *VirtualServer
	modelToken    string
	client        Client // driver used by sendModel (default: raw HTTP)

	mu          sync.Mutex
	routeModels map[string]string // key → requestModel
	setupRoutes map[string]bool   // track which routes have been set up
	rootDir     string            // temp dir holding the config dir, removed on Close
	srv         *server.Server    // gateway internals for test-only helpers (record sink flush)
}

// FlushRecordSinks force-flushes the recording sinks of the given scenarios
// so buffered obs records land on disk. Recording tests call this after
// driving traffic instead of waiting out the batch flush interval. Uses the
// gateway's existing exported sink accessor: a cached sink is returned
// regardless of the mode argument, and the empty mode never creates one.
func (env *TestEnv) FlushRecordSinks(ctx context.Context, scenarios ...typ.RuleScenario) {
	if env.srv == nil {
		return
	}
	for _, sc := range scenarios {
		if sink := env.srv.GetOrCreateScenarioSink(sc, ""); sink != nil {
			_ = sink.ForceFlush(ctx)
		}
	}
}

// TestEnvOption is a functional option for configuring TestEnv.
type TestEnvOption func(*testEnvConfig)

type testEnvConfig struct {
	recordDir             string
	mcpConfig             *typ.MCPRuntimeConfig
	guardrailsRuntime     *guardrails.Guardrails
	servertools           []servertool.ToolProvider
	client                Client
	unknownModelMaxTokens int
}

// NewTestEnvOptionWithUnknownModelMaxTokens opts the env into the
// unknown_model_max_tokens fallback cap. The virtual test model is not in the
// catalog, so suites that assert on a concrete model limit (the output-limit
// and thinking×limit matrices) need this to give it an effective limit.
func NewTestEnvOptionWithUnknownModelMaxTokens(maxTokens int) TestEnvOption {
	return func(cfg *testEnvConfig) { cfg.unknownModelMaxTokens = maxTokens }
}

// NewTestEnvOptionWithRecordDir creates an option to set the record directory.
// If empty, recording is disabled.
func NewTestEnvOptionWithRecordDir(dir string) TestEnvOption {
	return func(cfg *testEnvConfig) {
		cfg.recordDir = dir
	}
}

// NewTestEnvOptionWithMCPConfig seeds real remote MCP sources before gateway startup.
func NewTestEnvOptionWithMCPConfig(config *typ.MCPRuntimeConfig) TestEnvOption {
	return func(cfg *testEnvConfig) { cfg.mcpConfig = config }
}

// NewTestEnvOptionWithGuardrails enables the Guardrails extension for the
// global scenario and injects runtime into the real gateway server.
func NewTestEnvOptionWithGuardrails(runtime *guardrails.Guardrails) TestEnvOption {
	return func(cfg *testEnvConfig) {
		cfg.guardrailsRuntime = runtime
	}
}

// NewTestEnvOptionWithServertoolProviders registers in-process server tools
// (see EchoServertoolProvider) so the gateway
// injects and executes them.
func NewTestEnvOptionWithServertoolProviders(providers ...servertool.ToolProvider) TestEnvOption {
	return func(cfg *testEnvConfig) {
		cfg.servertools = append(cfg.servertools, providers...)
	}
}

// NewTestEnvOptionWithClient creates an option to set the client driver used
// for sending requests through the gateway. Defaults to the raw HTTP client.
func NewTestEnvOptionWithClient(c Client) TestEnvOption {
	return func(cfg *testEnvConfig) {
		cfg.client = c
	}
}

// enterpriseKeyPair holds a generated key pair's PEM encoding.
// sync.OnceValues only returns two values, so the pair rides in one struct
// alongside the error.
type enterpriseKeyPair struct {
	private, public []byte
}

// preseedKeys generates one RSA-2048 enterprise-context key pair per process
// and reuses it for every harness env. Generation is the expensive part
// (~100-600ms of prime search); the harness boots one env per scenario per
// section, so paying that cost once instead of per-env is the whole point.
// Deliberately process-cached and shared: the key never leaves the process's
// own temp dirs, and no harness assertion depends on envs having distinct
// keys.
//
// sync.OnceValues caches a generation failure permanently, not just the
// success value — a transient rand.Reader/OS failure on the first call would
// poison every env for the rest of the process, where previously each env
// generated (and could fail) independently. Accepted: the only realistic
// failure mode is entropy-source exhaustion, which isn't something a retry
// would recover from either.
var preseedKeys = sync.OnceValues(func() (enterpriseKeyPair, error) {
	private, public, err := serverconfig.GenerateEnterpriseContextPEMs()
	return enterpriseKeyPair{private, public}, err
})

// preseedEnterpriseContextKeys writes the process-cached key pair into
// configDir's enterprise-context key slots, so config creation
// (ensureEnterpriseContextRS256KeyPair) finds them already on disk and skips
// generating its own. configDir is always a just-created os.MkdirTemp result
// here, so the slots are never already populated — no existence check needed.
//
// This lives in the harness, not internal/config: it exists purely to
// amortize a cost the harness's "one fresh config dir per env" pattern
// creates, and production configs never call it (they generate once and
// reuse the key from disk). internal/config only exports the generic
// generate/write/path primitives; the caching policy is harness-only
// knowledge.
func preseedEnterpriseContextKeys(configDir string) error {
	keys, err := preseedKeys()
	if err != nil {
		return err
	}
	privatePath, publicPath := serverconfig.EnterpriseContextKeyPaths(configDir)
	return serverconfig.WriteEnterpriseContextKeys(privatePath, publicPath, keys.private, keys.public)
}

// gatewayCore is the shared skeleton every single-process harness env builds
// on: a temp config dir, an app config, a real gateway httptest.Server, and a
// VirtualServer mock provider. TestEnv (matrix/flags) and AgentTestEnv
// (replay/agent) both assemble from it, so the boot sequence exists once.
type gatewayCore struct {
	rootDir    string // temp dir holding configDir and the server's "<config dir>-project" sibling; removed on close
	configDir  string
	appConfig  *appconfig.AppConfig
	server     *server.Server
	gateway    *httptest.Server
	srv        *server.Server // the gateway behind `gateway`, for test-only internals (record sink flush)
	virtual    *VirtualServer
	modelToken string
}

// newGatewayCore boots the skeleton. configure (optional) runs after the app
// config exists but before the server is created, for settings the server
// reads at construction time (e.g. the MCP extension flag).
func newGatewayCore(dirPattern string, configure func(*appconfig.AppConfig), serverOpts ...server.ServerOption) (*gatewayCore, error) {
	// The config dir sits one level down in its own temp dir: the server puts
	// embedded Projects' data beside the config dir ("<config dir>-project",
	// config.DefaultProjectsDir), so removing only the config dir would leave
	// that sibling behind in TMPDIR for every env.
	rootDir, err := os.MkdirTemp("", dirPattern)
	if err != nil {
		return nil, fmt.Errorf("create temp config dir: %w", err)
	}
	configDir := filepath.Join(rootDir, "config")
	if err := os.Mkdir(configDir, 0o755); err != nil {
		os.RemoveAll(rootDir)
		return nil, fmt.Errorf("create temp config dir: %w", err)
	}

	// Pre-seed the enterprise-context RSA key pair from a process-level cache:
	// key generation is the single most expensive step of a config boot
	// (~100-600ms of prime search), and the harness boots one env per scenario
	// per section. Sharing one throwaway key across harness envs is deliberate.
	if err := preseedEnterpriseContextKeys(configDir); err != nil {
		os.RemoveAll(rootDir)
		return nil, fmt.Errorf("preseed enterprise keys: %w", err)
	}

	appConfig, err := appconfig.NewAppConfig(appconfig.WithConfigDir(configDir))
	if err != nil {
		os.RemoveAll(rootDir)
		return nil, fmt.Errorf("create app config: %w", err)
	}
	if configure != nil {
		configure(appConfig)
	}

	gatewayServer := server.NewServer(appConfig.GetGlobalConfig(), serverOpts...)
	ts := httptest.NewServer(gatewayServer.GetRouter())

	return &gatewayCore{
		rootDir:    rootDir,
		configDir:  configDir,
		appConfig:  appConfig,
		server:     gatewayServer,
		gateway:    ts,
		srv:        gatewayServer,
		virtual:    NewVirtualServerForCLI(),
		modelToken: appConfig.GetGlobalConfig().GetModelToken(),
	}, nil
}

// NewTestEnv creates a TestEnv with a fresh gateway config and a new
// VirtualServer, cleaned up via t.Cleanup. It is the testing.T wrapper over
// NewTestEnvForCLI — one construction path for both entry points.
func NewTestEnv(t *testing.T, opts ...TestEnvOption) *TestEnv {
	t.Helper()

	env, err := NewTestEnvForCLI(opts...)
	if err != nil {
		t.Fatalf("create test env: %v", err)
	}
	t.Cleanup(env.Close)
	return env
}

// clientOrDefault returns the configured client or the raw HTTP default.
func clientOrDefault(c Client) Client {
	if c != nil {
		return c
	}
	return NewHTTPClient()
}

// Close shuts down the gateway and virtual servers, releases the config's
// database handles, and removes the config directory. Closing the stores
// matters: e2e suites create hundreds of envs in one process, and an
// unclosed SQLite handle per env exhausts the fd limit. Safe to call more
// than once (t.Cleanup plus an explicit defer).
func (env *TestEnv) Close() {
	if env.gatewayServer != nil {
		env.gatewayServer.Close()
	}
	if env.gateway != nil {
		// NewServer starts the private virtual-model server; without this the
		// serving goroutine would outlive every env in the process.
		env.gateway.CloseMCPRuntime()
		env.gateway.CloseVirtualModelServer()
		// Stop never runs (the env never called Start), so close the
		// recording sinks here: a late export would recreate the record dir
		// after the caller removed it.
		env.gateway.CloseRecordSinks()
	}
	if env.virtual != nil {
		env.virtual.Close()
	}
	if env.appConfig != nil {
		_ = env.appConfig.GetGlobalConfig().CloseStores()
	}
	if env.rootDir != "" {
		os.RemoveAll(env.rootDir)
	}
}

// NewTestEnvForCLI creates a TestEnv without a testing.T.
// Resources must be cleaned up via an explicit Close() call.
func NewTestEnvForCLI(opts ...TestEnvOption) (*TestEnv, error) {
	cfg := &testEnvConfig{}
	for _, opt := range opts {
		opt(cfg)
	}

	var serverOpts []server.ServerOption
	if cfg.recordDir != "" {
		serverOpts = append(serverOpts, server.WithRecordDir(cfg.recordDir))
	}
	if cfg.guardrailsRuntime != nil {
		serverOpts = append(serverOpts, server.WithGuardrails(cfg.guardrailsRuntime))
	}
	if len(cfg.servertools) > 0 {
		serverOpts = append(serverOpts, server.WithServertoolProviders(cfg.servertools...))
	}

	core, err := newGatewayCore("pv-env-*", func(ac *appconfig.AppConfig) {
		if cfg.unknownModelMaxTokens > 0 {
			_ = ac.GetGlobalConfig().SetUnknownModelMaxTokens(cfg.unknownModelMaxTokens)
		}
		if cfg.mcpConfig != nil {
			_ = ac.GetGlobalConfig().SetToolConfig("mcp_runtime", cfg.mcpConfig)
		}
		if cfg.guardrailsRuntime != nil {
			_ = ac.GetGlobalConfig().SetScenarioFlag(typ.ScenarioGlobal, constant.ExtensionGuardrails, true)
		}
	}, serverOpts...)
	if err != nil {
		return nil, err
	}

	return &TestEnv{
		appConfig:     core.appConfig,
		gateway:       core.server,
		gatewayServer: core.gateway,
		virtual:       core.virtual,
		modelToken:    core.modelToken,
		client:        clientOrDefault(cfg.client),
		routeModels:   make(map[string]string),
		setupRoutes:   make(map[string]bool),
		rootDir:       core.rootDir,
		srv:           core.srv,
	}, nil
}

// GatewayURL returns the base URL of the real gateway HTTP server, for client
// drivers that speak real HTTP (SDKs, subprocess drivers).
func (env *TestEnv) GatewayURL() string { return env.gatewayServer.URL }

// ModelToken returns the gateway model token client drivers authenticate with.
func (env *TestEnv) ModelToken() string { return env.modelToken }

// VirtualURL returns the URL of the underlying virtual server.
func (env *TestEnv) VirtualURL() string { return env.virtual.URL() }

// VirtualCallCount returns the number of requests received by the virtual server.
func (env *TestEnv) VirtualCallCount() int { return env.virtual.CallCount() }

// SetupRoute configures a gateway rule that routes source protocol requests
// to the virtual server acting as a target protocol provider.
//
// The virtual server is pre-registered with the scenario's mock responses.
// If the route has already been set up, this is a no-op (idempotent).
//
// **Routing Flow**:
// 1. Client sends request to gateway: POST /tingly/{scenario}/v1/chat/completions
// 2. Gateway transforms request to provider format based on source protocol
// 3. Gateway forwards to provider: POST {virtualURL}/v1/chat/completions
// 4. VirtualServer (provider mock) returns pre-configured scenario response
//
// The provider's APIBase includes the /v1 suffix for OpenAI-style providers
// to match actual provider API structure.
func (env *TestEnv) SetupRoute(source, target protocol.APIType, s Scenario) {
	env.setupRouteCore(source, target, s, nil, nil)
}

// setupRouteCore wires the provider + rule for a (source, target, scenario)
// route. flags, when non-nil, is stamped onto the rule. providerFn, when
// non-nil, is applied to the built provider before registration — e.g.
// SetupCodexAssemblyRoute uses it to swap in an OAuth/Codex identity.
func (env *TestEnv) setupRouteCore(source, target protocol.APIType, s Scenario, flags *typ.RuleFlags, providerFn func(*typ.Provider)) {
	key := routeKey(source, target, s.Name)

	env.mu.Lock()
	if env.setupRoutes[key] {
		env.mu.Unlock()
		return
	}
	env.setupRoutes[key] = true
	env.mu.Unlock()

	env.virtual.RegisterScenario(s)

	virtualURL := env.virtual.URL()

	// Make provider UUID unique per source+target+scenario to avoid conflicts
	providerUUID := fmt.Sprintf("virtual-%s-%s-%s", source, target, s.Name)
	providerName := providerUUID // Use UUID as name for uniqueness

	providerModel := fmt.Sprintf("virtual-model-%s", s.Name)
	requestModel := fmt.Sprintf("pv-%s-to-%s-%s", source, target, s.Name)

	apiStyle := targetToAPIStyle(target)

	providerAPIBase := virtualURL
	if apiStyle == protocol.APIStyleOpenAI {
		providerAPIBase = virtualURL + "/v1"
	}

	provider := &typ.Provider{
		UUID:               providerName,
		Name:               providerName,
		APIBase:            providerAPIBase,
		APIStyle:           apiStyle,
		OpenAIEndpointMode: targetToOpenAIEndpointMode(target),
		Token:              "virtual-token",
		Enabled:            true,
		Timeout:            int64(constant.DefaultRequestTimeout),
	}
	if providerFn != nil {
		providerFn(provider)
	}
	_ = env.appConfig.AddProvider(provider)

	rule := newHarnessRule(requestModel, sourceToRuleScenario(source), requestModel, providerModel,
		harnessService(provider.UUID, providerModel))
	if flags != nil {
		rule.Flags = *flags
	}
	_ = env.appConfig.GetGlobalConfig().AddRequestConfig(rule)

	env.mu.Lock()
	env.routeModels[key] = requestModel
	env.mu.Unlock()
}

// SetupRouteWithFlags wires a route exactly like SetupRoute but stamps rule.Flags
// onto the gateway rule, so a request routed through it exercises the real
// flag-resolution and transform pipeline. Returns the request model to send to.
func (env *TestEnv) SetupRouteWithFlags(source, target protocol.APIType, s Scenario, flags typ.RuleFlags) string {
	env.setupRouteCore(source, target, s, &flags, nil)
	return env.findRouteModel(source, target, s.Name)
}

// SetupCodexAssemblyRoute wires a route to a provider flagged as Codex via
// OAuthDetail.Issuer rather than a literal APIBase match, so it can point at
// the VirtualServer instead of the real chatgpt.com host. Codex only speaks
// the streaming Responses API, so a non-streaming Anthropic request against
// it is answered from the upstream stream (upstream.Config.StreamOnly in
// serveAnthropicOnOpenAI) — the "nonstream client / stream upstream /
// assemble" cell, reachable because provider.IsCodexProvider() is decoupled
// from the literal dial target. (The mux also needs /codex/responses
// registered — see vmodel/benchmark/scenario_responder.go — since that's
// the path Codex's RoundTripper rewrites /v1/responses to.)
func (env *TestEnv) SetupCodexAssemblyRoute(source protocol.APIType, s Scenario) {
	target := protocol.TypeOpenAIResponses
	env.setupRouteCore(source, target, s, nil, func(p *typ.Provider) {
		// Only the auth shape needs to change from setupRouteCore's plain
		// token to an OAuth/Codex identity — APIBase/APIStyle/EndpointMode
		// are already right for an OpenAIResponses target.
		p.UUID = fmt.Sprintf("virtual-codex-%s-%s", source, s.Name)
		p.Name = p.UUID
		p.Token = ""
		p.AuthType = typ.AuthTypeOAuth
		p.OAuthDetail = &typ.OAuthDetail{
			Issuer:      ai.IssuerCodex,
			AccessToken: "virtual-codex-token",
		}
	})
}

// SendAs sends a request to the gateway as the given source protocol,
// using the request model configured by SetupRoute, and returns the parsed result.
//
// Streaming requests use the real httptest.Server (env.gatewayServer) because
// httptest.ResponseRecorder does not support Gin's streaming/SSE machinery.
// Non-streaming requests use the recorder for simplicity.
func (env *TestEnv) SendAs(t *testing.T, source, target protocol.APIType, s Scenario, streaming bool) *RoundTripResult {
	t.Helper()

	requestModel := env.findRouteModel(source, target, s.Name)
	if requestModel == "" {
		t.Fatalf("no route configured for source=%s target=%s scenario=%s — call SetupRoute first", source, target, s.Name)
	}

	result, err := env.sendModel(source, target, s.Name, requestModel, streaming)
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	return result
}

// SendAsCLI sends a request to the gateway as the given source protocol,
// using the request model configured by SetupRoute, and returns the parsed result.
// This version is for CLI use and returns errors instead of calling t.Fatalf.
func (env *TestEnv) SendAsCLI(source, target protocol.APIType, s Scenario, streaming bool) (*RoundTripResult, error) {
	requestModel := env.findRouteModel(source, target, s.Name)
	if requestModel == "" {
		return nil, fmt.Errorf("no route configured for source=%s target=%s scenario=%s — call SetupRoute first", source, target, s.Name)
	}

	return env.sendModel(source, target, s.Name, requestModel, streaming)
}

// sendModel sends a request to the gateway as the given source protocol using
// an explicit request model, and parses the response into a RoundTripResult.
// It is the shared core behind SendAs / SendAsCLI and the idempotency harness,
// which needs to drive different models (baseline vs. round-trip) through the
// same gateway. The target/scenarioName arguments are response metadata only.
//
// Streaming requests use the real httptest.Server (env.gatewayServer) because
// httptest.ResponseRecorder does not support Gin's streaming/SSE machinery.
// Non-streaming requests use the recorder for simplicity.
func (env *TestEnv) sendModel(source, target protocol.APIType, scenarioName, requestModel string, streaming bool) (*RoundTripResult, error) {
	return env.client.Send(env, SendSpec{
		Source:       source,
		Target:       target,
		ScenarioName: scenarioName,
		RequestModel: requestModel,
		Streaming:    streaming,
		GatewayURL:   env.gatewayServer.URL,
		APIKey:       env.modelToken,
	})
}

// dispatch drives a single request through the gateway and parses the result.
// It is the shared core behind sendModel and the flag-behavior sender, so both
// exercise the identical gateway path; extraHeaders are applied on top of the
// default Content-Type / Authorization headers (nil for none).
//
// Both modes go over the real httptest.Server: an in-memory recorder would
// skip the HTTP transport (and its request contexts, write paths, timeouts),
// which has hidden real bugs — the same "diagnostics must traverse the real
// path" rule the debug module follows.
func (env *TestEnv) dispatch(source, target protocol.APIType, scenarioName, path string, body []byte, extraHeaders map[string]string, streaming bool) (*RoundTripResult, error) {
	result := &RoundTripResult{
		SourceProtocol: source,
		TargetProtocol: target,
		ScenarioName:   scenarioName,
		IsStreaming:    streaming,
	}

	req, err := http.NewRequest("POST", env.gatewayServer.URL+path, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("new request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+env.modelToken)
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("do request: %w", err)
	}
	defer resp.Body.Close()

	result.HTTPStatus = resp.StatusCode
	var parsed sse.ParsedResult
	if streaming {
		result.StreamEvents, result.RawBody = sse.ReadSSELines(resp.Body)
		parsed = assembleFromEvents(result.StreamEvents, sourceToStyle(source))
	} else {
		raw, err := io.ReadAll(resp.Body)
		if err != nil {
			return nil, fmt.Errorf("read response body: %w", err)
		}
		result.RawBody = raw
		parsed = parseFromJSON(raw, sourceToStyle(source))
	}
	fillFromParsedResult(result, parsed)
	classifyStreamEvents(result)

	return result, nil
}

// ─── helpers ──────────────────────────────────────────────────────────────────

func routeKey(source, target protocol.APIType, scenario string) string {
	return fmt.Sprintf("%s|%s|%s", source, target, scenario)
}

func (env *TestEnv) findRouteModel(source, target protocol.APIType, scenarioName string) string {
	env.mu.Lock()
	defer env.mu.Unlock()
	key := routeKey(source, target, scenarioName)
	return env.routeModels[key]
}

func buildRequest(source protocol.APIType, model string, streaming bool) (path string, body []byte) {
	switch source {
	case protocol.TypeAnthropicV1:
		return "/tingly/anthropic/v1/messages", mustMarshal(map[string]any{
			"model":      model,
			"max_tokens": 1024,
			"messages": []map[string]any{
				{"role": "user", "content": "What is the capital of France?"},
			},
			"stream": streaming,
		})
	case protocol.TypeAnthropicBeta:
		return "/tingly/anthropic/v1/messages?beta=true", mustMarshal(map[string]any{
			"model":      model,
			"max_tokens": 1024,
			"messages": []map[string]any{
				{"role": "user", "content": []map[string]any{
					{"type": "text", "text": "What is the capital of France?"},
				}},
			},
			"stream": streaming,
		})
	case protocol.TypeOpenAIChat:
		return "/tingly/openai/v1/chat/completions", mustMarshal(map[string]any{
			"model": model,
			"messages": []map[string]any{
				{"role": "user", "content": "What is the capital of France?"},
			},
			"stream": streaming,
		})
	case protocol.TypeOpenAIResponses:
		return "/tingly/openai/v1/responses", mustMarshal(map[string]any{
			"model": model,
			"input": []map[string]any{
				{"type": "message", "role": "user", "content": []map[string]any{
					{"type": "input_text", "text": "What is the capital of France?"},
				}},
			},
			"stream": streaming,
		})
	default:
		return "/tingly/openai/v1/chat/completions", mustMarshal(map[string]any{
			"model":    model,
			"messages": []map[string]any{{"role": "user", "content": "What is the capital of France?"}},
			"stream":   streaming,
		})
	}
}

func targetToAPIStyle(target protocol.APIType) protocol.APIStyle {
	switch target {
	case protocol.TypeAnthropicV1, protocol.TypeAnthropicBeta:
		return protocol.APIStyleAnthropic
	case protocol.TypeGoogle:
		return protocol.APIStyleGoogle
	case protocol.TypeOpenAIResponses:
		return protocol.APIStyleOpenAI // Responses API uses OpenAI style
	default:
		return protocol.APIStyleOpenAI
	}
}

// targetToOpenAIEndpointMode tells the gateway which OpenAI endpoint a provider
// exposes. Without this, ResolveOpenAIEndpoint falls back to chat for every
// OpenAI-style provider, so a target=openai_responses route would silently
// forward to /chat/completions instead of /responses. chat and responses are
// two distinct protocols; this makes the harness route to the right one.
// Non-OpenAI targets return the zero value (ignored for Anthropic/Google).
func targetToOpenAIEndpointMode(target protocol.APIType) ai.OpenAIEndpointMode {
	switch target {
	case protocol.TypeOpenAIResponses:
		return ai.EndpointModeResponses
	case protocol.TypeOpenAIChat:
		return ai.EndpointModeChat
	default:
		return ai.EndpointModeUnknown
	}
}

func sourceToRuleScenario(source protocol.APIType) typ.RuleScenario {
	switch source {
	case protocol.TypeAnthropicV1, protocol.TypeAnthropicBeta:
		return typ.ScenarioAnthropic
	default:
		return typ.ScenarioOpenAI
	}
}

func sourceToStyle(source protocol.APIType) protocol.APIStyle {
	switch source {
	case protocol.TypeAnthropicV1, protocol.TypeAnthropicBeta:
		return protocol.APIStyleAnthropic
	case protocol.TypeOpenAIResponses:
		return protocol.APIStyleOpenAI // Responses API uses OpenAI style
	default:
		return protocol.APIStyleOpenAI
	}
}

func parseFromJSON(raw []byte, style protocol.APIStyle) sse.ParsedResult {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return sse.ParsedResult{}
	}
	var r *sse.ParsedResult
	switch style {
	case protocol.APIStyleOpenAI:
		// Check if this is a Responses API response by looking for "output" field
		if _, hasOutput := m["output"]; hasOutput {
			r = sse.ParseOpenAIResponsesResult(m)
		} else {
			r = sse.ParseOpenAIChatResult(m)
		}
	case protocol.APIStyleAnthropic:
		r = sse.ParseAnthropicResult(m)
	case protocol.APIStyleGoogle:
		r = sse.ParseGoogleResult(m)
	}
	if r == nil {
		return sse.ParsedResult{}
	}
	return *r
}

func assembleFromEvents(events []string, style protocol.APIStyle) sse.ParsedResult {
	var r *sse.ParsedResult
	switch style {
	case protocol.APIStyleOpenAI:
		// Try to assemble as Responses API first. Fall back to Chat
		// Completions only when the Responses assembler saw nothing at all:
		// a tool-call-only Responses stream has no text content but does
		// carry tool calls and a terminal status, and falling back on
		// "no content" alone used to discard those tool calls (the reason the
		// openai_responses tool_use scenarios sat in the skip list).
		r = sse.AssembleOpenAIResponsesStream(events)
		if r == nil || (len(r.Content) == 0 && len(r.ToolCalls) == 0 && r.FinishReason == "") {
			r = sse.AssembleOpenAIStream(events)
		}
	case protocol.APIStyleAnthropic:
		r = sse.AssembleAnthropicStream(events)
	case protocol.APIStyleGoogle:
		r = sse.AssembleGoogleStream(events)
	}
	if r == nil {
		return sse.ParsedResult{}
	}
	return *r
}

func fillFromParsedResult(result *RoundTripResult, parsed sse.ParsedResult) {
	result.Role = parsed.Role
	result.Content = parsed.Content
	result.Model = parsed.Model
	result.FinishReason = parsed.FinishReason
	result.ThinkingContent = parsed.ThinkingContent
	for _, tc := range parsed.ToolCalls {
		result.ToolCalls = append(result.ToolCalls, ToolCallResult{
			ID:        tc.ID,
			Name:      tc.Name,
			Arguments: tc.Arguments,
		})
	}
	if parsed.Usage != nil {
		result.Usage = &TokenUsage{
			InputTokens:  parsed.Usage.InputTokens,
			OutputTokens: parsed.Usage.OutputTokens,
		}
	}
}
