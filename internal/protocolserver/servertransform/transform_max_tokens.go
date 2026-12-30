package servertransform

import (
	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/openai/openai-go/v4"
	"github.com/openai/openai-go/v4/packages/param"
	"github.com/openai/openai-go/v4/responses"

	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/protocol/ops"
	protocoltransform "github.com/tingly-dev/tingly-box/internal/protocol/transform"
)

// MaxTokensDefaultTransform fills max_tokens on an Anthropic request that
// arrived without one. max_tokens is required by the Anthropic protocol, so
// this normalizes the client's own request: it runs in the source half of the
// chain and leaves every other shape alone (see
// .design/protocol-stage-pipeline.md).
type MaxTokensDefaultTransform struct {
	DefaultMaxTokens int
}

// NewMaxTokensDefaultTransform creates a MaxTokensDefaultTransform.
func NewMaxTokensDefaultTransform(defaultMaxTokens int) *MaxTokensDefaultTransform {
	return &MaxTokensDefaultTransform{DefaultMaxTokens: defaultMaxTokens}
}

func (t *MaxTokensDefaultTransform) Name() string { return "max_tokens_default" }

func (t *MaxTokensDefaultTransform) Apply(ctx *protocoltransform.TransformContext) error {
	switch req := ctx.Request.(type) {
	case *anthropic.MessageNewParams:
		if req.MaxTokens == 0 {
			req.MaxTokens = int64(t.DefaultMaxTokens)
		}
	case *anthropic.BetaMessageNewParams:
		if req.MaxTokens == 0 {
			req.MaxTokens = int64(t.DefaultMaxTokens)
		}
	}
	return nil
}

// OutputLimitTransform bounds the upstream-bound request by the model's
// output-token limit on the provider. It runs in the target half of the
// chain, so it sees the provider's own shape and each rule applies only where
// that shape has the field:
//
//   - Every shape: an explicit rule overrides the output-token field(s) with
//     MaxAllowed; otherwise cap them at MaxAllowed when known (> 0). Optional
//     fields that were omitted stay omitted.
//   - Anthropic: a thinking budget over the limit shrinks to
//     max(limit/10, 1024), and a budget that reaches max_tokens is capped to
//     max_tokens-1 (Anthropic requires 1024 <= budget_tokens < max_tokens;
//     max_tokens is the hard operator limit, so the budget yields, and
//     thinking is turned off when max_tokens leaves no room for it). This
//     repair follows Anthropic's wire contract and runs even when MaxAllowed
//     is unknown, using the request's own max_tokens as the limit.
//
// OpenAI Chat / Responses have no budget: an Anthropic client's budget was
// already tiered onto reasoning_effort by the conversion, so it is never
// shrunk to fit a limit it does not travel under (#1897).
//
// MaxAllowed <= 0 means the model's output limit is unknown (the catalog had
// no MaxOutput). Nothing is capped — the client's value passes through to the
// upstream, which enforces the real limit itself (#2842) — but the Anthropic
// budget repair above still applies.
type OutputLimitTransform struct {
	MaxAllowed int
	// Override indicates MaxAllowed comes from an explicit rule, not the catalog.
	Override bool
}

// NewOutputLimitTransform creates an OutputLimitTransform.
func NewOutputLimitTransform(maxAllowed int, override bool) *OutputLimitTransform {
	return &OutputLimitTransform{MaxAllowed: maxAllowed, Override: override}
}

func (t *OutputLimitTransform) Name() string { return "output_limit" }

func (t *OutputLimitTransform) Apply(ctx *protocoltransform.TransformContext) error {
	switch req := ctx.Request.(type) {
	case *anthropic.MessageNewParams:
		t.applyAnthropicV1(req)
	case *anthropic.BetaMessageNewParams:
		t.applyAnthropicBeta(req)
	case *openai.ChatCompletionNewParams:
		t.applyOpenAIChat(req)
	case *responses.ResponseNewParams:
		t.applyOpenAIResponses(req)
	case *protocol.GoogleRequest:
		t.applyGoogle(req)
	}
	return nil
}

// outputLimit is the single precedence rule for every target protocol.
func (t *OutputLimitTransform) outputLimit(value int64) int64 {
	limit := int64(t.MaxAllowed)
	if limit > 0 && (t.Override || value > limit) {
		return limit
	}
	return value
}

func (t *OutputLimitTransform) applyAnthropicV1(req *anthropic.MessageNewParams) {
	req.MaxTokens = t.outputLimit(req.MaxTokens)
	if req.Thinking.OfEnabled == nil {
		return
	}
	if budget, ok := t.fitThinkingBudget(req.Thinking.OfEnabled.BudgetTokens, req.MaxTokens); ok {
		req.Thinking.OfEnabled.BudgetTokens = budget
	} else {
		req.Thinking = anthropic.ThinkingConfigParamUnion{OfDisabled: &anthropic.ThinkingConfigDisabledParam{}}
	}
}

func (t *OutputLimitTransform) applyAnthropicBeta(req *anthropic.BetaMessageNewParams) {
	req.MaxTokens = t.outputLimit(req.MaxTokens)
	if req.Thinking.OfEnabled == nil {
		return
	}
	if budget, ok := t.fitThinkingBudget(req.Thinking.OfEnabled.BudgetTokens, req.MaxTokens); ok {
		req.Thinking.OfEnabled.BudgetTokens = budget
	} else {
		req.Thinking = anthropic.BetaThinkingConfigParamUnion{OfDisabled: &anthropic.BetaThinkingConfigDisabledParam{}}
	}
}

// fitThinkingBudget keeps an Anthropic thinking budget within the model limit
// and within Anthropic's wire rule (ops.FitAnthropicThinkingBudget). A budget
// over the model limit first shrinks to max(1024, limit/10). ok is false when
// max_tokens leaves no room for a valid budget: the output limit is a passive
// fit, so the caller turns thinking off rather than failing the request.
func (t *OutputLimitTransform) fitThinkingBudget(budget, maxTokens int64) (fitted int64, ok bool) {
	maxAllowed := int64(t.MaxAllowed)
	if maxAllowed <= 0 {
		maxAllowed = maxTokens
	}
	if budget > maxAllowed {
		budget = max(ops.MinAnthropicThinkingBudget, maxAllowed/10)
	}
	return ops.FitAnthropicThinkingBudget(budget, maxTokens)
}

// optionalOutputLimit preserves omitted and explicit null values. Only a
// present budget is rewritten, without introducing competing Chat fields.
func (t *OutputLimitTransform) optionalOutputLimit(value param.Opt[int64]) param.Opt[int64] {
	if value.Valid() {
		if next := t.outputLimit(value.Value); next != value.Value {
			return param.NewOpt(next)
		}
	}
	return value
}

func (t *OutputLimitTransform) applyOpenAIChat(req *openai.ChatCompletionNewParams) {
	req.MaxTokens = t.optionalOutputLimit(req.MaxTokens)
	req.MaxCompletionTokens = t.optionalOutputLimit(req.MaxCompletionTokens)
}

func (t *OutputLimitTransform) applyOpenAIResponses(req *responses.ResponseNewParams) {
	req.MaxOutputTokens = t.optionalOutputLimit(req.MaxOutputTokens)
}

func (t *OutputLimitTransform) applyGoogle(req *protocol.GoogleRequest) {
	if req.Config != nil && req.Config.MaxOutputTokens > 0 {
		req.Config.MaxOutputTokens = int32(t.outputLimit(int64(req.Config.MaxOutputTokens)))
	}
}
