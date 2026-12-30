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
	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// TestPlanAttemptMaxAllowedSeparatesLimitAndDefault pins the #2842 split:
// MaxAllowed is the model's known output limit (0 when unknown), while
// DefaultMaxTokens is only the fill value for a client that omitted
// max_tokens. The configured default must never become an unknown model's
// hard cap.
func TestPlanAttemptMaxAllowedSeparatesLimitAndDefault(t *testing.T) {
	// A distinct fill value proves it is not reused as the unknown cap.
	ph, cfg := newMaxTokensPlanHandler(t, 4096)
	plan := func(provider *typ.Provider, model string) *attemptPlan {
		t.Helper()
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("POST", "/", nil)
		p, err := ph.planAttempt(c, &typ.Rule{}, provider, model, protocol.TypeOpenAIChat, typ.ScenarioOpenAI, nil)
		if err != nil {
			t.Fatalf("planAttempt: %v", err)
		}
		return p
	}

	knownProvider := &typ.Provider{Name: "openai", APIStyle: protocol.APIStyleOpenAI, APIBase: "https://api.openai.com/v1"}
	if got := plan(knownProvider, "gpt-6.2-sol").MaxAllowed; got != 128000 {
		t.Errorf("known model MaxAllowed = %d, want 128000", got)
	}

	custom := &typ.Provider{Name: "custom", APIStyle: protocol.APIStyleOpenAI, APIBase: "https://llm.internal.example/v1"}
	p := plan(custom, "custom-model")
	if p.MaxAllowed != 0 {
		t.Errorf("unknown model MaxAllowed = %d, want 0 (no cap)", p.MaxAllowed)
	}
	if p.DefaultMaxTokens != 4096 {
		t.Errorf("DefaultMaxTokens = %d, want the configured fill value 4096", p.DefaultMaxTokens)
	}

	// Opt-in fallback: the same unknown model gets the configured cap.
	if err := cfg.SetUnknownModelMaxTokens(20000); err != nil {
		t.Fatalf("SetUnknownModelMaxTokens: %v", err)
	}
	if got := plan(custom, "custom-model").MaxAllowed; got != 20000 {
		t.Errorf("unknown model with fallback MaxAllowed = %d, want 20000", got)
	}
	// The fallback never overrides a known limit.
	if got := plan(knownProvider, "gpt-6.2-sol").MaxAllowed; got != 128000 {
		t.Errorf("known model with fallback configured MaxAllowed = %d, want 128000", got)
	}
}

// TestResponsesToAnthropicFillsRequiredMaxTokensForUnknownModel pins the
// fill/cap split on the conversion path. An OpenAI Responses client that omits
// max_output_tokens still needs a valid Anthropic max_tokens (the field is
// required); when the target model is unknown, MaxAllowed is 0, so the fill
// must come from DefaultMaxTokens. Feeding MaxAllowed into the conversion would
// send max_tokens: 0 and the upstream would reject the request (#2842).
func TestResponsesToAnthropicFillsRequiredMaxTokensForUnknownModel(t *testing.T) {
	ph, _ := newMaxTokensPlanHandler(t, 4096)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/", nil)

	// A custom Anthropic-compatible provider: the model is unknown, so the
	// plan carries no hard output limit.
	provider := &typ.Provider{Name: "custom-anthropic", APIStyle: protocol.APIStyleAnthropic, APIBase: "https://llm.internal.example"}
	plan, err := ph.planAttempt(c, &typ.Rule{}, provider, "custom-model", protocol.TypeOpenAIResponses, typ.ScenarioOpenAI, nil)
	if err != nil {
		t.Fatalf("planAttempt: %v", err)
	}
	if plan.MaxAllowed != 0 {
		t.Fatalf("unknown model MaxAllowed = %d, want 0", plan.MaxAllowed)
	}

	// The client sends no max_output_tokens.
	req := &protocol.ResponseCreateRequest{ResponseNewParams: &responses.ResponseNewParams{Model: "custom-model"}}
	ctx, err := ph.TransformOpenAIResponses(c, req, plan, false, typ.ScenarioOpenAI)
	if err != nil {
		t.Fatalf("TransformOpenAIResponses: %v", err)
	}
	beta, err := openAIBetaRequest(ctx)
	if err != nil {
		t.Fatalf("openAIBetaRequest: %v", err)
	}
	if beta.MaxTokens != 4096 {
		t.Errorf("converted Anthropic max_tokens = %d, want the fill default 4096 (0 is invalid)", beta.MaxTokens)
	}
}

// TestAnthropicOmittedMaxTokensForUnknownModelIsFilledNotZero is the native
// Anthropic-client counterpart: MaxAllowed = 0 must remain an internal "no
// cap" sentinel. When the client omits max_tokens (a required Anthropic
// field), MaxTokensDefaultTransform fills DefaultMaxTokens; no step writes the
// sentinel 0 onto the wire.
func TestAnthropicOmittedMaxTokensForUnknownModelIsFilledNotZero(t *testing.T) {
	ph, _ := newMaxTokensPlanHandler(t, 4096)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/", nil)

	provider := &typ.Provider{Name: "custom-anthropic", APIStyle: protocol.APIStyleAnthropic, APIBase: "https://llm.internal.example"}
	plan, err := ph.planAttempt(c, &typ.Rule{}, provider, "custom-model", protocol.TypeAnthropicV1, typ.ScenarioAnthropic, nil)
	if err != nil {
		t.Fatalf("planAttempt: %v", err)
	}
	if plan.MaxAllowed != 0 {
		t.Fatalf("unknown model MaxAllowed = %d, want 0", plan.MaxAllowed)
	}

	req := &protocol.AnthropicMessagesRequest{MessageNewParams: &anthropic.MessageNewParams{Model: "custom-model", MaxTokens: 0}}
	ctx, err := ph.TransformAnthropicV1(c, req, plan, false, typ.ScenarioAnthropic)
	if err != nil {
		t.Fatalf("TransformAnthropicV1: %v", err)
	}
	msg, ok := ctx.Request.(*anthropic.MessageNewParams)
	if !ok {
		t.Fatalf("transformed request = %T, want *anthropic.MessageNewParams", ctx.Request)
	}
	if msg.MaxTokens != 4096 {
		t.Errorf("upstream-bound max_tokens = %d, want the fill default 4096 (never the unknown sentinel 0)", msg.MaxTokens)
	}
}

// TestResponsesToAnthropicFillKeepsKnownModelLimit: when the catalog does know
// the model, the conversion fill must remain its MaxOutput (pre-change
// behavior), not the configured default, which would silently truncate a
// known model's output to 8192.
func TestResponsesToAnthropicFillKeepsKnownModelLimit(t *testing.T) {
	ph, _ := newMaxTokensPlanHandler(t, 4096)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/", nil)

	plan := &attemptPlan{
		Source:           protocol.TypeOpenAIResponses,
		Target:           protocol.TypeAnthropicBeta,
		Provider:         &typ.Provider{Name: "custom-anthropic", APIStyle: protocol.APIStyleAnthropic, APIBase: "https://llm.internal.example"},
		MaxAllowed:       128000,
		DefaultMaxTokens: 4096,
	}
	req := &protocol.ResponseCreateRequest{ResponseNewParams: &responses.ResponseNewParams{Model: "known-model"}}
	ctx, err := ph.TransformOpenAIResponses(c, req, plan, false, typ.ScenarioOpenAI)
	if err != nil {
		t.Fatalf("TransformOpenAIResponses: %v", err)
	}
	beta, err := openAIBetaRequest(ctx)
	if err != nil {
		t.Fatalf("openAIBetaRequest: %v", err)
	}
	if beta.MaxTokens != 128000 {
		t.Errorf("converted Anthropic max_tokens = %d, want the known model limit 128000", beta.MaxTokens)
	}
}

// TestPlanAttemptNormalizesZeroFillDefault: a plain 0 fill default must still
// become the built-in default, because it is written into Anthropic's required
// max_tokens when the client omitted it. 0 must never reach the wire.
func TestPlanAttemptNormalizesZeroFillDefault(t *testing.T) {
	ph, _ := newMaxTokensPlanHandler(t, 0)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/", nil)

	provider := &typ.Provider{Name: "custom-anthropic", APIStyle: protocol.APIStyleAnthropic, APIBase: "https://llm.internal.example"}
	plan, err := ph.planAttempt(c, &typ.Rule{}, provider, "custom-model", protocol.TypeAnthropicV1, typ.ScenarioAnthropic, nil)
	if err != nil {
		t.Fatalf("planAttempt: %v", err)
	}
	if plan.DefaultMaxTokens != constant.DefaultMaxTokens {
		t.Errorf("DefaultMaxTokens = %d, want the built-in default %d", plan.DefaultMaxTokens, constant.DefaultMaxTokens)
	}
}

// newMaxTokensPlanHandler builds a handler whose catalog is the embedded one
// and whose fill default is defaultMaxTokens.
func newMaxTokensPlanHandler(t *testing.T, defaultMaxTokens int) (*ProtocolHandler, *config.Config) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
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
