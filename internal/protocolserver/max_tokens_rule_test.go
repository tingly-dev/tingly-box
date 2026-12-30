package protocolserver

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/gin-gonic/gin"
	"github.com/openai/openai-go/v4/responses"

	"github.com/tingly-dev/tingly-box/internal/catalog"
	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// newRuleMaxTokensHandler builds a handler over the embedded catalog and a
// temp config whose fill default is defaultMaxTokens.
func newRuleMaxTokensHandler(t *testing.T, defaultMaxTokens int) (*ProtocolHandler, *config.Config) {
	t.Helper()
	t.Setenv("HOME", t.TempDir()) // keep the catalog cache off the real home
	tm := catalog.NewProviderCatalogManager(catalog.EmbeddedOnly())
	if err := tm.Initialize(context.Background()); err != nil {
		t.Fatalf("Initialize: %v", err)
	}
	cfg, err := config.NewConfig(
		config.WithConfigDir(t.TempDir()),
		config.WithDisableMigration(),
		config.WithDisableBuiltIn(),
	)
	if err != nil {
		t.Fatalf("NewConfig: %v", err)
	}
	if err := cfg.SetDefaultMaxTokens(defaultMaxTokens); err != nil {
		t.Fatalf("SetDefaultMaxTokens: %v", err)
	}
	return NewHandler(ProtocolHandlerDeps{Config: cfg, TemplateManager: tm}), cfg
}

func planFor(t *testing.T, ph *ProtocolHandler, rule *typ.Rule, provider *typ.Provider, model string, source protocol.APIType, scenario typ.RuleScenario) *attemptPlan {
	t.Helper()
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/", nil)
	plan, err := ph.planAttempt(c, rule, provider, model, source, scenario, nil)
	if err != nil {
		t.Fatalf("planAttempt: %v", err)
	}
	return plan
}

var unknownAnthropicProvider = &typ.Provider{
	Name: "custom-anthropic", APIStyle: protocol.APIStyleAnthropic, APIBase: "https://llm.internal.example",
}

// TestRuleMaxOutputTokensPriority pins the explicit rule value over both a
// catalog-known limit and the global unknown-model fallback. It is also the fill.
func TestRuleMaxOutputTokensPriority(t *testing.T) {
	ph, cfg := newRuleMaxTokensHandler(t, 4096)
	knownProvider := &typ.Provider{Name: "openai", APIStyle: protocol.APIStyleOpenAI, APIBase: "https://api.openai.com/v1"}
	if err := cfg.SetUnknownModelMaxTokens(20000); err != nil {
		t.Fatalf("SetUnknownModelMaxTokens: %v", err)
	}
	rule := &typ.Rule{Flags: typ.RuleFlags{MaxOutputTokens: 3000}}

	known := planFor(t, ph, rule, knownProvider, "gpt-6.2-sol", protocol.TypeAnthropicV1, typ.ScenarioAnthropic)
	if known.MaxAllowed != 3000 {
		t.Errorf("known model MaxAllowed = %d, want the rule 3000 (rule overrides the catalog)", known.MaxAllowed)
	}
	if known.FillMaxTokens() != 3000 {
		t.Errorf("known model FillMaxTokens = %d, want the rule value 3000", known.FillMaxTokens())
	}

	unknown := planFor(t, ph, rule, unknownAnthropicProvider, "custom-model", protocol.TypeAnthropicV1, typ.ScenarioAnthropic)
	if unknown.MaxAllowed != 3000 {
		t.Errorf("unknown model MaxAllowed = %d, want the rule 3000 (not the global 20000)", unknown.MaxAllowed)
	}

	// Without a rule, the global fallback still applies to an unknown model,
	// proving the rule value wins over it.
	baselineUnknown := planFor(t, ph, &typ.Rule{}, unknownAnthropicProvider, "custom-model", protocol.TypeAnthropicV1, typ.ScenarioAnthropic)
	if baselineUnknown.MaxAllowed != 20000 {
		t.Errorf("baseline unknown MaxAllowed = %d, want the global fallback 20000", baselineUnknown.MaxAllowed)
	}

	// With no rule, existing behavior holds: a known model keeps its catalog
	// limit and an unknown one is uncapped unless the global fallback is set.
	baselineKnown := planFor(t, ph, &typ.Rule{}, knownProvider, "gpt-6.2-sol", protocol.TypeAnthropicV1, typ.ScenarioAnthropic)
	if baselineKnown.MaxAllowed != 128000 {
		t.Errorf("baseline known MaxAllowed = %d, want the catalog 128000", baselineKnown.MaxAllowed)
	}
}

// TestRuleMaxOutputTokensClampsExplicitClientValue checks the downward override.
func TestRuleMaxOutputTokensClampsExplicitClientValue(t *testing.T) {
	ph, _ := newRuleMaxTokensHandler(t, 4096)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/", nil)

	rule := &typ.Rule{Flags: typ.RuleFlags{MaxOutputTokens: 3000}}
	plan := planFor(t, ph, rule, unknownAnthropicProvider, "custom-model", protocol.TypeAnthropicV1, typ.ScenarioAnthropic)

	req := &protocol.AnthropicMessagesRequest{MessageNewParams: &anthropic.MessageNewParams{Model: "custom-model", MaxTokens: 5000}}
	ctx, err := ph.TransformAnthropicV1(c, req, plan, false, typ.ScenarioAnthropic)
	if err != nil {
		t.Fatalf("TransformAnthropicV1: %v", err)
	}
	msg := ctx.Request.(*anthropic.MessageNewParams)
	if msg.MaxTokens != 3000 {
		t.Errorf("explicit max_tokens = %d, want the rule cap 3000", msg.MaxTokens)
	}
}

// TestRuleMaxOutputTokensFillsOmittedAnthropic pins the fill semantics: a rule
// value fills a required but omitted max_tokens ahead of the server default.
func TestRuleMaxOutputTokensFillsOmittedAnthropic(t *testing.T) {
	ph, _ := newRuleMaxTokensHandler(t, 4096)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/", nil)

	rule := &typ.Rule{Flags: typ.RuleFlags{MaxOutputTokens: 3000}}
	plan := planFor(t, ph, rule, unknownAnthropicProvider, "custom-model", protocol.TypeAnthropicV1, typ.ScenarioAnthropic)

	req := &protocol.AnthropicMessagesRequest{MessageNewParams: &anthropic.MessageNewParams{Model: "custom-model"}}
	ctx, err := ph.TransformAnthropicV1(c, req, plan, false, typ.ScenarioAnthropic)
	if err != nil {
		t.Fatalf("TransformAnthropicV1: %v", err)
	}
	msg := ctx.Request.(*anthropic.MessageNewParams)
	if msg.MaxTokens != 3000 {
		t.Errorf("upstream-bound max_tokens = %d, want the rule fill 3000", msg.MaxTokens)
	}
}

// TestResponsesRuleMaxOutputTokensWinsOverGlobalFill pins the conversion fill
// precedence: Responses → Anthropic with no max_output_tokens uses the rule
// value rather than the model/default fill.
func TestResponsesRuleMaxOutputTokensWinsOverGlobalFill(t *testing.T) {
	ph, _ := newRuleMaxTokensHandler(t, 4096)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/", nil)

	rule := &typ.Rule{Flags: typ.RuleFlags{MaxOutputTokens: 3000}}
	plan := planFor(t, ph, rule, unknownAnthropicProvider, "custom-model", protocol.TypeOpenAIResponses, typ.ScenarioOpenAI)

	req := &protocol.ResponseCreateRequest{ResponseNewParams: &responses.ResponseNewParams{Model: "custom-model"}}
	ctx, err := ph.TransformOpenAIResponses(c, req, plan, false, typ.ScenarioOpenAI)
	if err != nil {
		t.Fatalf("TransformOpenAIResponses: %v", err)
	}
	beta, err := openAIBetaRequest(ctx)
	if err != nil {
		t.Fatalf("openAIBetaRequest: %v", err)
	}
	if beta.MaxTokens != 3000 {
		t.Errorf("converted Anthropic max_tokens = %d, want the rule fill 3000", beta.MaxTokens)
	}
}

// TestRuleMaxOutputTokensRaisesClaudeCodeBudget exercises the beta wire path
// used by Claude Code with a 128K client budget and a 256K rule.
func TestRuleMaxOutputTokensRaisesClaudeCodeBudget(t *testing.T) {
	ph, _ := newRuleMaxTokensHandler(t, 4096)
	provider := &typ.Provider{Name: "anthropic", APIStyle: protocol.APIStyleAnthropic, APIBase: "https://api.anthropic.com"}
	for _, tc := range []struct {
		name   string
		model  string
		rule   int
		client int64
		want   int64
	}{
		{"explicit above catalog", "claude-sonnet-4-6", 256000, 128000, 256000},
		{"explicit below client", "claude-sonnet-4-6", 64000, 128000, 64000},
		{"auto catalog", "claude-sonnet-4-6", 0, 256000, 128000},
		{"auto unknown", "unlisted-model", 0, 256000, 256000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest("POST", "/", nil)
			rule := &typ.Rule{Flags: typ.RuleFlags{MaxOutputTokens: tc.rule}}
			plan := planFor(t, ph, rule, provider, tc.model, protocol.TypeAnthropicBeta, typ.ScenarioClaudeCode)
			req := &protocol.AnthropicBetaMessagesRequest{BetaMessageNewParams: &anthropic.BetaMessageNewParams{Model: anthropic.Model(tc.model), MaxTokens: tc.client}}
			ctx, err := ph.TransformAnthropicBeta(c, req, plan, false, typ.ScenarioClaudeCode)
			if err != nil {
				t.Fatal(err)
			}
			msg := ctx.Request.(*anthropic.BetaMessageNewParams)
			if msg.MaxTokens != tc.want {
				t.Fatalf("max_tokens=%d, want %d", msg.MaxTokens, tc.want)
			}
		})
	}
}
