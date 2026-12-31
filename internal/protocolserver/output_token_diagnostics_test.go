package protocolserver

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/protocol/stage"
	"github.com/tingly-dev/tingly-box/internal/protocol/transform"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

const outputTokenLimitLogMessage = "output token limit termination"

func entriesWithMessage(entries []*logrus.Entry, message string) []*logrus.Entry {
	var out []*logrus.Entry
	for _, entry := range entries {
		if entry.Message == message {
			out = append(out, entry)
		}
	}
	return out
}

// TestOutputTokenLimitDiagnosticsLogsStructuredFields drives a real Anthropic
// attempt through the transform chain (client 5000 → rule cap 3000), records a
// token-limit termination and checks the structured log entry carries the
// issue's field list (#2915) and nothing derived from request/response content.
func TestOutputTokenLimitDiagnosticsLogsStructuredFields(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ph, _ := newRuleMaxTokensHandler(t, 4096)

	hook := &logCapture{}
	logrus.AddHook(hook)
	defer logrus.StandardLogger().ReplaceHooks(logrus.LevelHooks{})

	provider := &typ.Provider{
		UUID:     "prov-1",
		Name:     "anthropic-upstream",
		APIStyle: protocol.APIStyleAnthropic,
		APIBase:  "https://llm.internal.example",
	}
	rule := &typ.Rule{UUID: "rule-1", Flags: typ.RuleFlags{MaxOutputTokens: 3000}}

	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/messages", nil)
	c.Set(constant.CtxKeyRequestID, "req-2915")

	plan := planFor(t, ph, rule, provider, "claude-custom", protocol.TypeAnthropicV1, typ.ScenarioAnthropic)
	require.Equal(t, 3000, plan.MaxAllowed)

	req := &protocol.AnthropicMessagesRequest{MessageNewParams: &anthropic.MessageNewParams{
		Model:     "claude-custom",
		MaxTokens: 5000,
		Thinking: anthropic.ThinkingConfigParamUnion{
			OfEnabled: &anthropic.ThinkingConfigEnabledParam{BudgetTokens: 10240},
		},
		Messages: []anthropic.MessageParam{
			anthropic.NewUserMessage(anthropic.NewTextBlock("PROMPT_SECRET_SENTINEL")),
		},
	}}
	reqCtx, err := ph.TransformAnthropicV1(c, req, plan, false, typ.ScenarioAnthropic)
	require.NoError(t, err)
	final := reqCtx.Request.(*anthropic.MessageNewParams)
	require.Equal(t, int64(3000), final.MaxTokens, "gateway cap must bound the upstream budget")

	// A response stage records the termination; the upstream also produced
	// response content that must never reach the log.
	protocol.RecordUpstreamTerminationFromGin(c, "max_tokens")
	protocol.RecordTranslatedStopReason(c, "max_tokens")
	c.Set("response_content", "RESPONSE_SECRET_SENTINEL")

	SetTrackingContext(c, rule, provider, "claude-custom", "claude-custom", false)
	ph.trackUsageWithTokenUsage(c, protocol.NewTokenUsage(120, 3000), nil)

	entries := entriesWithMessage(hook.entries, outputTokenLimitLogMessage)
	require.Len(t, entries, 1, "exactly one diagnostic entry for the request")
	fields := entries[0].Data

	assert.Equal(t, "req-2915", fields["request_id"])
	assert.Equal(t, "anthropic-upstream", fields["provider"])
	assert.Equal(t, "claude-custom", fields["model"])
	assert.Equal(t, int64(5000), fields["client_budget"])
	assert.Equal(t, 3000, fields["gateway_cap"])
	assert.Equal(t, int64(3000), fields["upstream_budget"])
	assert.Equal(t, protocol.ReasoningEffortOfRequest(final), fields["reasoning_effort"])
	assert.NotEmpty(t, fields["reasoning_effort"])
	assert.Equal(t, 120, fields["input_tokens"])
	assert.Equal(t, 3000, fields["output_tokens"])
	assert.Equal(t, "max_tokens", fields["upstream_termination_reason"])
	assert.Equal(t, "max_tokens", fields["translated_stop_reason"])
	assert.Equal(t, protocol.DiagnosisGatewayClamped, fields["diagnosis"])

	// Only the structured diagnostic fields are emitted: no prompt/response
	// content or other sensitive payload fields may appear.
	assert.Equal(t, []string{
		"cache_read_tokens", "cache_write_tokens", "client_budget", "diagnosis",
		"gateway_cap", "input_tokens", "model", "output_tokens", "provider",
		"reasoning_effort", "reasoning_tokens", "request_id",
		"translated_stop_reason", "upstream_budget", "upstream_termination_reason",
	}, sortedFieldKeys(fields))
	encoded, err := json.Marshal(fields)
	require.NoError(t, err)
	assert.NotContains(t, string(encoded), "PROMPT_SECRET_SENTINEL")
	assert.NotContains(t, string(encoded), "RESPONSE_SECRET_SENTINEL")

	// Tracking the same request again must not duplicate the diagnostic.
	ph.trackUsageWithTokenUsage(c, protocol.NewTokenUsage(120, 3000), nil)
	assert.Len(t, entriesWithMessage(hook.entries, outputTokenLimitLogMessage), 1)
}

func sortedFieldKeys(fields logrus.Fields) []string {
	keys := make([]string, 0, len(fields))
	for key := range fields {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

func TestOutputTokenLimitDiagnosticsSkipsNonTokenLimitTermination(t *testing.T) {
	gin.SetMode(gin.TestMode)
	hook := &logCapture{}
	logrus.AddHook(hook)
	defer logrus.StandardLogger().ReplaceHooks(logrus.LevelHooks{})

	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/", nil)
	diag := protocol.NewOutputTokenDiagnostics("req-stop")
	diag.SetTarget("provider", "model")
	diag.SetRequest(nil, 0)
	diag.SetUpstreamTerminationReason("end_turn")
	diag.SetTranslatedStopReason("end_turn")
	protocol.SetOutputTokenDiagnostics(c, diag)

	logOutputTokenLimitDiagnostics(c, outputTokenUsage{inputTokens: 10, outputTokens: 20, reported: true})
	assert.Empty(t, entriesWithMessage(hook.entries, outputTokenLimitLogMessage))
}

func TestOutputTokenLimitDiagnosticsReportsOmittedUpstreamBudget(t *testing.T) {
	gin.SetMode(gin.TestMode)
	hook := &logCapture{}
	logrus.AddHook(hook)
	defer logrus.StandardLogger().ReplaceHooks(logrus.LevelHooks{})

	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/", nil)
	c.Set(constant.CtxKeyRequestID, "req-omitted")
	diag := protocol.NewOutputTokenDiagnostics("req-omitted")
	diag.SetTarget("provider", "model")
	diag.SetRequest(int64Ptr(4096), 0)
	diag.SetUpstreamRequest(nil, "")
	diag.SetUpstreamTerminationReason("max_output_tokens")
	diag.SetTranslatedStopReason("max_tokens")
	protocol.SetOutputTokenDiagnostics(c, diag)

	logOutputTokenLimitDiagnostics(c, outputTokenUsage{inputTokens: 10, outputTokens: 50, reported: true})
	entries := entriesWithMessage(hook.entries, outputTokenLimitLogMessage)
	require.Len(t, entries, 1)
	fields := entries[0].Data
	assert.Nil(t, fields["upstream_budget"], "an omitted upstream budget is logged as null")
	assert.Equal(t, int64(4096), fields["client_budget"])
	assert.Nil(t, fields["gateway_cap"], "an uncapped gateway is logged as null")
	assert.Equal(t, protocol.DiagnosisUnsupportedParameter, fields["diagnosis"])
}

func int64Ptr(v int64) *int64 { return &v }

// TestTargetTransformStageCapturesFinalUpstreamBudget pins the Stage-pipeline
// half of the capture: the diagnostics must see the provider-bound request
// after the target transforms (here the output cap) ran, not the client's
// original value (#2915).
func TestTargetTransformStageCapturesFinalUpstreamBudget(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ph, _ := newRuleMaxTokensHandler(t, 4096)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/", nil)

	diag := protocol.NewOutputTokenDiagnostics("req-stage")
	diag.SetTarget("provider", "model")
	diag.SetRequest(int64Ptr(5000), 3000)
	protocol.SetOutputTokenDiagnostics(c, diag)

	plan := &attemptPlan{
		Source:     protocol.TypeAnthropicV1,
		Target:     protocol.TypeAnthropicBeta,
		MaxAllowed: 3000,
	}
	source := &transform.TransformContext{SourceAPI: protocol.TypeAnthropicV1}
	endpoint := newTargetTransformStage(protocol.TypeAnthropicBeta, source, ph.targetTransforms(c, plan))

	ctx := protocol.WithOutputTokenDiagnostics(context.Background(), diag)
	request := &anthropic.BetaMessageNewParams{
		Model:     "claude-custom",
		MaxTokens: 5000,
		Thinking: anthropic.BetaThinkingConfigParamUnion{
			OfEnabled: &anthropic.BetaThinkingConfigEnabledParam{BudgetTokens: 10240},
		},
	}
	call := stage.Call{Request: request}
	prepared, err := endpoint.Wrap(nil).(*targetTransformEndpoint).prepare(ctx, call)
	require.NoError(t, err)
	final := prepared.Request.(*anthropic.BetaMessageNewParams)
	require.Equal(t, int64(3000), final.MaxTokens)

	snapshot := diag.Snapshot()
	require.NotNil(t, snapshot.UpstreamBudget)
	assert.Equal(t, int64(3000), *snapshot.UpstreamBudget)
	assert.Equal(t, protocol.ReasoningEffortOfRequest(final), snapshot.ReasoningEffort)
}
