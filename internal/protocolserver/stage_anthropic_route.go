package protocolserver

import (
	"context"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/gin-gonic/gin"

	guardrailscore "github.com/tingly-dev/tingly-box/internal/guardrails/core"
	guardrailspipeline "github.com/tingly-dev/tingly-box/internal/guardrails/pipeline"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/protocol/request"
	"github.com/tingly-dev/tingly-box/internal/protocol/stage"
	"github.com/tingly-dev/tingly-box/internal/protocol/stage/toolround"
	"github.com/tingly-dev/tingly-box/internal/protocol/stage/upstream"
	"github.com/tingly-dev/tingly-box/internal/protocol/transform"
	"github.com/tingly-dev/tingly-box/internal/protocolserver/servertransform"
	"github.com/tingly-dev/tingly-box/internal/recording"
	mcp "github.com/tingly-dev/tingly-box/internal/toolengine"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// serveAnthropicBetaStage serves an Anthropic Beta client on an Anthropic
// provider through the Protocol Stage pipeline.
func (ph *ProtocolHandler) serveAnthropicBetaStage(c *gin.Context, reqCtx *transform.TransformContext, rule *typ.Rule, provider *typ.Provider, isStreaming bool) {
	req := reqCtx.Request.(*anthropic.BetaMessageNewParams)
	ph.serveAnthropicOnAnthropic(c, reqCtx, rule, provider, isStreaming, protocol.TypeAnthropicBeta, req, upstream.AnthropicWireBeta)
}

// serveAnthropicV1Stage serves an Anthropic V1 client on an Anthropic provider
// through the Protocol Stage pipeline. The V1 request is
// upgraded to Beta at this edge (lossless, pinned by the V1/Beta equivalence
// corpus) and reaches the provider over the V1 wire as before; the answer is
// downgraded back to V1 by the adapter.
func (ph *ProtocolHandler) serveAnthropicV1Stage(c *gin.Context, reqCtx *transform.TransformContext, rule *typ.Rule, provider *typ.Provider, isStreaming bool) {
	v1 := reqCtx.Request.(*anthropic.MessageNewParams)
	req, err := request.ConvertAnthropicV1ToBetaRequestWithError(v1)
	if err != nil {
		ph.FailAttemptSetup(c, err)
		return
	}
	ph.serveAnthropicOnAnthropic(c, reqCtx, rule, provider, isStreaming, protocol.TypeAnthropicV1, req, upstream.AnthropicWireV1)
}

func (ph *ProtocolHandler) serveAnthropicOnAnthropic(c *gin.Context, reqCtx *transform.TransformContext, rule *typ.Rule, provider *typ.Provider, isStreaming bool, client protocol.APIType, req *anthropic.BetaMessageNewParams, wire upstream.AnthropicWire) {
	terminal, err := upstream.NewAnthropic(upstream.Config{
		Clients:  ph.deps.ClientPool,
		Provider: provider,
		Model:    reqCtx.RequestModel,
	}, wire)
	if err != nil {
		ph.FailAttemptSetup(c, err)
		return
	}
	ph.serveAnthropicPipeline(c, anthropicRoute{
		Client: client, Request: req, Rule: rule, Provider: provider,
		ActualModel: reqCtx.RequestModel, ResponseModel: reqCtx.ResponseModel, Streaming: isStreaming,
		RuleFlags:    reqCtx.RuleFlags,
		NativeSearch: reqCtx.Extra[servertransform.NativeSearchReplacedKey] == true,
	}, terminal)
}

// anthropicRoute identifies one Anthropic client attempt on the pipeline.
type anthropicRoute struct {
	Client        protocol.APIType
	Request       *anthropic.BetaMessageNewParams
	Rule          *typ.Rule
	Provider      *typ.Provider
	ActualModel   string
	ResponseModel string
	Streaming     bool
	// RuleFlags are the request's resolved rule flags (rule + scenario
	// inheritance); the Tool Round Stage reads web_tool to decide whether the
	// MCP owner runs for this request.
	RuleFlags typ.RuleFlags
	// NativeSearch: the client's native web_search was replaced by the
	// builtin Web Search, so its runs are presented as Anthropic's own.
	NativeSearch bool
	// Placeholders replace native web tools tingly-box cannot run.
	Placeholders map[string]toolround.Placeholder
	Finish       func(*anthropic.BetaMessage) (*anthropic.BetaMessage, error)
}

// serveAnthropicPipeline serves an Anthropic client's prepared Beta request
// over providerSide, a Beta endpoint reaching the provider (directly, or
// through a Bridge to the provider's protocol). The Tool Round Stage decides
// every tool call - Guardrails first, then MCP ownership - when either is on
// for the request, and is left out otherwise, so a plain request reaches the
// provider and the client exactly as before.
func (ph *ProtocolHandler) serveAnthropicPipeline(c *gin.Context, route anthropicRoute, providerSide stage.Endpoint) {
	config := ph.toolRoundConfig(c, route.Provider, route.ActualModel, true, route.RuleFlags)
	if route.NativeSearch && config.Owner != nil {
		config.WebSearchTool = nativeSearchWireName()
	}
	config.Placeholders = route.Placeholders
	if len(route.Placeholders) > 0 {
		config.OnPlaceholderCall = onPlaceholderCall(c)
	}
	endpoint, err := stage.Compose(providerSide, toolround.New(config))
	if err != nil {
		ph.FailAttemptSetup(c, err)
		return
	}

	ph.ServeStageAnthropic(c, endpoint, StageAnthropicAttempt{
		Client:        route.Client,
		Request:       route.Request,
		Rule:          route.Rule,
		Provider:      route.Provider,
		ActualModel:   route.ActualModel,
		ResponseModel: route.ResponseModel,
		Streaming:     route.Streaming,
		Finish:        route.Finish,
	})
}

// toolRoundConfig returns the Tool Round Stage's Owner (MCP) and Gate
// (Guardrails) for one request, each set only when the feature is on.
// requestScreened says the client's request already went through the request
// guardrails before the transform chain, so the gate does not screen it again.
func (ph *ProtocolHandler) toolRoundConfig(c *gin.Context, provider *typ.Provider, actualModel string, requestScreened bool, flags typ.RuleFlags) toolround.Config {
	var config toolround.Config
	if ph.serverToolsActive(flags) {
		executor := mcp.NewServerToolExecutor(newServerOpsAdapter(ph, recording.FromGin(c)))
		config.Owner = mcp.NewAnthropicBetaOwner(ph.deps.MCPRuntime.VirtualRegistry(), executor, provider.UUID)
	}
	if ph.guardrailsEnabledForScenario(GetTrackingContextScenario(c)) {
		base := BuildGuardrailsBaseInput(c, actualModel, provider, guardrailscore.DirectionResponse, nil)
		base.State.CredentialMask = EnsureGuardrailsCredentialMaskState(c)
		gate := guardrailspipeline.NewToolRoundGate(ph.currentGuardrailsRuntime(), base)
		if requestScreened {
			config.Gate = requestScreenedGate{gate}
		} else {
			config.Gate = gate
		}
	}
	return config
}

// requestScreenedGate is the Guardrails gate for a request whose client-side
// screening already ran before the transform chain
// (ApplyGuardrailsToAnthropicV1[Beta]Request in runAnthropic*Attempt), with
// the same credential mask state, so the gate does not screen it again.
type requestScreenedGate struct {
	*guardrailspipeline.ToolRoundGate
}

func (requestScreenedGate) Request(context.Context, *anthropic.BetaMessageNewParams) error {
	return nil
}
