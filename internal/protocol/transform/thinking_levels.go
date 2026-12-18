package transform

import (
	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/openai/openai-go/v4"
	"github.com/openai/openai-go/v4/responses"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/protocol/thinking"
)

// ThinkingLevelsTransform clamps the request's thinking level into the
// route's allowed set (rule thinking_levels flag, else the model catalog;
// see .design/thinking-levels.md). It runs last in the preVendor slot, after
// RuleThinkingTransform, so it sees the final level whether it came from the
// client, the scenario or the rule. A request without a thinking level is
// left alone: the set bounds what is sent, it never turns thinking on.
//
// Covered shapes: Anthropic (v1 + beta), OpenAI Chat, OpenAI Responses.
// The level is rewritten through RuleThinkingTransform, so dialect mapping
// and the metadata sync stay in one place.
type ThinkingLevelsTransform struct {
	Levels []string
}

// NewThinkingLevelsTransform returns a transform clamping into levels
// (ladder values, any order).
func NewThinkingLevelsTransform(levels []string) *ThinkingLevelsTransform {
	return &ThinkingLevelsTransform{Levels: thinking.NormalizeLevels(levels)}
}

func (t *ThinkingLevelsTransform) Name() string { return "thinking_levels" }

func (t *ThinkingLevelsTransform) Apply(ctx *TransformContext) error {
	if len(t.Levels) == 0 {
		return nil
	}
	level := requestThinkingLevel(ctx)
	if level == thinking.LevelDefault {
		return nil
	}
	clamped := thinking.Clamp(level, t.Levels)
	if clamped == level {
		return nil
	}
	return NewRuleThinkingTransform(clamped).Apply(ctx)
}

// requestThinkingLevel reads the request's thinking level on the ladder:
// "" when it carries none (or one the transform cannot place), "off" when
// thinking is explicitly disabled.
func requestThinkingLevel(ctx *TransformContext) string {
	switch r := ctx.Request.(type) {
	case *anthropic.MessageNewParams:
		if r.Thinking.OfDisabled != nil {
			return thinking.LevelOff
		}
		if r.OutputConfig.Effort != "" {
			return string(r.OutputConfig.Effort)
		}
		if r.Thinking.OfEnabled != nil {
			return thinking.EffortFromBudget(r.Thinking.OfEnabled.BudgetTokens)
		}
	case *anthropic.BetaMessageNewParams:
		if r.Thinking.OfDisabled != nil {
			return thinking.LevelOff
		}
		if r.OutputConfig.Effort != "" {
			return string(r.OutputConfig.Effort)
		}
		if r.Thinking.OfEnabled != nil {
			return thinking.EffortFromBudget(r.Thinking.OfEnabled.BudgetTokens)
		}
	case *openai.ChatCompletionNewParams:
		return openAILevel(string(r.ReasoningEffort), ctx.Config.OpenAIConfig)
	case *responses.ResponseNewParams:
		return openAILevel(string(r.Reasoning.Effort), ctx.Config.ResponsesConfig)
	}
	return thinking.LevelDefault
}

// openAILevel mirrors the vendor stage's resolution order: the request field
// first, then the effort a protocol conversion left in the config.
func openAILevel(effort string, cfg *protocol.OpenAIConfig) string {
	if effort == "" && cfg != nil && cfg.HasThinking {
		effort = string(cfg.ReasoningEffort)
	}
	if effort == "none" {
		return thinking.LevelOff
	}
	return effort
}
