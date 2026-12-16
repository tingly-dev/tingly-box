package protocolserver

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/middleware"
)

// debugRoutingHeaders are TB-internal diagnostic headers understood by the
// dispatch/routing layer (see .design/probe.md): X-Tingly-Debug-Routing asks
// for the resolved provider/upstream URL to be echoed back in response
// headers, and X-Tingly-Probe-Service/-Rule let the caller pin routing to an
// arbitrary provider+model, bypassing owner-configured load balancing. Both
// are meant only for TB's own loopback probes, which authenticate with the
// global model token — never for a sharing-key caller.
var debugRoutingHeaders = []string{
	"X-Tingly-Debug-Routing",
	"X-Tingly-Probe-Service",
	"X-Tingly-Probe-Rule",
}

// debugHeaderGuard strips the debug/probe routing headers above from any
// request that did not authenticate with the global model token, so a
// sharing-key holder can neither read back routing/provider internals nor
// pin service selection. Must run after modelAuth, which sets
// constant.CtxKeyAuthKind.
func (ph *ProtocolHandler) debugHeaderGuard(c *gin.Context) {
	if c.GetString(constant.CtxKeyAuthKind) != constant.AuthKindGlobalModelToken {
		for _, h := range debugRoutingHeaders {
			c.Request.Header.Del(h)
		}
	}
	c.Next()
}

// modelAuthChain builds the standard per-route handler prefix: modelAuth
// itself, then debugHeaderGuard (which depends on modelAuth having already
// set the auth-kind context key), then any route-specific middleware.
// anthropicAuthChain is modelAuthChain for the Anthropic-protocol endpoints:
// the error conventions wrap everything after them, including model auth.
func (ph *ProtocolHandler) anthropicAuthChain(modelAuth gin.HandlerFunc, extra ...gin.HandlerFunc) []gin.HandlerFunc {
	return append([]gin.HandlerFunc{anthropicErrorConventions}, ph.modelAuthChain(modelAuth, extra...)...)
}

func (ph *ProtocolHandler) modelAuthChain(modelAuth gin.HandlerFunc, extra ...gin.HandlerFunc) []gin.HandlerFunc {
	chain := make([]gin.HandlerFunc, 0, 2+len(extra))
	chain = append(chain, modelAuth, ph.debugHeaderGuard)
	chain = append(chain, extra...)
	return chain
}

// RegisterRoutes mounts the LLM gateway surface (/tingly/:scenario[/v1]/...)
// onto engine. modelAuth gates every model endpoint (model API-token trust
// domain — distinct from the host's user/admin auth).
//
// The host server owns the gin engine and the auth middleware; this package
// owns the route shape and the handlers behind it.
func (ph *ProtocolHandler) RegisterRoutes(engine *gin.Engine, modelAuth gin.HandlerFunc) {
	// Raw DeepSeek-compatible entrypoints also work outside a model scenario.
	for _, op := range []string{"search", "fetch"} {
		engine.POST("/v1/tools/"+op, ph.modelAuthChain(modelAuth, ph.deepSeekWebHandler(op))...)
	}
	// scenario routes with middleware to inject scenario into context.
	// legacyScenarioAliasMiddleware runs first so a deprecated scenario id
	// (e.g. "agent" -> "custom") is rewritten before profileAliasMiddleware
	// parses any profile suffix on it. profileAliasMiddleware then rewrites a
	// profile name alias (e.g. "claude_code:mine") to its canonical ID form
	// ("claude_code:p1")
	// before contextMiddleware validates and downstream stages consume it.
	scenario := engine.Group("/tingly/:scenario")
	scenario.Use(middleware.ClearServerIOTimeouts())
	scenario.Use(ph.legacyScenarioAliasMiddleware)
	scenario.Use(ph.profileAliasMiddleware)
	scenario.Use(ph.contextMiddleware)
	// tracingMiddleware runs after profileAliasMiddleware so the span's
	// scenario reflects the canonical "base:pN" form, matching usage records.
	scenario.Use(ph.tracingMiddleware)
	scenario.Use(ph.limitsMiddleware)
	ph.SetupMixinEndpoints(scenario, modelAuth)
	// Claude Code v2.1+ sends HEAD <ANTHROPIC_BASE_URL> as a connectivity
	// check before making any API call. Respond 200 so CC doesn't treat the
	// missing route as a server error and spiral into api_retry storms.
	scenario.HEAD("", func(c *gin.Context) { c.Status(http.StatusOK) })

	// scenario v1 routes with middleware
	scenarioV1 := engine.Group("/tingly/:scenario/v1")
	scenarioV1.Use(middleware.ClearServerIOTimeouts())
	scenarioV1.Use(ph.legacyScenarioAliasMiddleware)
	scenarioV1.Use(ph.profileAliasMiddleware)
	scenarioV1.Use(ph.contextMiddleware)
	scenarioV1.Use(ph.tracingMiddleware)
	scenarioV1.Use(ph.limitsMiddleware)
	ph.SetupMixinEndpoints(scenarioV1, modelAuth)
	scenarioV1.HEAD("", func(c *gin.Context) { c.Status(http.StatusOK) })

	// Amp's backend protocol. With amp.url pointing at this gateway, the Amp
	// CLI sends model calls to /api/provider/<provider>/v1/... (no
	// /tingly/<scenario> prefix) and account/thread calls to /api/... .
	// Model calls are served under the "amp" scenario; account calls are
	// proxied to Amp upstream with the Amp API key. See .design/amp.md.
	ampProvider := engine.Group("/api/provider/:provider")
	ampProvider.Use(middleware.ClearServerIOTimeouts())
	ampProvider.Use(ph.ampScenarioMiddleware)
	ampProvider.Use(ph.contextMiddleware)
	ampProvider.Use(ph.tracingMiddleware)
	ampProvider.Use(ph.limitsMiddleware)
	ampProvider.POST("/v1/messages", anthropicErrorConventions, ph.ampLocalAuth, ph.debugHeaderGuard, ph.ampProviderDispatch([]string{"anthropic"}, ph.HandleAnthropicMessages))
	ampProvider.POST("/v1/messages/count_tokens", anthropicErrorConventions, ph.ampLocalAuth, ph.debugHeaderGuard, ph.ampProviderDispatch([]string{"anthropic"}, ph.AnthropicCountTokens))
	ampProvider.POST("/v1/chat/completions", ph.ampLocalAuth, ph.debugHeaderGuard, ph.ampProviderDispatch([]string{"openai"}, ph.HandleOpenAIChatCompletions))
	ampProvider.POST("/v1/responses", ph.ampLocalAuth, ph.debugHeaderGuard, DeclareOperation(OperationResponses), ph.ampProviderDispatch([]string{"openai"}, ph.HandleResponsesCreate))
	ampProvider.GET("/v1/models", ph.ampLocalAuth, ph.debugHeaderGuard, ph.ampModelsDispatch)
	ampProvider.POST("/v1beta/models/*rest", ph.ampLocalAuth, ph.debugHeaderGuard, ph.ampProxyUpstream)

	for _, prefix := range ampPassthroughPrefixes {
		amp := engine.Group(prefix)
		// Threads and telemetry stream for as long as a turn runs.
		amp.Use(middleware.ClearServerIOTimeouts())
		// The passthrough is a reverse proxy to ampcode.com, so it must not be
		// an open relay on a LAN-exposed gateway. Amp's login flow runs before
		// a key exists for this gateway, so /api/auth stays open; everything
		// else needs the same local credential the model routes use.
		if prefix != "/api/auth" {
			amp.Use(ph.ampLocalAuth)
		}
		amp.Any("", ph.ampProxyUpstream)
		amp.Any("/*rest", ph.ampProxyUpstream)
	}
}

// SetupMixinEndpoints registers the protocol-mixed endpoint set (OpenAI +
// Anthropic surfaces on one group), each gated by modelAuth.
func (ph *ProtocolHandler) SetupMixinEndpoints(group *gin.RouterGroup, modelAuth gin.HandlerFunc) {
	for _, op := range []string{"search", "fetch"} {
		group.POST("/tools/"+op, ph.modelAuthChain(modelAuth, ph.deepSeekWebHandler(op))...)
	}
	// Chat completions endpoint (OpenAI compatible)
	group.POST("/chat/completions", ph.modelAuthChain(modelAuth, ph.teamScopeMiddleware, ph.HandleOpenAIChatCompletions)...)

	// Responses API endpoints (OpenAI compatible)
	group.POST("/responses", ph.modelAuthChain(modelAuth, ph.teamScopeMiddleware, DeclareOperation(OperationResponses), ph.HandleResponsesCreate)...)
	group.GET("/responses/:id", ph.modelAuthChain(modelAuth, ph.teamScopeMiddleware, DeclareOperation(OperationResponses), ph.HandleResponsesGet)...)

	// Chat completions endpoint (Anthropic compatible)
	group.POST("/messages", ph.anthropicAuthChain(modelAuth, ph.teamScopeMiddleware, ph.HandleAnthropicMessages)...)
	// Count tokens endpoint (Anthropic compatible)
	group.POST("/messages/count_tokens", ph.anthropicAuthChain(modelAuth, ph.teamScopeMiddleware, ph.AnthropicCountTokens)...)

	// Embeddings endpoint (OpenAI compatible)
	group.POST("/embeddings", ph.modelAuthChain(modelAuth, ph.teamScopeMiddleware, DeclareOperation(OperationEmbeddings), ph.HandleOpenAIEmbeddings)...)

	// Decisions endpoint (OpenAI Decisions API, opaque passthrough)
	group.POST("/decisions", ph.modelAuthChain(modelAuth, ph.teamScopeMiddleware, DeclareOperation(OperationDecisions), ph.HandleOpenAIDecisions)...)
	group.POST("/systemone", ph.modelAuthChain(modelAuth, ph.teamScopeMiddleware, DeclareOperation(OperationDecisions), ph.HandleOpenAIDecisions)...)

	// Image generation endpoint (OpenAI compatible).
	// Routed directly to upstream POST /v1/images/generations; the Responses API
	// (POST /responses with the image_generation tool) is exposed in parallel via
	// the same scenario, with the caller choosing which surface to use.
	group.POST("/images/generations", ph.modelAuthChain(modelAuth, ph.teamScopeMiddleware, DeclareOperation(OperationImageGeneration), ph.HandleOpenAIImageGeneration)...)

	// Image edit endpoint (OpenAI compatible). Accepts the standard multipart
	// wire format plus a JSON mirror with inline base64/data-URL images; the
	// client layer adapts per vendor (Codex uses its native JSON edits
	// endpoint, everyone else gets the SDK's multipart /images/edits).
	group.POST("/images/edits", ph.modelAuthChain(modelAuth, ph.teamScopeMiddleware, DeclareOperation(OperationImageEdit), ph.HandleOpenAIImageEdit)...)

	// Models endpoint (routed by scenario: openai -> OpenAIListModels, anthropic/claude_code -> AnthropicListModels)
	group.GET("/models", ph.modelAuthChain(modelAuth, ph.teamScopeMiddleware, ph.ListModelsByScenario)...)

	// Quota behind the scenario's models, projected per model — read by a
	// downstream tingly-box's quota fetcher (.design/quota-relay.md).
	group.GET("/quota", ph.modelAuthChain(modelAuth, ph.teamScopeMiddleware, ph.HandleScenarioQuota)...)
}

// SetupOpenAIEndpoints registers the OpenAI-only endpoint set on group.
func (ph *ProtocolHandler) SetupOpenAIEndpoints(group *gin.RouterGroup, modelAuth gin.HandlerFunc) {
	// Chat completions endpoint (OpenAI compatible)
	group.POST("/chat/completions", ph.modelAuthChain(modelAuth, ph.HandleOpenAIChatCompletions)...)
	// Models endpoint (OpenAI compatible)
	group.GET("/models", ph.modelAuthChain(modelAuth, ph.HandleOpenAIListModels)...)

	// Responses API endpoints (OpenAI compatible)
	group.POST("/responses", ph.modelAuthChain(modelAuth, DeclareOperation(OperationResponses), ph.HandleResponsesCreate)...)
	group.GET("/responses/:id", ph.modelAuthChain(modelAuth, DeclareOperation(OperationResponses), ph.HandleResponsesGet)...)
}

// SetupAnthropicEndpoints registers the Anthropic-only endpoint set on group.
func (ph *ProtocolHandler) SetupAnthropicEndpoints(group *gin.RouterGroup, modelAuth gin.HandlerFunc) {
	// Chat completions endpoint (Anthropic compatible)
	group.POST("/messages", ph.anthropicAuthChain(modelAuth, ph.HandleAnthropicMessages)...)
	// Count tokens endpoint (Anthropic compatible)
	group.POST("/messages/count_tokens", ph.anthropicAuthChain(modelAuth, ph.AnthropicCountTokens)...)
	// Models endpoint (Anthropic compatible)
	group.GET("/models", ph.anthropicAuthChain(modelAuth, ph.HandleAnthropicListModels)...)
}
