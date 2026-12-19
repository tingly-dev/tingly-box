package transform

import (
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/openai/openai-go/v4"
	"github.com/openai/openai-go/v4/responses"
	"github.com/openai/openai-go/v4/shared"
	"github.com/tingly-dev/tingly-box/internal/protocol"
)

func TestThinkingLevelsTransform_OpenAIChat(t *testing.T) {
	cases := []struct {
		name   string
		effort shared.ReasoningEffort
		levels []string
		want   shared.ReasoningEffort
	}{
		{"allowed level kept", "high", []string{"low", "high", "max"}, "high"},
		{"clamped down", "medium", []string{"low", "high", "max"}, "low"},
		{"stepped up", "minimal", []string{"low", "high"}, "low"},
		{"none on mandatory thinking", "none", []string{"low", "high"}, "low"},
		{"none allowed", "none", []string{"none", "low"}, "none"},
		{"none becomes off when only off is allowed", "none", []string{"off", "low"}, ""},
		{"off becomes none when only none is allowed", "", []string{"none"}, ""},
		{"ultra clamps down", "ultra", []string{"low", "max"}, "max"},
		{"max steps up to ultra verbatim", "max", []string{"ultra"}, "ultra"},
		{"custom level kept", "turbo", []string{"low", "turbo"}, "turbo"},
		{"high clamps to an allowed ladder level, never a custom one", "high", []string{"low", "turbo"}, "low"},
		{"no level left alone", "", []string{"low"}, ""},
		{"empty set is a no-op", "xhigh", nil, "xhigh"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req := &openai.ChatCompletionNewParams{ReasoningEffort: c.effort}
			ctx := &TransformContext{Request: req}
			if err := NewThinkingLevelsTransform(c.levels).Apply(ctx); err != nil {
				t.Fatalf("apply: %v", err)
			}
			if req.ReasoningEffort != c.want {
				t.Errorf("reasoning_effort = %q, want %q", req.ReasoningEffort, c.want)
			}
		})
	}
}

func TestThinkingLevelsTransform_OpenAIChatFromConversionConfig(t *testing.T) {
	// An Anthropic->Chat conversion leaves the effort in the config, not on
	// the request; the clamp must see it and keep both in sync.
	req := &openai.ChatCompletionNewParams{}
	ctx := &TransformContext{Request: req}
	ctx.Config.OpenAIConfig = &protocol.OpenAIConfig{HasThinking: true, ReasoningEffort: "xhigh"}
	if err := NewThinkingLevelsTransform([]string{"low", "high"}).Apply(ctx); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if req.ReasoningEffort != "high" || ctx.Config.OpenAIConfig.ReasoningEffort != "high" {
		t.Errorf("req=%q config=%q, want high/high", req.ReasoningEffort, ctx.Config.OpenAIConfig.ReasoningEffort)
	}
}

func TestThinkingLevelsTransform_OpenAIResponses(t *testing.T) {
	req := &responses.ResponseNewParams{Reasoning: shared.ReasoningParam{Effort: "xhigh"}}
	ctx := &TransformContext{Request: req}
	if err := NewThinkingLevelsTransform([]string{"high", "low", "medium"}).Apply(ctx); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if req.Reasoning.Effort != "high" {
		t.Errorf("reasoning.effort = %q, want high", req.Reasoning.Effort)
	}
}

func TestThinkingLevelsTransform_AnthropicEffort(t *testing.T) {
	req := &anthropic.MessageNewParams{
		MaxTokens:    64000,
		Thinking:     anthropic.ThinkingConfigParamUnion{OfAdaptive: &anthropic.ThinkingConfigAdaptiveParam{}},
		OutputConfig: anthropic.OutputConfigParam{Effort: anthropic.OutputConfigEffortMax},
	}
	ctx := &TransformContext{Request: req}
	if err := NewThinkingLevelsTransform([]string{"low", "medium"}).Apply(ctx); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if req.Thinking.OfAdaptive == nil || req.OutputConfig.Effort != anthropic.OutputConfigEffortMedium {
		t.Errorf("thinking=%#v effort=%q, want adaptive/medium", req.Thinking, req.OutputConfig.Effort)
	}
}

func TestThinkingLevelsTransform_AnthropicBudget(t *testing.T) {
	// budget 31999 reads as max; only low/medium allowed -> medium budget.
	req := &anthropic.MessageNewParams{
		MaxTokens: 64000,
		Thinking:  anthropic.ThinkingConfigParamOfEnabled(31999),
	}
	ctx := &TransformContext{Request: req}
	if err := NewThinkingLevelsTransform([]string{"low", "medium"}).Apply(ctx); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if req.Thinking.OfEnabled == nil || req.Thinking.OfEnabled.BudgetTokens != 10240 {
		t.Errorf("thinking = %#v, want enabled with the medium budget", req.Thinking)
	}
}

func TestThinkingLevelsTransform_AnthropicDisabled(t *testing.T) {
	disabled := func() *anthropic.MessageNewParams {
		return &anthropic.MessageNewParams{
			MaxTokens: 64000,
			Thinking:  anthropic.ThinkingConfigParamUnion{OfDisabled: &anthropic.ThinkingConfigDisabledParam{}},
		}
	}
	// Off allowed: untouched.
	req := disabled()
	if err := NewThinkingLevelsTransform([]string{"off", "high"}).Apply(&TransformContext{Request: req}); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if req.Thinking.OfDisabled == nil {
		t.Errorf("thinking = %#v, want disabled", req.Thinking)
	}
	// Thinking mandatory: lowest allowed level.
	req = disabled()
	if err := NewThinkingLevelsTransform([]string{"high", "max"}).Apply(&TransformContext{Request: req}); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if req.Thinking.OfDisabled != nil || req.OutputConfig.Effort != anthropic.OutputConfigEffortHigh {
		t.Errorf("thinking=%#v effort=%q, want enabled at high", req.Thinking, req.OutputConfig.Effort)
	}
}

func TestThinkingLevelsTransform_NoThinkingNotEnabled(t *testing.T) {
	req := &anthropic.MessageNewParams{MaxTokens: 64000}
	if err := NewThinkingLevelsTransform([]string{"high"}).Apply(&TransformContext{Request: req}); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if req.Thinking.OfEnabled != nil || req.Thinking.OfAdaptive != nil || req.OutputConfig.Effort != "" {
		t.Errorf("a request without thinking must stay without it, got %#v / %q", req.Thinking, req.OutputConfig.Effort)
	}
}

func TestThinkingLevelsTransform_NoneWrittenVerbatim(t *testing.T) {
	// Only OpenAI's "none" is allowed: a disabled request (cleared effort,
	// HasThinking=false) has no level, so it stays as is; an explicit high
	// becomes the literal "none".
	req := &openai.ChatCompletionNewParams{ReasoningEffort: "high"}
	ctx := &TransformContext{Request: req}
	if err := NewThinkingLevelsTransform([]string{"none"}).Apply(ctx); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if req.ReasoningEffort != "none" || ctx.Config.OpenAIConfig.HasThinking {
		t.Errorf("reasoning_effort=%q hasThinking=%v, want none/false", req.ReasoningEffort, ctx.Config.OpenAIConfig.HasThinking)
	}
}

func TestThinkingLevelsTransform_AnthropicVerbatim(t *testing.T) {
	for _, c := range []struct {
		levels []string
		want   anthropic.OutputConfigEffort
	}{
		{[]string{"ultra"}, "ultra"},
		{[]string{"max", "turbo"}, "max"},
	} {
		req := &anthropic.MessageNewParams{
			MaxTokens:    64000,
			Thinking:     anthropic.ThinkingConfigParamUnion{OfAdaptive: &anthropic.ThinkingConfigAdaptiveParam{}},
			OutputConfig: anthropic.OutputConfigParam{Effort: anthropic.OutputConfigEffortXhigh},
		}
		if err := NewThinkingLevelsTransform(c.levels).Apply(&TransformContext{Request: req}); err != nil {
			t.Fatalf("apply: %v", err)
		}
		if req.Thinking.OfAdaptive == nil || req.OutputConfig.Effort != c.want {
			t.Errorf("levels %v: thinking=%#v effort=%q, want adaptive/%q", c.levels, req.Thinking, req.OutputConfig.Effort, c.want)
		}
	}
}
