package protocolserver

import (
	"context"
	"iter"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/gin-gonic/gin"
	"github.com/openai/openai-go/v4"
	"github.com/sirupsen/logrus"
	"google.golang.org/genai"

	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/obs"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/protocol/nonstream"
)

// beginOutputTokenDiagnostics creates the attempt's output-token diagnostics
// collector from what the attempt plan and the inbound request already know:
// the client's requested budget and the gateway's effective cap (#2915). The
// collector is attached to the gin context and the request context so the
// response stages can add the final upstream budget, reasoning effort and
// termination reasons.
func beginOutputTokenDiagnostics(c *gin.Context, plan *attemptPlan, req any) *protocol.OutputTokenDiagnostics {
	if c == nil || plan == nil {
		return nil
	}
	requestID := c.GetString(constant.CtxKeyRequestID)
	if requestID == "" && c.Request != nil {
		requestID = obs.RequestIDFromContext(c.Request.Context())
	}
	diag := protocol.NewOutputTokenDiagnostics(requestID)
	providerName := ""
	if plan.Provider != nil {
		providerName = plan.Provider.Name
	}
	diag.SetTarget(providerName, plan.Model)
	diag.SetRequest(protocol.OutputBudgetOfRequest(req), plan.MaxAllowed)
	protocol.SetOutputTokenDiagnostics(c, diag)
	return diag
}

// outputTokenUsage carries the token counts logged with a termination.
type outputTokenUsage struct {
	inputTokens      int
	outputTokens     int
	cacheReadTokens  int
	cacheWriteTokens int
	reasoningTokens  int
	reported         bool
}

func outputTokenUsageFrom(usage *protocol.TokenUsage) outputTokenUsage {
	if usage == nil {
		return outputTokenUsage{}
	}
	return outputTokenUsage{
		inputTokens:      usage.InputTokens,
		outputTokens:     usage.OutputTokens,
		cacheReadTokens:  usage.CacheReadTokens,
		cacheWriteTokens: usage.CacheWriteTokens,
		reasoningTokens:  usage.ReasoningTokens,
		reported:         usage.HasUsage(),
	}
}

// logOutputTokenLimitDiagnostics emits the single structured diagnostic entry
// for a token-limit termination of the current request. It logs only
// identifiers, budgets, enums and token counts — never request or response
// content. Non-token-limit terminations and requests without a collector
// produce nothing.
func logOutputTokenLimitDiagnostics(c *gin.Context, usage outputTokenUsage) {
	diag := protocol.OutputTokenDiagnosticsFromGin(c)
	if diag == nil {
		return
	}
	snapshot, ok := diag.TokenLimitSnapshot()
	if !ok {
		return
	}
	ctx := context.Background()
	if c.Request != nil {
		ctx = c.Request.Context()
	}
	fields := logrus.Fields{
		"request_id":                  snapshot.RequestID,
		"provider":                    snapshot.Provider,
		"model":                       snapshot.Model,
		"client_budget":               budgetField(snapshot.ClientBudget),
		"gateway_cap":                 gatewayCapField(snapshot.GatewayCap),
		"upstream_budget":             budgetField(snapshot.UpstreamBudget),
		"reasoning_effort":            snapshot.ReasoningEffort,
		"input_tokens":                usage.inputTokens,
		"output_tokens":               usage.outputTokens,
		"cache_read_tokens":           usage.cacheReadTokens,
		"cache_write_tokens":          usage.cacheWriteTokens,
		"reasoning_tokens":            usage.reasoningTokens,
		"upstream_termination_reason": snapshot.UpstreamTerminationReason,
		"translated_stop_reason":      snapshot.TranslatedStopReason,
		"diagnosis":                   snapshot.Diagnosis(usage.reported, usage.outputTokens),
	}
	logrus.WithContext(ctx).WithFields(fields).Info("output token limit termination")
}

// budgetField renders an absent budget (nil) as nil, i.e. "omitted", so the
// JSON form is null rather than a misleading 0.
func budgetField(budget *int64) any {
	if budget == nil {
		return nil
	}
	return *budget
}

// gatewayCapField renders an absent gateway cap (0 = uncapped/unknown) as nil.
func gatewayCapField(limit int) any {
	if limit <= 0 {
		return nil
	}
	return limit
}

// recordChatCompletionTermination records a Chat Completions response whose
// upstream and client protocols are both OpenAI Chat.
func recordChatCompletionTermination(c *gin.Context, resp *openai.ChatCompletion) {
	if c == nil || resp == nil || len(resp.Choices) == 0 {
		return
	}
	reason := string(resp.Choices[0].FinishReason)
	protocol.RecordUpstreamTerminationFromGin(c, reason)
	protocol.RecordTranslatedStopReason(c, reason)
}

// googleUpstreamTermination returns the Google finishReasons of a response's
// candidates, comma-joined when multiple candidates report one.
func googleUpstreamTermination(resp *genai.GenerateContentResponse) string {
	if resp == nil {
		return ""
	}
	var reasons []string
	for _, candidate := range resp.Candidates {
		if candidate == nil || candidate.FinishReason == "" {
			continue
		}
		reasons = append(reasons, string(candidate.FinishReason))
	}
	return strings.Join(reasons, ",")
}

// recordGoogleUpstreamTermination records the Google provider's finishReason.
func recordGoogleUpstreamTermination(ctx context.Context, resp *genai.GenerateContentResponse) {
	if reason := googleUpstreamTermination(resp); reason != "" {
		protocol.RecordUpstreamTermination(ctx, reason)
	}
}

// observeGoogleStream wraps a Google upstream stream so the raw finishReason
// is recorded before the client-specific handler translates it.
func observeGoogleStream(ctx context.Context, upstream iter.Seq2[*genai.GenerateContentResponse, error]) iter.Seq2[*genai.GenerateContentResponse, error] {
	return func(yield func(*genai.GenerateContentResponse, error) bool) {
		upstream(func(resp *genai.GenerateContentResponse, err error) bool {
			if err == nil {
				recordGoogleUpstreamTermination(ctx, resp)
			}
			return yield(resp, err)
		})
	}
}

// googleTranslatedStopReason maps a Google finishReason into the client
// protocol's vocabulary, mirroring the non-stream converters.
func googleTranslatedStopReason(source protocol.APIType, resp *genai.GenerateContentResponse) string {
	if resp == nil || len(resp.Candidates) == 0 || resp.Candidates[0] == nil {
		return ""
	}
	reason := resp.Candidates[0].FinishReason
	if reason == "" {
		return ""
	}
	switch source {
	case protocol.TypeAnthropicV1:
		return nonstream.MapGoogleFinishReasonToAnthropic(reason)
	case protocol.TypeAnthropicBeta:
		return string(nonstream.MapGoogleFinishReasonToAnthropicBeta(reason))
	case protocol.TypeOpenAIChat:
		return nonstream.MapGoogleFinishReasonToOpenAI(reason)
	case protocol.TypeOpenAIResponses:
		switch nonstream.MapGoogleFinishReasonToResponsesChat(reason) {
		case "length":
			return "max_output_tokens"
		case "content_filter":
			return "content_filter"
		case "":
			return ""
		default:
			return "completed"
		}
	}
	return ""
}

// translatedStopReasonFromAnthropic maps an Anthropic stop_reason into the
// client protocol's vocabulary for the non-streaming Stage adapter (Chat:
// finish_reason, Responses: status/incomplete reason, Anthropic: unchanged).
func translatedStopReasonFromAnthropic(stopReason string, client protocol.APIType) string {
	switch client {
	case protocol.TypeAnthropicV1, protocol.TypeAnthropicBeta:
		return stopReason
	case protocol.TypeOpenAIChat:
		switch stopReason {
		case "max_tokens":
			return "length"
		case "tool_use":
			return "tool_calls"
		default:
			return "stop"
		}
	case protocol.TypeOpenAIResponses:
		if stopReason == "max_tokens" {
			return "max_output_tokens"
		}
		return "completed"
	}
	return ""
}

// anthropicStopReason returns the client-visible stop reason of an Anthropic
// message (Beta or V1).
func anthropicStopReason(message *anthropic.BetaMessage) string {
	if message == nil {
		return ""
	}
	return string(message.StopReason)
}
