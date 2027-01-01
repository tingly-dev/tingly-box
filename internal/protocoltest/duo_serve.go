package protocoltest

// duo_serve.go is the CHILD side of the duo two-process environment: a full
// production tingly-box instance booted via server.Start (background
// refreshers, config watcher, real http.Server timeouts — everything a real
// deployment runs). The parent (NewDuoEnv) re-executes its own binary with
// the typed duoInstanceSpec contract (duo_spec.go); MaybeRunDuoServe
// intercepts that re-execution before normal CLI/test execution begins and
// never returns.
//
// The child self-seeds its own config dir, so the parent never opens the
// instance's SQLite store — the only cross-process contract is the spec
// plus reading the child's config.json for tokens.

import (
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/tingly-dev/tingly-box/ai"
	"github.com/tingly-dev/tingly-box/internal/appconfig"
	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/loadbalance"
	mcptools "github.com/tingly-dev/tingly-box/internal/mcp/tools"
	"github.com/tingly-dev/tingly-box/internal/obs"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/server"
	"github.com/tingly-dev/tingly-box/internal/typ"
	anthropicvm "github.com/tingly-dev/tingly-box/vmodel/anthropic"
	openaivm "github.com/tingly-dev/tingly-box/vmodel/openai"
	"github.com/tingly-dev/tingly-box/vmodel/virtualserver"
)

// tb2 provider UUIDs wired by seedDuoGateway; duo_routing.go's scenario
// services reference the same IDs, so they live in one place.
const (
	DuoProviderChat      = "tb1-openai-chat"
	DuoProviderResponses = "tb1-openai-responses"
	DuoProviderAnthropic = "tb1-anthropic"
)

// Slow-stream vmodel IDs registered on tb1 for the backpressure routes.
// Unlike the builtin virtual-gpt-4/virtual-claude-3 (tiny instant response),
// these stream a configurably large response over a configurable duration.
const (
	DuoSlowOpenAIModel    = "duo-slow-gpt"
	DuoSlowAnthropicModel = "duo-slow-claude"
)

// MaybeRunDuoServe runs a duo child instance and exits the process when the
// duo spec is present in the environment; otherwise it returns immediately.
// Call it first thing in main() (cli/harness) and TestMain (duo_test.go) so
// the parent can re-execute the same binary as a server.
func MaybeRunDuoServe() {
	raw := os.Getenv(duoEnvSpec)
	if raw == "" {
		return
	}
	spec, err := decodeDuoSpec(raw)
	if err != nil {
		fmt.Fprintf(os.Stderr, "duo-serve: %v\n", err)
		os.Exit(1)
	}
	flushCoverageOnSIGTERM()
	if err := runDuoServe(spec); err != nil {
		fmt.Fprintf(os.Stderr, "duo-serve[%s]: %v\n", spec.Name, err)
		os.Exit(1)
	}
	os.Exit(0)
}

// flushCoverageOnSIGTERM lets a `go build -cover` child write its coverage
// counters when the parent stops it: a process killed by SIGTERM skips them,
// os.Exit does not. Only active under GOCOVERDIR
// (script/ci/protocol-coverage.sh), so normal runs keep their exit behaviour.
func flushCoverageOnSIGTERM() {
	if os.Getenv("GOCOVERDIR") == "" {
		return
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM)
	go func() {
		<-sig
		os.Exit(0)
	}()
}

func runDuoServe(spec duoInstanceSpec) error {
	appCfg, err := appconfig.NewAppConfig(appconfig.WithConfigDir(spec.ConfigDir))
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	// Gateway role: wire providers + one rule per duo route to the upstream.
	if spec.Role == duoRoleGateway {
		var seedErr error
		if spec.Trio {
			seedErr = seedTrioGateway(appCfg, spec.UpstreamURL, spec.UpstreamToken, spec.ClientHop)
		} else {
			seedErr = seedDuoGateway(appCfg, spec.UpstreamURL, spec.UpstreamToken, spec.WebFixtureURL)
		}
		if seedErr != nil {
			return fmt.Errorf("seed gateway wiring: %w", seedErr)
		}
		// Pipeline health scenarios need a non-zero recovery window so a 429
		// remains observable by the next request. State still comes exclusively
		// from real gateway traffic; this only makes the duo config explicit and
		// deterministic instead of inheriting a zero-value immediate recovery.
		appCfg.GetGlobalConfig().HealthMonitor = loadbalance.DefaultHealthMonitorConfig()
	}
	// Hop role: one link of a usage chain (duo_usage.go).
	if spec.Role == duoRoleHop {
		if err := seedDuoHop(appCfg, spec); err != nil {
			return fmt.Errorf("seed hop wiring: %w", err)
		}
	}

	// Production boots with a MultiLogger; without it the smart-routing and
	// model-request memory sinks don't exist and /api/v1/requests has nothing
	// to join, so the child would be less observable than a real deployment.
	multiLogger, err := obs.NewMultiLogger(obs.DefaultMultiLoggerConfig(spec.ConfigDir))
	if err != nil {
		return fmt.Errorf("init multi logger: %w", err)
	}

	// Option assembly mirrors the CLI's startServer (command/server.go): the
	// same server.ServerOption vocabulary, minus interactive concerns
	// (browser, banner, file lock) that have no place in a child process.
	// HTTPTimeouts is passed through unconditionally — zero fields keep
	// Start()'s defaults by WithHTTPTimeouts's own contract.
	srv := server.NewServer(appCfg.GetGlobalConfig(),
		server.WithOpenBrowser(false),
		server.WithMultiLogger(multiLogger),
		server.WithHTTPTimeouts(spec.HTTPTimeouts),
	)

	if spec.Role == duoRoleUpstream {
		// Upstream role: register the duo-only vmodels before serving — the
		// slow/large backpressure models and the service-identity pool the
		// routing scenarios address.
		if spec.Stream.SizeKB > 0 {
			if err := registerDuoStreamModels(srv.GetVirtualModelService(), spec.Stream); err != nil {
				return fmt.Errorf("register duo stream models: %w", err)
			}
		}
		if err := registerDuoServiceModels(srv.GetVirtualModelService()); err != nil {
			return fmt.Errorf("register duo service models: %w", err)
		}
		if err := srv.GetVirtualModelService().GetAnthropicRegistry().Register(newDuoWebToolModel()); err != nil {
			return fmt.Errorf("register duo web-tool model: %w", err)
		}
	}

	return srv.Start(spec.Port)
}

// seedDuoGateway persists the tb2 wiring into the child's own config dir:
// one provider per target protocol pointing at tb1's /virtual endpoints, one
// anthropic-scenario rule per duo route (fast and slow variants; "-web" rules
// carry the web_tool flag), and the web-tool source routed at webFixtureURL.
func seedDuoGateway(appCfg *appconfig.AppConfig, tb1URL, tb1Token, webFixtureURL string) error {
	providers := map[string]*typ.Provider{
		"chat": {
			UUID:               DuoProviderChat,
			Name:               DuoProviderChat,
			APIBase:            tb1URL + "/virtual/openai/v1",
			APIStyle:           protocol.APIStyleOpenAI,
			OpenAIEndpointMode: ai.EndpointModeChat,
		},
		"responses": {
			UUID:               DuoProviderResponses,
			Name:               DuoProviderResponses,
			APIBase:            tb1URL + "/virtual/openai/v1",
			APIStyle:           protocol.APIStyleOpenAI,
			OpenAIEndpointMode: ai.EndpointModeResponses,
		},
		"anthropic": {
			UUID:     DuoProviderAnthropic,
			Name:     DuoProviderAnthropic,
			APIBase:  tb1URL + "/virtual/anthropic", // SDK appends /v1/messages
			APIStyle: protocol.APIStyleAnthropic,
		},
	}
	for _, p := range providers {
		p.Token = tb1Token
		p.Enabled = true
		p.Timeout = int64(constant.DefaultRequestTimeout)
		if err := appCfg.AddProvider(p); err != nil {
			return fmt.Errorf("add provider %s: %w", p.Name, err)
		}
	}

	for _, route := range allDuoRoutesWithSlow() {
		rule := newHarnessRule(route.RequestModel(), typ.ScenarioAnthropic, route.RequestModel(), duoTargetVModel(route),
			harnessService(providers[route.Target].UUID, duoTargetVModel(route)))
		if route.Web {
			rule.Flags.WebTool = mcptools.BuiltinWebSearchToolName
		}
		if err := appCfg.GetGlobalConfig().AddRequestConfig(rule); err != nil {
			return fmt.Errorf("add rule %s: %w", route.Name, err)
		}
	}
	return seedDuoWebSource(appCfg, webFixtureURL)
}

// seedDuoWebSource sets the web-tool source the way the Web Tool setup API
// does (DeepSeek for both tools, a direct token), plus the fixture URL the
// re-executed mcp-builtin subprocess redirects api.deepseek.com to. The
// source stays disabled: the "-web" rules select the tool per request, as a
// user's rule would. Transport wiring is filled in at boot by the builtin
// registration, which keeps this Env.
func seedDuoWebSource(appCfg *appconfig.AppConfig, webFixtureURL string) error {
	_, err := appCfg.GetGlobalConfig().UpdateMCPRuntimeConfig(func(cfg *typ.MCPRuntimeConfig) error {
		env := map[string]string{
			"WEB_SEARCH_BACKEND": "deepseek",
			"WEB_FETCH_BACKEND":  "deepseek",
			"DEEPSEEK_API_KEY":   "duo-fixture-key-not-a-secret",
			webtoolsFixtureEnv:   webFixtureURL,
		}
		for i := range cfg.Sources {
			if cfg.Sources[i].ID == mcptools.ServerWebtoolsSourceID {
				cfg.Sources[i].Env = env
				return nil
			}
		}
		cfg.Sources = append(cfg.Sources, typ.MCPSourceConfig{
			ID: mcptools.ServerWebtoolsSourceID, Enabled: typ.BoolPtr(false),
			Tools: mcptools.DefaultBuiltinWebtoolNames(), Env: env,
		})
		return nil
	})
	if err != nil {
		return fmt.Errorf("seed web-tool source: %w", err)
	}
	return nil
}

// registerDuoStreamModels registers the slow/large vmodels into tb1's
// registries. The response streams len(chunks) deltas of ~2 KB each; the
// shape's Delay semantics are documented on DuoStreamShape.
func registerDuoStreamModels(svc *virtualserver.Service, shape DuoStreamShape) error {
	if svc == nil {
		return fmt.Errorf("virtual model service unavailable")
	}
	chunks := duoStreamChunks(shape.SizeKB)
	content := strings.Join(chunks, "")
	description := fmt.Sprintf("duo backpressure model: ~%d KB streamed over ~%s", shape.SizeKB, 2*shape.Delay)

	if err := svc.GetOpenAIRegistry().Register(openaivm.NewMockModel(&openaivm.MockModelConfig{
		ID:           DuoSlowOpenAIModel,
		Name:         "Duo slow GPT",
		Description:  description,
		Content:      content,
		StreamChunks: chunks,
		Delay:        shape.Delay,
	})); err != nil {
		return err
	}
	return svc.GetAnthropicRegistry().Register(anthropicvm.NewMockModel(&anthropicvm.MockModelConfig{
		ID:           DuoSlowAnthropicModel,
		Name:         "Duo slow Claude",
		Description:  description,
		Content:      content,
		StreamChunks: chunks,
		Delay:        shape.Delay,
	}))
}

// DuoServiceIdentities is the pool of service-identity vmodels registered on
// tb1 for the routing scenarios. Each identity answers with a distinct,
// recognizable marker (see DuoServiceMarker), so which service a request was
// routed to is readable directly from the response body — a wire-level
// assertion that needs no cooperation from the gateway under test.
var DuoServiceIdentities = []string{"a", "b", "c", "d", "e", "f"}

// DuoServiceModel returns the tb1 vmodel ID for a service identity.
func DuoServiceModel(identity string) string { return "duo-svc-" + identity }

// DuoServiceMarker returns the response-content marker a service-identity
// vmodel answers with.
func DuoServiceMarker(identity string) string { return "[duo-svc:" + identity + "]" }

// registerDuoServiceModels registers the service-identity pool into both of
// tb1's registries, so scenario services can target any provider protocol.
func registerDuoServiceModels(svc *virtualserver.Service) error {
	if svc == nil {
		return fmt.Errorf("virtual model service unavailable")
	}
	for _, id := range DuoServiceIdentities {
		content := "routed to " + DuoServiceMarker(id) + " — duo routing scenario response"
		if err := svc.GetOpenAIRegistry().Register(openaivm.NewMockModel(&openaivm.MockModelConfig{
			ID:          DuoServiceModel(id),
			Name:        "Duo service " + id,
			Description: "duo routing service-identity model",
			Content:     content,
		})); err != nil {
			return err
		}
		if err := svc.GetAnthropicRegistry().Register(anthropicvm.NewMockModel(&anthropicvm.MockModelConfig{
			ID:          DuoServiceModel(id),
			Name:        "Duo service " + id,
			Description: "duo routing service-identity model",
			Content:     content,
		})); err != nil {
			return err
		}
	}
	return nil
}

// duoStreamChunks builds ~2 KB filler chunks totalling approximately kb KB.
func duoStreamChunks(kb int) []string {
	const chunkBytes = 2 * 1024
	n := kb * 1024 / chunkBytes
	if n < 1 {
		n = 1
	}
	chunk := duoFiller(chunkBytes)
	chunks := make([]string, n)
	for i := range chunks {
		chunks[i] = chunk
	}
	return chunks
}
