package protocol

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/gin-gonic/gin"
	"github.com/openai/openai-go/v4"
	"github.com/openai/openai-go/v4/packages/param"
	"github.com/openai/openai-go/v4/responses"
	"github.com/openai/openai-go/v4/shared"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/genai"
)

func int64Ptr(v int64) *int64 { return &v }

func TestOutputBudgetOfRequest(t *testing.T) {
	thinking := anthropic.ThinkingConfigParamUnion{
		OfEnabled: &anthropic.ThinkingConfigEnabledParam{BudgetTokens: 10240},
	}
	betaThinking := anthropic.BetaThinkingConfigParamUnion{
		OfEnabled: &anthropic.BetaThinkingConfigEnabledParam{BudgetTokens: 10240},
	}
	tests := []struct {
		name string
		req  any
		want *int64
	}{
		{"anthropic v1 max_tokens", &anthropic.MessageNewParams{MaxTokens: 5000, Thinking: thinking}, int64Ptr(5000)},
		{"anthropic v1 value", anthropic.MessageNewParams{MaxTokens: 2048}, int64Ptr(2048)},
		{"anthropic v1 omitted", &anthropic.MessageNewParams{}, nil},
		{"anthropic beta max_tokens", &anthropic.BetaMessageNewParams{MaxTokens: 8192, Thinking: betaThinking}, int64Ptr(8192)},
		{"anthropic beta omitted", &anthropic.BetaMessageNewParams{}, nil},
		{"chat max_tokens", &openai.ChatCompletionNewParams{MaxTokens: param.NewOpt[int64](1500)}, int64Ptr(1500)},
		{"chat max_completion_tokens wins", &openai.ChatCompletionNewParams{
			MaxTokens:           param.NewOpt[int64](1500),
			MaxCompletionTokens: param.NewOpt[int64](3000),
		}, int64Ptr(3000)},
		{"chat omitted", &openai.ChatCompletionNewParams{}, nil},
		{"responses max_output_tokens", &responses.ResponseNewParams{MaxOutputTokens: param.NewOpt[int64](4096)}, int64Ptr(4096)},
		{"responses omitted", &responses.ResponseNewParams{}, nil},
		{"google max_output_tokens", &GoogleRequest{Config: &genai.GenerateContentConfig{MaxOutputTokens: 2048}}, int64Ptr(2048)},
		{"google no config", &GoogleRequest{}, nil},
		{"unknown request", "not a request", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := OutputBudgetOfRequest(tt.req)
			if tt.want == nil {
				assert.Nil(t, got)
				return
			}
			require.NotNil(t, got)
			assert.Equal(t, *tt.want, *got)
		})
	}
}

func TestReasoningEffortOfRequest(t *testing.T) {
	chat := openai.ChatCompletionNewParams{ReasoningEffort: shared.ReasoningEffort("high")}
	chatResp := responses.ResponseNewParams{Reasoning: shared.ReasoningParam{Effort: shared.ReasoningEffort("medium")}}
	googleBudget := int32(10240)
	googleLevel := genai.ThinkingLevel("high")

	tests := []struct {
		name string
		req  any
		want string
	}{
		{"anthropic v1 thinking budget tier", &anthropic.MessageNewParams{
			Thinking: anthropic.ThinkingConfigParamUnion{OfEnabled: &anthropic.ThinkingConfigEnabledParam{BudgetTokens: 10240}},
		}, "medium"},
		{"anthropic v1 output_config effort wins", &anthropic.MessageNewParams{
			Thinking:     anthropic.ThinkingConfigParamUnion{OfEnabled: &anthropic.ThinkingConfigEnabledParam{BudgetTokens: 1024}},
			OutputConfig: anthropic.OutputConfigParam{Effort: anthropic.OutputConfigEffort("high")},
		}, "high"},
		{"anthropic v1 disabled", &anthropic.MessageNewParams{
			Thinking: anthropic.ThinkingConfigParamUnion{OfDisabled: &anthropic.ThinkingConfigDisabledParam{}},
		}, "disabled"},
		{"anthropic beta adaptive", &anthropic.BetaMessageNewParams{
			Thinking: anthropic.BetaThinkingConfigParamUnion{OfAdaptive: &anthropic.BetaThinkingConfigAdaptiveParam{}},
		}, "adaptive"},
		{"anthropic omitted", &anthropic.MessageNewParams{}, ""},
		{"chat reasoning_effort", &chat, "high"},
		{"responses reasoning effort", &chatResp, "medium"},
		{"google thinking level", &GoogleRequest{Config: &genai.GenerateContentConfig{
			ThinkingConfig: &genai.ThinkingConfig{ThinkingLevel: googleLevel},
		}}, "high"},
		{"google thinking budget", &GoogleRequest{Config: &genai.GenerateContentConfig{
			ThinkingConfig: &genai.ThinkingConfig{ThinkingBudget: &googleBudget},
		}}, "medium"},
		{"google omitted", &GoogleRequest{Config: &genai.GenerateContentConfig{}}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, ReasoningEffortOfRequest(tt.req))
		})
	}
}

func TestIsTokenLimitTerminationReason(t *testing.T) {
	for _, reason := range []string{"max_tokens", "length", "max_output_tokens", "MAX_TOKENS", " Max_Tokens "} {
		assert.True(t, IsTokenLimitTerminationReason(reason), "reason %q", reason)
	}
	for _, reason := range []string{"", "end_turn", "stop", "tool_calls", "complete", "content_filter", "failed"} {
		assert.False(t, IsTokenLimitTerminationReason(reason), "reason %q", reason)
	}
}

func TestOutputTokenDiagnosticDiagnosis(t *testing.T) {
	tests := []struct {
		name          string
		snapshot      OutputTokenDiagnosticSnapshot
		usageReported bool
		outputTokens  int
		want          string
	}{
		{
			name:          "actual exhaustion at the client budget",
			snapshot:      OutputTokenDiagnosticSnapshot{ClientBudget: int64Ptr(4096), GatewayCap: 8192, UpstreamBudget: int64Ptr(4096)},
			usageReported: true, outputTokens: 4096, want: DiagnosisActualExhaustion,
		},
		{
			name:          "gateway clamped below the client budget",
			snapshot:      OutputTokenDiagnosticSnapshot{ClientBudget: int64Ptr(8192), GatewayCap: 4096, UpstreamBudget: int64Ptr(4096)},
			usageReported: true, outputTokens: 4096, want: DiagnosisGatewayClamped,
		},
		{
			name:          "rule override above the client budget",
			snapshot:      OutputTokenDiagnosticSnapshot{ClientBudget: int64Ptr(2048), GatewayCap: 8192, UpstreamBudget: int64Ptr(8192)},
			usageReported: true, outputTokens: 8192, want: DiagnosisGatewayOverride,
		},
		{
			name:          "gateway filled an omitted client budget",
			snapshot:      OutputTokenDiagnosticSnapshot{ClientBudget: nil, GatewayCap: 4096, UpstreamBudget: int64Ptr(4096)},
			usageReported: true, outputTokens: 4096, want: DiagnosisGatewayBudgetFill,
		},
		{
			name:          "client budget dropped before upstream",
			snapshot:      OutputTokenDiagnosticSnapshot{ClientBudget: int64Ptr(4096), GatewayCap: 0, UpstreamBudget: nil},
			usageReported: true, outputTokens: 100, want: DiagnosisUnsupportedParameter,
		},
		{
			name:          "no budget anywhere",
			snapshot:      OutputTokenDiagnosticSnapshot{ClientBudget: nil, GatewayCap: 0, UpstreamBudget: nil},
			usageReported: true, outputTokens: 100, want: DiagnosisBudgetOmitted,
		},
		{
			name:          "zero output tokens is a misleading upstream termination",
			snapshot:      OutputTokenDiagnosticSnapshot{ClientBudget: int64Ptr(4096), GatewayCap: 4096, UpstreamBudget: int64Ptr(4096)},
			usageReported: true, outputTokens: 0, want: DiagnosisUpstreamMisleading,
		},
		{
			name:          "unreported usage does not imply misleading termination",
			snapshot:      OutputTokenDiagnosticSnapshot{ClientBudget: int64Ptr(4096), GatewayCap: 0, UpstreamBudget: int64Ptr(4096)},
			usageReported: false, outputTokens: 0, want: DiagnosisActualExhaustion,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, tt.snapshot.Diagnosis(tt.usageReported, tt.outputTokens))
		})
	}
}

func TestOutputTokenDiagnosticsRecordingAndClaim(t *testing.T) {
	d := NewOutputTokenDiagnostics("req-1")
	d.SetTarget("provider-a", "model-a")
	d.SetRequest(int64Ptr(5000), 3000)
	d.SetUpstreamRequest(int64Ptr(3000), "medium")
	d.SetUpstreamTerminationReason("max_tokens")
	d.SetTranslatedStopReason("max_tokens")

	snapshot := d.Snapshot()
	assert.Equal(t, "req-1", snapshot.RequestID)
	assert.Equal(t, "provider-a", snapshot.Provider)
	assert.Equal(t, "model-a", snapshot.Model)
	assert.Equal(t, int64(5000), *snapshot.ClientBudget)
	assert.Equal(t, int64(3000), *snapshot.UpstreamBudget)
	assert.Equal(t, 3000, snapshot.GatewayCap)
	assert.Equal(t, "medium", snapshot.ReasoningEffort)
	assert.True(t, snapshot.TokenLimitTermination())

	// The first token-limit snapshot claims the single log entry.
	claimed, ok := d.TokenLimitSnapshot()
	require.True(t, ok)
	assert.Equal(t, "max_tokens", claimed.TranslatedStopReason)
	_, ok = d.TokenLimitSnapshot()
	assert.False(t, ok, "a request must only be logged once")
}

func TestOutputTokenDiagnosticsNonTokenLimitIsNotClaimed(t *testing.T) {
	d := NewOutputTokenDiagnostics("req-2")
	d.SetRequest(int64Ptr(4096), 4096)
	d.SetUpstreamRequest(int64Ptr(4096), "")
	d.SetUpstreamTerminationReason("end_turn")
	d.SetTranslatedStopReason("end_turn")

	_, ok := d.TokenLimitSnapshot()
	assert.False(t, ok)
	assert.False(t, d.Snapshot().TokenLimitTermination())
}

func TestOutputTokenDiagnosticsContextAndGinRoundTrip(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/", nil)

	d := NewOutputTokenDiagnostics("req-gin")
	SetOutputTokenDiagnostics(c, d)
	require.Same(t, d, OutputTokenDiagnosticsFromGin(c))
	require.Same(t, d, OutputTokenDiagnosticsFromContext(c.Request.Context()))

	RecordUpstreamTerminationFromGin(c, "length")
	RecordTranslatedStopReason(c, "max_tokens")
	RecordUpstreamTermination(context.Background(), "ignored")

	snapshot := d.Snapshot()
	assert.Equal(t, "length", snapshot.UpstreamTerminationReason)
	assert.Equal(t, "max_tokens", snapshot.TranslatedStopReason)
}

func TestOutputTokenDiagnosticsNilReceiverAndContextSafety(t *testing.T) {
	var d *OutputTokenDiagnostics
	d.SetTarget("p", "m")
	d.SetRequest(int64Ptr(1), 1)
	d.SetUpstreamRequest(int64Ptr(1), "low")
	d.SetUpstreamTerminationReason("length")
	d.SetTranslatedStopReason("max_tokens")
	assert.Equal(t, OutputTokenDiagnosticSnapshot{}, d.Snapshot())
	_, ok := d.TokenLimitSnapshot()
	assert.False(t, ok)

	assert.Nil(t, OutputTokenDiagnosticsFromGin(nil))
	assert.Nil(t, OutputTokenDiagnosticsFromContext(context.Background()))
	RecordUpstreamTermination(nil, "length")
	RecordUpstreamTerminationFromGin(nil, "length")
	RecordTranslatedStopReason(nil, "length")
	SetOutputTokenDiagnostics(nil, NewOutputTokenDiagnostics("x"))
}

func TestResponsesTerminationReason(t *testing.T) {
	assert.Equal(t, "max_output_tokens", ResponsesTerminationReason("max_output_tokens", "incomplete"))
	assert.Equal(t, "content_filter", ResponsesTerminationReason("content_filter", "incomplete"))
	assert.Equal(t, "completed", ResponsesTerminationReason("", "completed"))
	assert.Equal(t, "failed", ResponsesTerminationReason("", "failed"))
}
