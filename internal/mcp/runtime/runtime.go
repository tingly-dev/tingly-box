package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"sync"
	"time"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/packages/param"
	"github.com/openai/openai-go/v3/shared"
	"github.com/sirupsen/logrus"

	"github.com/tingly-dev/tingly-box/internal/client"
	mcptools "github.com/tingly-dev/tingly-box/internal/mcp/tools"
	coretool "github.com/tingly-dev/tingly-box/internal/tool"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

type configProvider func() *typ.MCPRuntimeConfig

// Runtime handles MCP tool source discovery and tool execution.
type Runtime struct {
	getConfig         configProvider
	sc                *sessionCache
	toolSourceFactory *ToolSourceFactory
	activeSources     map[string]ToolSource // source ID -> ToolSource
	sourcesMu         sync.RWMutex
	sourceLocks       sync.Map
	closed            bool // set once Close() begins; blocks creating new sources
	virtualRegistry   *coretool.VirtualToolRegistry
	sessionStore      *SessionStore
	sweeper           *time.Ticker

	// Cache for enabled server tool names to avoid repeated full enumeration.
	enabledNamesCache   map[string]struct{}
	enabledNamesExpires time.Time
	enabledNamesMu      sync.RWMutex

	// envRefWarnedOnce ensures unresolved environment reference warnings
	// are only logged once per runtime instance to avoid log spam.
	envRefWarnedOnce sync.Once
}

// NewRuntime creates a new MCP runtime.
func NewRuntime(getConfig configProvider) *Runtime {
	// FIXME: it is useful but ugly, guard it in future
	cfg := getConfig()
	if cfg == nil {
		return nil
	}
	sc := newSessionCache()
	r := &Runtime{
		getConfig:         getConfig,
		sc:                sc,
		toolSourceFactory: NewToolSourceFactory(sc, nil),
		activeSources:     make(map[string]ToolSource),
		virtualRegistry:   coretool.NewVirtualToolRegistry(),
		sessionStore:      NewSessionStore(10 * time.Minute),
	}
	r.sweeper = r.sessionStore.StartSweeper(1 * time.Minute)
	r.virtualRegistry.SetOwnershipResolver(r.IsGatewayToolName)
	return r
}

// SetClientPool injects the client pool into the runtime's tool source factory.
func (r *Runtime) SetClientPool(cp *client.ClientPool) {
	if r == nil {
		return
	}
	if r.toolSourceFactory != nil {
		r.toolSourceFactory.SetClientPool(cp)
	}
}

// Close releases all MCP sessions and tool source connections.
//
// Each stdio source's Disconnect can itself take a few seconds (the
// underlying SDK closes stdin, waits, then escalates through SIGTERM and
// SIGKILL before giving up — see the CommandTransport.TerminateDuration set
// in session.go) and does not honor ctx. Disconnecting sources one at a time
// under a single 5s budget — the previous behavior — meant that budget was
// only ever enforced for the first source; every source after it added its
// own wait on top, so a handful of slow MCP servers turned every
// `restart`/`stop` into a multi-second-to-multi-minute hang depending on
// source count. Disconnecting them concurrently keeps the wall-clock cost
// bounded to the single shared timeout no matter how many sources are
// configured; any source still hung past the deadline is force-killed
// directly (see ForceKill) rather than left to finish in a background
// goroutine that the exiting process would likely outlive.
func (r *Runtime) Close() {
	if r == nil {
		return
	}

	if r.sweeper != nil {
		r.sweeper.Stop()
	}

	// closed must be set in the same critical section as the snapshot, and
	// getOrCreateSource must check it before ever adding to activeSources —
	// otherwise a source connected concurrently (the HTTP server is still up
	// until well after this returns) would land in the fresh empty map,
	// never appear in `sources` below, and leak its subprocess with
	// certainty instead of merely racing the shutdown deadline.
	r.sourcesMu.Lock()
	r.closed = true
	sources := r.activeSources
	r.activeSources = make(map[string]ToolSource)
	r.sourcesMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var wg sync.WaitGroup
	for sourceID, source := range sources {
		if retiring, ok := source.(interface{ Retire() }); ok {
			retiring.Retire()
		}
		wg.Add(1)
		go func(sourceID string, source ToolSource) {
			defer wg.Done()
			if err := source.Disconnect(ctx); err != nil {
				logrus.WithField("source", sourceID).WithError(err).
					Warn("mcp: failed to disconnect source during close")
			}
		}(sourceID, source)
	}
	if r.sc != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.sc.closeAll()
		}()
	}

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-ctx.Done():
		// The process this Runtime lives in typically exits right after
		// Close() returns (see ServerManager.Stop), which would kill the
		// goroutines above — and the subprocesses they're waiting on —
		// before the SDK's own SIGTERM/SIGKILL escalation gets to run. Force
		// kill directly so a hung MCP subprocess can't outlive the process
		// that's supposed to be tearing it down.
		logrus.Warn("mcp: timed out waiting for MCP sources to disconnect; force killing remaining subprocesses")
		for _, source := range sources {
			if killable, ok := source.(interface{ ForceKill() }); ok {
				killable.ForceKill()
			}
		}
	}
}

type mcpTool struct {
	Name         string          `json:"name"`
	Description  string          `json:"description,omitempty"`
	InputSchema  json.RawMessage `json:"inputSchema,omitempty"`
	InputSchema2 json.RawMessage `json:"input_schema,omitempty"`
	OutputSchema json.RawMessage
	Annotations  json.RawMessage
}

func (t mcpTool) schema() json.RawMessage {
	if len(t.InputSchema) > 0 {
		return t.InputSchema
	}
	if len(t.InputSchema2) > 0 {
		return t.InputSchema2
	}
	return nil
}

// ListServerToolsForInjection returns the tools injected into upstream model
// requests: Tingly Box's own Server Tools only. A connected MCP is never
// injected; agents reach it as an ordinary MCP server through a profile.
func (r *Runtime) ListServerToolsForInjection(ctx context.Context) []openai.ChatCompletionToolUnionParam {
	return r.listServerToolsForInjection(ctx, typ.RuleFlags{})
}

// ListServerToolsForInjectionForFlags is the per-request variant. A non-empty
// rule web_tool selection replaces the globally enabled web-tool set for this
// request (on-demand opt-in, see .design/rule-flags.md) — a rule can offer web
// tools without the global Server Tools switch — while still gated by backend
// readiness. An empty selection keeps the global behavior exactly.
func (r *Runtime) ListServerToolsForInjectionForFlags(ctx context.Context, flags typ.RuleFlags) []openai.ChatCompletionToolUnionParam {
	return r.listServerToolsForInjection(ctx, flags)
}

func (r *Runtime) listServerToolsForInjection(ctx context.Context, flags typ.RuleFlags) []openai.ChatCompletionToolUnionParam {
	return r.listBuiltinServerToolsForInjection(ctx, flags.WebToolSelection())
}

// ListBuiltinServerToolsForInjection returns Tingly Box's own injectable Server
// Tools under the global config (no per-rule web_tool opt-in). Callers that
// inspect the global set use this; the request path uses
// ListServerToolsForInjectionForFlags.
func (r *Runtime) ListBuiltinServerToolsForInjection(ctx context.Context) []openai.ChatCompletionToolUnionParam {
	return r.listBuiltinServerToolsForInjection(ctx, nil)
}

// HasBuiltinServerTools reports whether any Tingly Box Server Tool would be
// offered to a model right now. It lets the request path serve Server Tools
// without the experimental MCP flag, which only governs connected MCP tools.
func (r *Runtime) HasBuiltinServerTools() bool {
	if r == nil {
		return false
	}
	if r.virtualRegistry != nil {
		for _, vt := range r.virtualRegistry.ListVirtualTools() {
			if r.isVirtualServerToolInjectable(vt) {
				return true
			}
		}
	}
	cfg := r.getConfigOrDefault()
	if cfg != nil {
		for _, source := range cfg.Sources {
			if source.ID != mcptools.ServerWebtoolsSourceID {
				continue
			}
			for _, name := range mcptools.DefaultBuiltinWebtoolNames() {
				if r.isBuiltinServerToolAvailable(source, name) {
					return true
				}
			}
		}
	}
	return false
}

// ListBuiltinServerToolsForInjection returns only Tingly Box's own Server
// Tools (Advisor, Search and Fetch), which need no user-connected MCP.
//
// selection is the rule's web_tool opt-in: when empty, web tools follow the
// global Server Tools config (the historical behavior); when non-empty, exactly
// the selected and ready web tools are offered, regardless of the global source
// enable / gateway-policy switches.
func (r *Runtime) listBuiltinServerToolsForInjection(ctx context.Context, selection []string) []openai.ChatCompletionToolUnionParam {
	if r == nil {
		return nil
	}
	out := make([]openai.ChatCompletionToolUnionParam, 0, 2)
	if r.virtualRegistry != nil {
		virtualTools := r.virtualRegistry.ListVirtualTools()
		for _, vt := range virtualTools {
			if !r.isVirtualServerToolInjectable(vt) {
				continue
			}
			// Virtual tools use "builtin" as source ID for normalization
			normalized := NormalizeToolName("builtin", vt.Name)
			params := shared.FunctionParameters{
				"type":       "object",
				"properties": map[string]interface{}{},
			}
			// Convert protocol-neutral input schema to shared.FunctionParameters via JSON.
			schemaBytes, _ := json.Marshal(vt.InputSchema)
			var schema map[string]interface{}
			if err := json.Unmarshal(schemaBytes, &schema); err == nil && len(schema) > 0 {
				params = shared.FunctionParameters(schema)
			}
			def := shared.FunctionDefinitionParam{
				Name:       normalized,
				Parameters: params,
			}
			if vt.Description != "" {
				def.Description = param.NewOpt(vt.Description)
			}
			out = append(out, openai.ChatCompletionFunctionTool(def))
		}
	}
	cfg := r.getConfigOrDefault()
	if cfg == nil {
		return out
	}
	for _, source := range cfg.Sources {
		if source.ID != mcptools.ServerWebtoolsSourceID {
			continue
		}
		// Global path skips a disabled source; the per-rule opt-in path does not,
		// so a rule can turn web tools on without the global switch.
		if len(selection) == 0 && !typ.IsMCPSourceEnabled(source) {
			continue
		}
		status, err := r.DiscoverSource(ctx, source.ID)
		if err != nil {
			continue
		}
		for _, tool := range status.Tools {
			if !r.serverWebtoolEligible(source, tool.Name, selection) {
				continue
			}
			params := shared.FunctionParameters{}
			if err := json.Unmarshal(tool.InputSchema, &params); err != nil {
				continue
			}
			def := shared.FunctionDefinitionParam{Name: tool.NormalizedName, Parameters: params}
			if tool.Description != "" {
				def.Description = param.NewOpt(tool.Description)
			}
			out = append(out, openai.ChatCompletionFunctionTool(def))
		}
	}
	return out
}

func (r *Runtime) isVirtualServerToolInjectable(vt coretool.VirtualTool) bool {
	if strings.TrimSpace(vt.Name) == "" || !IsServerVisibleVirtualTool(vt) {
		return false
	}

	// Builtin adviser injection must follow source enablement and server-tool semantics.
	if vt.Name == mcptools.BuiltinAdvisorToolName {
		cfg := r.getConfigOrDefault()
		if cfg == nil {
			return false
		}
		for _, source := range cfg.Sources {
			if source.ID != mcptools.BuiltinAdvisorSourceID {
				continue
			}
			if !typ.IsMCPSourceEnabled(source) {
				return false
			}
			if !IsServerVisibleSource(source) {
				return false
			}
			// On by default, but without a consultation provider a call can only
			// fail, so the tool is offered once one is chosen.
			if source.Advisor == nil || source.Advisor.ProviderUUID == "" {
				return false
			}
			enabled, usage := EffectiveToolPolicy(source, vt.Name)
			return enabled && usage.Gateway
		}
		return false
	}

	return true
}

// IsMCPToolName checks whether a tool name is a normalized MCP tool.
func IsMCPToolName(name string) bool {
	return coretool.IsMCPToolName(name)
}

// NormalizeToolName converts source/tool pair to normalized tool name.
func NormalizeToolName(sourceID, toolName string) string {
	return coretool.NormalizeToolName(sourceID, toolName)
}

// ParseNormalizedToolName parses normalized name and returns sourceID/toolName.
func ParseNormalizedToolName(name string) (string, string, bool) {
	return coretool.ParseNormalizedToolName(name)
}

// CallTool executes a normalized MCP tool call and returns a structured ToolResult.
// Dispatches virtual tools first (kernel mode), then remote tools (user mode).
func (r *Runtime) CallTool(ctx context.Context, normalizedName string, arguments string) (coretool.ToolResult, error) {
	if r == nil {
		return coretool.ToolResult{}, fmt.Errorf("MCP runtime not initialized")
	}
	ctx, cancel := r.requestContext(ctx)
	defer cancel()
	// 1. Check virtual registry first (kernel mode)
	sourceID, toolName, ok := ParseNormalizedToolName(normalizedName)
	if !ok {
		return coretool.ToolResult{}, &sessionError{sourceID: sourceID, msg: "invalid normalized MCP tool name: " + normalizedName}
	}

	if sourceID == mcptools.ServerWebtoolsSourceID {
		// Global Server Tools policy, or the governing rule's web_tool opt-in
		// (on-demand), still gated by backend readiness. Both are resolved here
		// so a rule can execute a tool it selected without the global switch.
		if !r.serverWebtoolAvailable(ctx, sourceID, toolName) {
			return coretool.ToolResult{}, fmt.Errorf("Server Tool %s is disabled or not configured; Search requires SERPER_API_KEY or an enabled DeepSeek provider", normalizedName)
		}
	} else if cfg := r.GetConfig(); cfg != nil {
		policyID := sourceID
		if sourceID == "builtin" && toolName == "advisor" {
			policyID = "advisor"
		}
		for _, configured := range cfg.Sources {
			if configured.ID == policyID {
				enabled, _ := EffectiveToolPolicy(configured, toolName)
				if !enabled {
					return coretool.ToolResult{}, fmt.Errorf("tool %s is disabled by policy", normalizedName)
				}
				break
			}
		}
	}
	if sourceID == "builtin" && r.virtualRegistry != nil {
		if tool, ok := r.virtualRegistry.Get(toolName); ok {
			return r.callVirtualTool(ctx, tool, arguments)
		}
	}

	// Backward compatibility: legacy adviser source ID maps to builtin virtual tool.
	if sourceID == mcptools.BuiltinAdvisorSourceID && r.virtualRegistry != nil {
		if tool, ok := r.virtualRegistry.Get(toolName); ok {
			return r.callVirtualTool(ctx, tool, arguments)
		}
	}

	if result, handled, err := r.callDeepSeekWebtool(ctx, sourceID, toolName, arguments); handled {
		return result, err
	}

	// 2. Forward to remote tool source (user mode)
	// A rule may opt a normally-disabled Server web tool in for its own requests
	// (web_tool, on-demand). Allow connecting the disabled source for this
	// request only — global config stays untouched; authorization above already
	// confirmed the rule selected this tool and it is ready.
	allowDisabled := sourceID == mcptools.ServerWebtoolsSourceID && typ.GetRuleFlags(ctx).SelectsWebTool(toolName)
	source, err := r.getOrCreateSourceAllow(ctx, sourceID, allowDisabled)
	if err != nil {
		return coretool.ToolResult{}, err
	}

	// Ensure source is connected
	if !source.IsConnected() {
		if err := source.Connect(ctx); err != nil {
			return coretool.ToolResult{}, &sessionError{sourceID: sourceID, msg: "failed to connect source: " + err.Error()}
		}

		// Enable health monitoring for persistent connections
		if transport := source.GetType(); transport == TransportHTTP || transport == TransportSSE {
			source.EnableHealthCheck(ctx, 30*time.Second)
		}
	}

	// Call the source and retain the complete MCP result.
	result, err := source.CallTool(ctx, toolName, arguments)
	if err != nil {
		return coretool.ToolResult{}, err
	}

	return result, nil
}

// callVirtualTool executes an in-process virtual tool with panic recovery.
func (r *Runtime) callVirtualTool(ctx context.Context, tool coretool.VirtualTool, arguments string) (out coretool.ToolResult, err error) {
	// Parse arguments
	var argMap map[string]any
	if arguments != "" {
		if jsonErr := json.Unmarshal([]byte(arguments), &argMap); jsonErr != nil {
			return coretool.ToolResult{}, fmt.Errorf("invalid arguments JSON: %w", jsonErr)
		}
	}

	// Execute with panic recovery — named returns allow the deferred func to set err.
	defer func() {
		if rec := recover(); rec != nil {
			logrus.WithField("panic", rec).Error("mcp: virtual tool panic")
			err = fmt.Errorf("virtual tool panic: %v", rec)
		}
	}()

	if tool.Handler == nil {
		return coretool.ToolResult{}, fmt.Errorf("virtual tool %q has no handler", tool.Name)
	}
	return tool.Handler(ctx, coretool.ToolCall{Name: tool.Name, Arguments: argMap})
}

// isSourceEnabled checks if a source is enabled in the current configuration
func (r *Runtime) isSourceEnabled(sourceID string) bool {
	cfg := r.getConfigOrDefault()
	if cfg == nil {
		return false
	}

	for i := range cfg.Sources {
		if cfg.Sources[i].ID == sourceID {
			return typ.IsMCPSourceEnabled(cfg.Sources[i])
		}
	}
	return false
}

// SourceTool represents a tool from a specific MCP source with its original name.
type SourceTool struct {
	NormalizedName string
	OutputSchema   json.RawMessage
	Annotations    json.RawMessage
	SourceID       string
	SourceName     string
	Name           string
	Description    string
	InputSchema    json.RawMessage
}

// ListSourceTools returns all MCP tools grouped by source with their original names.
// This is used by local mode to expose tools to external MCP clients.
func (r *Runtime) ListSourceTools(ctx context.Context) (map[string][]SourceTool, error) {
	cfg := r.getConfigOrDefault()
	if cfg == nil || len(cfg.Sources) == 0 {
		return nil, nil
	}

	result := make(map[string][]SourceTool)

	for _, source := range cfg.Sources {
		if !typ.IsMCPSourceEnabled(source) {
			continue
		}

		// Skip virtual-only sources (e.g., adviser) — they are not remote tool sources.
		if source.Advisor != nil {
			continue
		}

		// Get or create tool source
		toolSource, err := r.getOrCreateSource(ctx, source.ID)
		if err != nil {
			logrus.WithFields(logrus.Fields{
				"source": source.ID,
				"error":  err.Error(),
			}).Warn("mcp: failed to get tool source for ListSourceTools")
			continue
		}

		// Ensure source is connected
		if !toolSource.IsConnected() {
			if err := toolSource.Connect(ctx); err != nil {
				logrus.WithFields(logrus.Fields{
					"source": source.ID,
					"error":  err.Error(),
				}).Warn("mcp: connect failed for ListSourceTools")
				continue
			}
		}

		// List tools from source
		tools, err := toolSource.ListTools(ctx)
		if err != nil {
			logrus.WithFields(logrus.Fields{
				"source": source.ID,
				"error":  err.Error(),
			}).Warn("mcp: list tools failed for ListSourceTools")
			continue
		}

		// Apply allow list filtering
		allowAll, allowSet := buildAllowList(source.Tools)
		for _, t := range tools {
			if strings.TrimSpace(t.Name) == "" {
				continue
			}
			if !allowAll && !allowSet[t.Name] {
				continue
			}

			result[source.ID] = append(result[source.ID], SourceTool{
				SourceID:    source.ID,
				SourceName:  source.Name,
				Name:        t.Name,
				Description: t.Description,
				InputSchema: t.InputSchema,
			})
		}
	}

	return result, nil
}

// ListClientSourceToolsForMCP returns source tools that are eligible for MCP client exposure.
// Rules:
//   - source must be enabled
//   - source must be client-visible
//   - tool must come from non-virtual source (ListSourceTools contract)
func (r *Runtime) ListClientSourceToolsForMCP(ctx context.Context) (map[string][]SourceTool, error) {
	out := make(map[string][]SourceTool)
	for _, status := range r.Catalog(ctx, "client") {
		for _, t := range status.Tools {
			if t.Enabled && t.Usage.Client {
				out[t.SourceID] = append(out[t.SourceID], SourceTool{SourceID: t.SourceID, Name: t.Name, Description: t.Description, InputSchema: t.InputSchema, OutputSchema: t.OutputSchema, Annotations: t.Annotations, NormalizedName: t.NormalizedName})
			}
		}
	}
	return out, nil
}

func (r *Runtime) getConfigOrDefault() *typ.MCPRuntimeConfig {
	if r == nil || r.getConfig == nil {
		return nil
	}
	cfg := r.getConfig()
	if cfg == nil {
		return nil
	}
	var clone typ.MCPRuntimeConfig
	b, err := json.Marshal(cfg)
	if err != nil {
		logrus.WithError(err).Warn("mcp: failed to clone runtime config, using original")
		clone = *cfg
	} else if err := json.Unmarshal(b, &clone); err != nil {
		logrus.WithError(err).Warn("mcp: failed to unmarshal cloned runtime config, using original")
		clone = *cfg
	}

	typ.ApplyMCPRuntimeDefaults(&clone)
	// Only validate env refs for enabled sources; skip in-process transports
	// (advisor) which don't spawn subprocesses and don't consume env maps.
	missing := ValidateEnabledMCPSourceEnvRefs(clone.Sources)
	if len(missing) > 0 {
		r.envRefWarnedOnce.Do(func() {
			for _, issue := range missing {
				logrus.WithFields(logrus.Fields{
					"source": issue.SourceID,
					"field":  issue.FieldPath,
					"var":    issue.VarName,
				}).Warn("mcp: unresolved environment reference in runtime config")
			}
		})
	}
	return &clone
}

// GetConfig returns the current MCP runtime configuration.
func (r *Runtime) GetConfig() *typ.MCPRuntimeConfig {
	return r.getConfigOrDefault()
}

// VirtualRegistry returns the runtime's virtual tool registry, or nil if the runtime is nil.
func (r *Runtime) VirtualRegistry() *coretool.VirtualToolRegistry {
	if r == nil {
		return nil
	}
	return r.virtualRegistry
}

// SessionStore returns the runtime's session store.
func (r *Runtime) SessionStore() *SessionStore {
	if r == nil {
		return nil
	}
	return r.sessionStore
}

func buildAllowList(names []string) (bool, map[string]bool) {
	if len(names) == 0 {
		return true, nil
	}
	out := make(map[string]bool, len(names))
	for _, n := range names {
		if n == "*" {
			return true, nil
		}
		n = strings.TrimSpace(n)
		if n != "" {
			out[n] = true
		}
	}
	return false, out
}

// RegisterAdviser registers the adviser as a virtual tool in the runtime.
func (r *Runtime) RegisterAdviser(cfg typ.AdvisorConfig, cp *client.ClientPool) {
	if r == nil || r.virtualRegistry == nil {
		return
	}
	tool := NewAdvisorVirtualTool(cfg, cp, r.sessionStore)
	r.virtualRegistry.Register(tool)
}

// GetAdvisorMaxUses returns the MaxUsesPerRequest from the advisor source config.
// Returns 0 if no advisor is configured or the value is not positive.
func (r *Runtime) GetAdvisorMaxUses() int {
	if r == nil {
		return 0
	}
	cfg := r.GetConfig()
	if cfg == nil {
		return 0
	}
	for _, source := range cfg.Sources {
		if source.Advisor != nil && source.Advisor.MaxUsesPerRequest > 0 {
			return source.Advisor.MaxUsesPerRequest
		}
	}
	return 0
}

// HasServerTools returns true if there are any server tools configured
func (r *Runtime) HasServerTools() bool {
	cfg := r.getConfigOrDefault()
	if cfg == nil || len(cfg.Sources) == 0 {
		return false
	}
	for _, source := range cfg.Sources {
		if !typ.IsMCPSourceEnabled(source) {
			continue
		}
		if IsServerVisibleSource(source) {
			return true
		}
	}
	return false
}

const enabledNamesCacheTTL = 5 * time.Second

func (r *Runtime) ListClientVisibleMCPToolNames(ctx context.Context) map[string]struct{} {
	out := make(map[string]struct{})
	if r == nil {
		return out
	}
	if clientTools, err := r.ListClientSourceToolsForMCP(ctx); err == nil {
		for sourceID, tools := range clientTools {
			for _, t := range tools {
				if strings.TrimSpace(t.Name) == "" {
					continue
				}
				out[NormalizeToolName(sourceID, t.Name)] = struct{}{}
			}
		}
	}
	return out
}

// ListInjectableServerToolNames returns the injected server tool names for this
// request, honoring a rule's web_tool opt-in carried on ctx
// (typ.GetRuleFlags). The executor's callable guard uses this so a rule-selected
// web tool is recognized as callable without the global Server Tools switch.
func (r *Runtime) ListInjectableServerToolNames(ctx context.Context) map[string]struct{} {
	return r.listInjectableServerToolNames(ctx, typ.GetRuleFlags(ctx))
}

func (r *Runtime) listInjectableServerToolNames(ctx context.Context, flags typ.RuleFlags) map[string]struct{} {
	out := make(map[string]struct{})
	if r == nil {
		return out
	}
	for _, t := range r.listServerToolsForInjection(ctx, flags) {
		fn := t.GetFunction()
		if fn == nil || fn.Name == "" {
			continue
		}
		out[fn.Name] = struct{}{}
	}
	return out
}

func (r *Runtime) ListCallableServerToolNames(ctx context.Context) map[string]struct{} {
	return r.listCallableServerToolNames(ctx, typ.GetRuleFlags(ctx))
}

// ListCallableServerToolNamesForFlags is ListCallableServerToolNames for an
// explicit resolved flag set. Callers that already hold the request's
// RuleFlags (e.g. the MCP strip guard, which has ctx.RuleFlags independent of
// whether the context carries them) use this instead of relying on
// typ.GetRuleFlags(ctx). It is the per-request callable set — it includes a
// rule/scenario web_tool on-demand selection — and is never cached.
func (r *Runtime) ListCallableServerToolNamesForFlags(ctx context.Context, flags typ.RuleFlags) map[string]struct{} {
	return r.listCallableServerToolNames(ctx, flags)
}

func (r *Runtime) listCallableServerToolNames(ctx context.Context, flags typ.RuleFlags) map[string]struct{} {
	out := r.listInjectableServerToolNames(ctx, flags)
	if r == nil {
		return out
	}
	cfg := r.getConfigOrDefault()
	if cfg != nil {
		for _, source := range cfg.Sources {
			if source.ID != mcptools.BuiltinAdvisorSourceID || !typ.IsMCPSourceEnabled(source) || !IsServerVisibleSource(source) {
				continue
			}
			allowAll, allowSet := buildAllowList(source.Tools)
			if allowAll || allowSet[mcptools.BuiltinAdvisorToolName] {
				out[NormalizeToolName("builtin", mcptools.BuiltinAdvisorToolName)] = struct{}{}
				out[NormalizeToolName(mcptools.BuiltinAdvisorSourceID, mcptools.BuiltinAdvisorToolName)] = struct{}{}
			}
		}
	}
	if r.virtualRegistry != nil {
		for _, vt := range r.virtualRegistry.ListVirtualTools() {
			if !IsServerVisibleVirtualTool(vt) || strings.TrimSpace(vt.Name) == "" {
				continue
			}
			if !r.isVirtualServerToolInjectable(vt) {
				continue
			}
			out[NormalizeToolName("builtin", vt.Name)] = struct{}{}
			if vt.Name == "advisor" {
				out[NormalizeToolName("advisor", vt.Name)] = struct{}{}
			}
		}
	}
	return out
}

// IsBuiltinServerToolAvailable checks policy and per-tool readiness without
// connecting a stdio process. A missing search key never disables Fetch.
func (r *Runtime) IsBuiltinServerToolAvailable(sourceID, toolName string) bool {
	if r == nil || sourceID != mcptools.ServerWebtoolsSourceID {
		return false
	}
	cfg := r.getConfigOrDefault()
	if cfg == nil {
		return false
	}
	for _, source := range cfg.Sources {
		if source.ID == sourceID {
			return r.isBuiltinServerToolAvailable(source, toolName)
		}
	}
	return false
}

func (r *Runtime) isBuiltinServerToolAvailable(source typ.MCPSourceConfig, toolName string) bool {
	if _, known := mcptools.WebtoolReadinessCheckers[toolName]; !known {
		return false
	}
	enabled, usage := EffectiveToolPolicy(source, toolName)
	return enabled && usage.Gateway && r.isSourceToolConfigured(source, toolName)
}

// serverWebtoolEligible reports whether a Server web tool belongs to this
// request's offered set. With no rule selection it uses the global Server Tools
// policy (source enabled + gateway usage + ready). With a selection it offers
// exactly the selected tools that are ready, bypassing the global
// enable/policy switches but still requiring a configured backend. This is the
// on-demand semantics of the web_tool rule flag (.design/rule-flags.md).
func (r *Runtime) serverWebtoolEligible(source typ.MCPSourceConfig, toolName string, selection []string) bool {
	if len(selection) == 0 {
		return r.isBuiltinServerToolAvailable(source, toolName)
	}
	selected := false
	for _, name := range selection {
		if name == toolName {
			selected = true
			break
		}
	}
	if !selected {
		return false
	}
	return r.isSourceToolConfigured(source, toolName)
}

// serverWebtoolAvailable reports whether a Server web tool may be executed for
// this request: globally available, or selected on demand by the governing
// rule's web_tool flag. Readiness is required either way.
func (r *Runtime) serverWebtoolAvailable(ctx context.Context, sourceID, toolName string) bool {
	if r == nil || sourceID != mcptools.ServerWebtoolsSourceID {
		return false
	}
	cfg := r.getConfigOrDefault()
	if cfg == nil {
		return false
	}
	selection := typ.GetRuleFlags(ctx).WebToolSelection()
	for _, source := range cfg.Sources {
		if source.ID != sourceID {
			continue
		}
		return r.serverWebtoolEligible(source, toolName, selection)
	}
	return false
}

// IsClientToolAvailable reports whether a client-visible tool on the given source is
// enabled and configured to handle requests.
//
// The check is two-layered:
//  1. Source-level: enabled + IsConfigured() on the ToolSource implementation.
//     Custom MCP servers (stdio/http/sse) use their transport-specific check
//     (command non-empty / endpoint non-empty / env refs resolved).
//  2. Tool-level: for builtin sources, a per-tool ToolReadinessChecker may impose
//     additional requirements (e.g. Search needs Serper or a DeepSeek provider).
func (r *Runtime) IsClientToolAvailable(sourceID string, toolName string) bool {
	if r == nil {
		return false
	}
	cfg := r.getConfigOrDefault()
	if cfg == nil {
		return false
	}
	for _, source := range cfg.Sources {
		if source.ID != sourceID {
			continue
		}
		if !typ.IsMCPSourceEnabled(source) {
			return false
		}
		enabled, _ := EffectiveToolPolicy(source, toolName)
		if !enabled {
			return false
		}
		return r.isSourceToolConfigured(source, toolName)
	}
	return false
}

// isSourceToolConfigured shares environment resolution and transport/tool readiness
// without changing each caller's source eligibility or policy checks.
func (r *Runtime) isSourceToolConfigured(source typ.MCPSourceConfig, toolName string) bool {
	source.Env = maps.Clone(source.Env)
	expandSourceEnvInPlace(source.Env)
	ts, err := r.toolSourceFactory.CreateToolSource(source)
	if err != nil || !ts.IsConfigured() {
		return false
	}
	if isWebtoolSource(source.ID) {
		backend, err := r.webBackend(source, toolName)
		if err != nil {
			return false
		}
		if backend == "deepseek" {
			return true
		}
	}
	checker, known := mcptools.WebtoolReadinessCheckers[toolName]
	return !known || checker.IsReady(source.Env)
}

// expandSourceEnvInPlace expands ${VAR} references in an env map using os.Getenv as fallback.
func expandSourceEnvInPlace(env map[string]string) {
	for k, v := range env {
		expanded, _ := expandStringEnvRefs(v, env, true)
		env[k] = expanded
	}
}

// ListEnabledServerToolNames returns normalized MCP tool names that are callable by
// server-side MCP execution paths. This includes:
//   - injected server-side virtual tools (via ListServerToolsForInjection)
//   - backward-compatible aliases for server-only virtual tools (e.g. advisor source id)
//
// Results are cached with a short TTL to avoid repeated full source enumeration.
func (r *Runtime) ListEnabledServerToolNames(ctx context.Context) map[string]struct{} {
	if r == nil {
		return nil
	}
	r.enabledNamesMu.RLock()
	if r.enabledNamesCache != nil && time.Now().Before(r.enabledNamesExpires) {
		r.enabledNamesMu.RUnlock()
		return r.enabledNamesCache
	}
	r.enabledNamesMu.RUnlock()

	out := r.ListClientVisibleMCPToolNames(ctx)
	// Global-only set (no per-request rule flags): this result is cached across
	// requests, so it must not fold in a request's web_tool opt-in.
	for name := range r.listCallableServerToolNames(ctx, typ.RuleFlags{}) {
		out[name] = struct{}{}
	}
	r.enabledNamesMu.Lock()
	defer r.enabledNamesMu.Unlock()
	r.enabledNamesCache = out
	r.enabledNamesExpires = time.Now().Add(enabledNamesCacheTTL)
	return out
}

func (r *Runtime) requestContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	timeout := 30
	if cfg := r.GetConfig(); cfg != nil {
		timeout = cfg.RequestTimeout
	}
	return context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
}
