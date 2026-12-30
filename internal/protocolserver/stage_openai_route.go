package protocolserver

import (
	"fmt"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/gin-gonic/gin"
	"github.com/openai/openai-go/v4"
	"github.com/openai/openai-go/v4/responses"

	"github.com/tingly-dev/tingly-box/internal/protocol/request"
	"github.com/tingly-dev/tingly-box/internal/protocol/stage"
	"github.com/tingly-dev/tingly-box/internal/protocol/stage/toolround"
	"github.com/tingly-dev/tingly-box/internal/protocol/stage/upstream"
	"github.com/tingly-dev/tingly-box/internal/protocol/toolnamespace"
	"github.com/tingly-dev/tingly-box/internal/protocol/transform"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// serveOpenAIOnAnthropic serves an OpenAI client (Chat or Responses) on an
// Anthropic provider through the Protocol Stage pipeline:
//
//	adapter -> [Tool Round Stage, Beta] -> provider transforms (Beta)
//	        -> upstream endpoint (Beta wire)
//
// source is the client's request after the source half of the transform
// chain. It is converted to Beta at this edge, as BaseTransform does, and the
// adapter converts the Beta answer back, so Beta - the provider's own
// protocol - is the only one the pipeline works in.
func (ph *ProtocolHandler) serveOpenAIOnAnthropic(c *gin.Context, plan *attemptPlan, source *transform.TransformContext, rule *typ.Rule, responseModel string, isStreaming bool) {
	provider, requestModel := plan.Provider, plan.Model
	req, err := openAIBetaRequest(source)
	if err != nil {
		ph.FailAttemptSetup(c, err)
		return
	}
	if c.GetHeader("X-Tingly-Debug-Routing") == "1" {
		setProbeUpstreamHeaders(c, source, rule, provider)
	}

	terminal, err := upstream.NewAnthropic(upstream.Config{
		Clients:  ph.deps.ClientPool,
		Provider: provider,
		Model:    requestModel,
	}, upstream.AnthropicWireBeta)
	if err != nil {
		ph.FailAttemptSetup(c, err)
		return
	}
	target := plan.Target
	// OpenAI clients get no request guardrails before the chain, so the gate
	// screens the converted request itself.
	endpoint, err := stage.Compose(terminal,
		toolround.New(ph.toolRoundConfig(c, provider, requestModel, false, source.RuleFlags)),
		newTargetTransformStage(target, source, ph.targetTransforms(c, plan)),
	)
	if err != nil {
		ph.FailAttemptSetup(c, err)
		return
	}

	stripUsage := shouldStripChatUsage(source)
	// A Responses client's namespaced tool calls come back from the flat
	// pipeline and are restored from the request's tools.
	var namespaces toolnamespace.Index
	if client, ok := source.Request.(*responses.ResponseNewParams); ok {
		namespaces = toolnamespace.IndexOf(client.Tools)
	}
	ph.ServeStageOpenAI(c, endpoint, StageOpenAIAttempt{
		Client:             source.SourceAPI,
		Request:            req,
		Provider:           provider,
		ActualModel:        requestModel,
		ResponseModel:      responseModel,
		Streaming:          isStreaming,
		DisableStreamUsage: stripUsage,
		StripUsage:         stripUsage,
		Namespaces:         namespaces,
	})
}

// openAIBetaRequest converts the client's OpenAI request to Beta, as
// BaseTransform does for an Anthropic Beta target.
func openAIBetaRequest(source *transform.TransformContext) (*anthropic.BetaMessageNewParams, error) {
	var req *anthropic.BetaMessageNewParams
	switch client := source.Request.(type) {
	case *openai.ChatCompletionNewParams:
		// A rule-level fill (source.Config.MaxTokens) wins; otherwise keep the
		// historical 4096 default for a Chat client that omitted its limit.
		fill := source.Config.MaxTokens
		if fill <= 0 {
			fill = 4096
		}
		req = request.ConvertOpenAIToAnthropicRequest(client, fill)
	case *responses.ResponseNewParams:
		req = request.ConvertOpenAIResponsesToAnthropicBetaRequest(*client, source.Config.MaxTokens)
	default:
		return nil, errUnexpectedRequest(source.Request)
	}
	if req == nil {
		return nil, fmt.Errorf("stage route: converting the %s request to Anthropic Beta returned nil", source.SourceAPI)
	}
	return req, nil
}
