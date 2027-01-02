package stream

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	openaistream "github.com/openai/openai-go/v4/packages/ssestream"
	"github.com/openai/openai-go/v4/responses"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/internal/protocol"
)

// TestResponsesToAnthropicStreamIncompleteKeepsUsageAndMaxTokens guards
// against the regression where the migrated responsesToAnthropicConverter
// treated response.incomplete as a protocol error (discarding output + usage)
// instead of a terminal success. It feeds a truncated Responses API stream
// (max_output_tokens) through the real JSON decoder and asserts the converter
// preserves the partial text, emits a clean message_delta/message_stop with
// stop_reason=max_tokens, and reports upstream usage rather than an error.
func TestResponsesToAnthropicStreamIncompleteKeepsUsageAndMaxTokens(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := &closeNotifyRecorder{ResponseRecorder: httptest.NewRecorder()}
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)

	events := eventsToStrings([]map[string]any{
		{"type": "response.created", "response": map[string]any{"id": "resp_incomplete"}},
		{"type": "response.output_text.delta", "item_id": "item_1", "output_index": 0, "delta": "partial"},
		{"type": "response.incomplete", "response": map[string]any{
			"id":                 "resp_incomplete",
			"status":             "incomplete",
			"incomplete_details": map[string]any{"reason": "max_output_tokens"},
			"usage": map[string]any{
				"input_tokens": 100, "output_tokens": 20, "total_tokens": 120,
				"input_tokens_details":  map[string]any{"cached_tokens": 40},
				"output_tokens_details": map[string]any{"reasoning_tokens": 5},
			},
		}},
	})
	stream := openaistream.NewStream[responses.ResponseStreamEventUnion](
		newFakeResponsesDecoder(events), nil,
	)

	usage, err := writeAnthropicSSE(protocol.NewHandleContext(c, "proxy-model"), NewOpenAIResponsesToAnthropicConverter(context.Background(), stream, "proxy-model"))
	require.NoError(t, err, "response.incomplete must be a terminal success, not an error")
	require.NotNil(t, usage)

	// Usage from the incomplete terminal event (input = 100 total - 40 cached).
	assert.Equal(t, 60, usage.InputTokens)
	assert.Equal(t, 40, usage.CacheReadTokens)
	assert.Equal(t, 20, usage.OutputTokens)
	assert.Equal(t, 5, usage.ReasoningTokens)

	body := w.Body.String()
	// Partial assistant text is preserved.
	assert.Contains(t, body, "partial")
	// stop_reason maps to Anthropic max_tokens; the stream ends cleanly.
	events2 := parseSSEEvents(body)
	msgDelta, ok := events2[eventTypeMessageDelta]
	require.True(t, ok, "should emit a message_delta")
	delta := msgDelta["delta"].(map[string]interface{})
	assert.Equal(t, "max_tokens", delta["stop_reason"])
	_, hasStop := events2[eventTypeMessageStop]
	assert.True(t, hasStop, "should emit message_stop")
	// No error event should be surfaced.
	assert.NotContains(t, body, `"type":"error"`)
}

// TestResponsesToAnthropicStreamEmptyIncompleteIsUpstreamError covers the
// ChatGPT Codex backend rejection shape: a response.incomplete terminal with
// max_output_tokens, zero input/output usage, and an empty output array. The
// request was rejected before processing, so it must surface an api_error
// carrying the upstream reason instead of a fabricated max_tokens stop reason.
func TestResponsesToAnthropicStreamEmptyIncompleteIsUpstreamError(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := &closeNotifyRecorder{ResponseRecorder: httptest.NewRecorder()}
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)

	events := eventsToStrings([]map[string]any{
		{"type": "response.created", "response": map[string]any{"id": "resp_rejected"}},
		{"type": "response.incomplete", "response": map[string]any{
			"id":                 "resp_rejected",
			"status":             "incomplete",
			"incomplete_details": map[string]any{"reason": "max_output_tokens"},
			"usage":              map[string]any{"input_tokens": 0, "output_tokens": 0, "total_tokens": 0},
			"output":             []any{},
		}},
	})
	stream := openaistream.NewStream[responses.ResponseStreamEventUnion](
		newFakeResponsesDecoder(events), nil,
	)

	usage, err := writeAnthropicSSE(protocol.NewHandleContext(c, "proxy-model"), NewOpenAIResponsesToAnthropicConverter(context.Background(), stream, "proxy-model"))
	require.NoError(t, err)
	require.NotNil(t, usage)
	assert.False(t, usage.HasUsage())

	body := w.Body.String()
	wireEvents := parseSSEEvents(body)
	require.Contains(t, wireEvents, eventTypeError, "an empty incomplete terminal must emit an error event")
	inner, ok := wireEvents[eventTypeError]["error"].(map[string]interface{})
	require.True(t, ok, "error event must carry an error object: %v", wireEvents[eventTypeError])
	assert.Equal(t, "api_error", inner["type"])
	msg, _ := inner["message"].(string)
	assert.Contains(t, msg, `"max_output_tokens"`, "must preserve the upstream incomplete reason")
	assert.Contains(t, msg, "zero input/output usage")

	assert.NotContains(t, wireEvents, eventTypeMessageDelta, "must not fabricate a stop_reason")
	assert.NotContains(t, wireEvents, eventTypeMessageStop, "must end on the error, not a clean message_stop")
	assert.NotContains(t, body, `"stop_reason":"max_tokens"`)
}

// TestResponsesToAnthropicStreamIncompleteProducedOutputKeepsMaxTokens guards
// the content/usage side of the empty-incomplete check: a terminal that
// streamed output (even if usage is omitted) or reported non-zero usage is
// genuine truncation and keeps the max_tokens stop reason.
func TestResponsesToAnthropicStreamIncompleteProducedOutputKeepsMaxTokens(t *testing.T) {
	cases := map[string]struct {
		events []map[string]any
	}{
		"streamed text with zero usage": {
			events: []map[string]any{
				{"type": "response.created", "response": map[string]any{"id": "resp_text"}},
				{"type": "response.output_text.delta", "item_id": "item_1", "output_index": 0, "delta": "partial"},
				{"type": "response.incomplete", "response": map[string]any{
					"id":                 "resp_text",
					"status":             "incomplete",
					"incomplete_details": map[string]any{"reason": "max_output_tokens"},
					"usage":              map[string]any{"input_tokens": 0, "output_tokens": 0, "total_tokens": 0},
					"output":             []any{},
				}},
			},
		},
		"reported output usage with no streamed content": {
			events: []map[string]any{
				{"type": "response.created", "response": map[string]any{"id": "resp_usage"}},
				{"type": "response.incomplete", "response": map[string]any{
					"id":                 "resp_usage",
					"status":             "incomplete",
					"incomplete_details": map[string]any{"reason": "max_output_tokens"},
					"usage":              map[string]any{"input_tokens": 0, "output_tokens": 7, "total_tokens": 7},
					"output":             []any{},
				}},
			},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			w := &closeNotifyRecorder{ResponseRecorder: httptest.NewRecorder()}
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)

			stream := openaistream.NewStream[responses.ResponseStreamEventUnion](
				newFakeResponsesDecoder(eventsToStrings(tc.events)), nil,
			)

			_, err := writeAnthropicSSE(protocol.NewHandleContext(c, "proxy-model"), NewOpenAIResponsesToAnthropicConverter(context.Background(), stream, "proxy-model"))
			require.NoError(t, err)

			body := w.Body.String()
			wireEvents := parseSSEEvents(body)
			assert.NotContains(t, wireEvents, eventTypeError)
			msgDelta, ok := wireEvents[eventTypeMessageDelta]
			require.True(t, ok, "should emit a message_delta")
			delta := msgDelta["delta"].(map[string]interface{})
			assert.Equal(t, "max_tokens", delta["stop_reason"])
			assert.Contains(t, wireEvents, eventTypeMessageStop)
		})
	}
}

func TestResponsesToAnthropicPolicyRefusal(t *testing.T) {
	for code, category := range map[string]any{"cyber_policy": "cyber", "bio_policy": "bio", "misalignment_policy_violation": nil} {
		t.Run(code, func(t *testing.T) {
			w := &closeNotifyRecorder{ResponseRecorder: httptest.NewRecorder()}
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
			events := eventsToStrings([]map[string]any{
				{"type": "response.output_text.delta", "delta": "partial"},
				{"type": "response.failed", "response": gin.H{"error": gin.H{"code": code, "message": "blocked"}}},
			})
			upstream := openaistream.NewStream[responses.ResponseStreamEventUnion](newFakeResponsesDecoder(events), nil)
			_, err := writeAnthropicSSE(protocol.NewHandleContext(c, "proxy-model"), NewOpenAIResponsesToAnthropicConverter(context.Background(), upstream, "proxy-model"))
			require.True(t, protocol.IsCodexPolicyError(err))
			wire := parseSSEEvents(w.Body.String())
			require.Contains(t, wire, eventTypeMessageStop)
			require.NotContains(t, wire, "error")
			delta := wire[eventTypeMessageDelta]["delta"].(map[string]any)
			require.Equal(t, "refusal", delta["stop_reason"])
			require.Equal(t, map[string]any{"type": "refusal", "category": category, "explanation": nil}, delta["stop_details"])
		})
	}
}
