package stream

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	anthropic "github.com/anthropics/anthropic-sdk-go/v2"
	anthropicstream "github.com/anthropics/anthropic-sdk-go/v2/packages/ssestream"
	"github.com/gin-gonic/gin"
	"github.com/openai/openai-go/v4"
	openaistream "github.com/openai/openai-go/v4/packages/ssestream"
	"github.com/openai/openai-go/v4/responses"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"

	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/protocol"
)

// ---------------------------------------------------------------------------
// Anthropic fake decoder
// ---------------------------------------------------------------------------

type fakeAnthropicDecoder struct {
	events  []string
	current int
	next    int
}

func newFakeAnthropicDecoder(events []string) *fakeAnthropicDecoder {
	return &fakeAnthropicDecoder{events: events, current: -1}
}

func (f *fakeAnthropicDecoder) Next() bool {
	if f.next >= len(f.events) {
		return false
	}
	f.current = f.next
	f.next++
	return true
}

func (f *fakeAnthropicDecoder) Event() anthropicstream.Event {
	data := []byte(f.events[f.current])
	// The Anthropic Stream.Next() dispatches on Event().Type (the SSE event name),
	// not on the JSON "type" field. Extract it from the JSON so the stream accepts it.
	eventType := gjson.GetBytes(data, "type").String()
	return anthropicstream.Event{Type: eventType, Data: data}
}

func (f *fakeAnthropicDecoder) Close() error { return nil }
func (f *fakeAnthropicDecoder) Err() error   { return nil }

// ---------------------------------------------------------------------------
// JSON builders
// ---------------------------------------------------------------------------

func buildChatChunkJSON(t *testing.T, promptTokens, completionTokens, cachedTokens, reasoningTokens int64) string {
	t.Helper()
	chunk := map[string]interface{}{
		"id":      "chatcmpl-test",
		"object":  "chat.completion.chunk",
		"created": 1000,
		"model":   "gpt-4o",
		"choices": []interface{}{
			map[string]interface{}{
				"index":         0,
				"delta":         map[string]interface{}{"content": "Hi"},
				"finish_reason": "stop",
			},
		},
		"usage": map[string]interface{}{
			"prompt_tokens":     promptTokens,
			"completion_tokens": completionTokens,
			"total_tokens":      promptTokens + completionTokens,
			"prompt_tokens_details": map[string]interface{}{
				"cached_tokens": cachedTokens,
			},
			"completion_tokens_details": map[string]interface{}{
				"reasoning_tokens": reasoningTokens,
			},
		},
	}
	data, err := json.Marshal(chunk)
	require.NoError(t, err)
	return string(data)
}

func buildAnthropicMessageDeltaJSON(t *testing.T, inputTokens, outputTokens, cacheReadTokens int64) string {
	t.Helper()
	event := map[string]interface{}{
		"type": "message_delta",
		"delta": map[string]interface{}{
			"stop_reason":   "end_turn",
			"stop_sequence": nil,
		},
		"usage": map[string]interface{}{
			"input_tokens":            inputTokens,
			"output_tokens":           outputTokens,
			"cache_read_input_tokens": cacheReadTokens,
		},
	}
	data, err := json.Marshal(event)
	require.NoError(t, err)
	return string(data)
}

// buildAnthropicMessageStartJSON creates a message_start event — the real Anthropic
// streaming format where input_tokens live in message.usage, not in message_delta.
func buildAnthropicMessageStartJSON(t *testing.T, inputTokens, cacheReadTokens int64) string {
	t.Helper()
	event := map[string]interface{}{
		"type": "message_start",
		"message": map[string]interface{}{
			"id":            "msg_test",
			"type":          "message",
			"role":          "assistant",
			"content":       []interface{}{},
			"model":         "claude-3-5-sonnet-20241022",
			"stop_reason":   nil,
			"stop_sequence": nil,
			"usage": map[string]interface{}{
				"input_tokens":            inputTokens,
				"output_tokens":           0,
				"cache_read_input_tokens": cacheReadTokens,
			},
		},
	}
	data, err := json.Marshal(event)
	require.NoError(t, err)
	return string(data)
}

// buildAnthropicOutputOnlyDeltaJSON creates a message_delta with output_tokens only,
// matching the real Anthropic API (input_tokens are absent from message_delta).
func buildAnthropicOutputOnlyDeltaJSON(t *testing.T, outputTokens int64) string {
	t.Helper()
	event := map[string]interface{}{
		"type": "message_delta",
		"delta": map[string]interface{}{
			"stop_reason":   "end_turn",
			"stop_sequence": nil,
		},
		"usage": map[string]interface{}{
			"output_tokens": outputTokens,
		},
	}
	data, err := json.Marshal(event)
	require.NoError(t, err)
	return string(data)
}

// buildAnthropicContentBlockDeltaJSON creates a content_block_delta event carrying
// model text — the first content-bearing event that should trigger a TTFT mark.
func buildAnthropicContentBlockDeltaJSON(t *testing.T, text string) string {
	t.Helper()
	event := map[string]interface{}{
		"type":  "content_block_delta",
		"index": 0,
		"delta": map[string]interface{}{
			"type": "text_delta",
			"text": text,
		},
	}
	data, err := json.Marshal(event)
	require.NoError(t, err)
	return string(data)
}

// buildChatContentChunkJSON builds an OpenAI Chat chunk with non-empty delta
// content — the first content-bearing chunk that should trigger a TTFT mark.
func buildChatContentChunkJSON(t *testing.T, content string) string {
	t.Helper()
	chunk := map[string]interface{}{
		"id":      "chatcmpl-test",
		"object":  "chat.completion.chunk",
		"created": 1000,
		"model":   "gpt-4o",
		"choices": []interface{}{
			map[string]interface{}{
				"index":         0,
				"delta":         map[string]interface{}{"content": content},
				"finish_reason": nil,
			},
		},
	}
	data, err := json.Marshal(chunk)
	require.NoError(t, err)
	return string(data)
}

// buildChatRoleOnlyChunkJSON builds an OpenAI Chat chunk with only the leading
// role delta ({role:"assistant"}) — a structural frame that must NOT mark TTFT.
func buildChatRoleOnlyChunkJSON(t *testing.T) string {
	t.Helper()
	chunk := map[string]interface{}{
		"id":      "chatcmpl-test",
		"object":  "chat.completion.chunk",
		"created": 1000,
		"model":   "gpt-4o",
		"choices": []interface{}{
			map[string]interface{}{
				"index":         0,
				"delta":         map[string]interface{}{"role": "assistant"},
				"finish_reason": nil,
			},
		},
	}
	data, err := json.Marshal(chunk)
	require.NoError(t, err)
	return string(data)
}

func buildChatFinishChunkJSON(t *testing.T) string {
	t.Helper()
	chunk := map[string]interface{}{
		"id":      "chatcmpl-test",
		"object":  "chat.completion.chunk",
		"created": 1000,
		"model":   "gpt-4o",
		"choices": []interface{}{
			map[string]interface{}{
				"index":         0,
				"delta":         map[string]interface{}{},
				"finish_reason": "stop",
			},
		},
	}
	data, err := json.Marshal(chunk)
	require.NoError(t, err)
	return string(data)
}

// newTestHandleContext creates a minimal HandleContext wired to the given gin context.
func newTestHandleContext(c *gin.Context) *protocol.HandleContext {
	return protocol.NewHandleContext(c, "test-model")
}

// ---------------------------------------------------------------------------
// HandleOpenAIChatStream
// ---------------------------------------------------------------------------

func TestHandleOpenAIChatStream_UsageTokens(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := &closeNotifyRecorder{ResponseRecorder: httptest.NewRecorder()}
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	dec := &fakeChatDecoder{events: []string{
		buildChatChunkJSON(t, 40, 20, 8, 10),
	}, current: -1}
	stream := openaistream.NewStream[openai.ChatCompletionChunk](dec, nil)

	hc := newTestHandleContext(c)
	hc.DisableStreamUsage = true

	// Usage isn't populated from raw JSON here, so the estimate fallback runs
	// (hc.EstimatedInputTokens defaults to 0); just verify it returns non-nil.
	usage, err := HandleOpenAIChatStream(hc, stream)
	require.NoError(t, err)
	require.NotNil(t, usage)
}

// TestHandleOpenAIChatStream_ForwardsUsageOnlyChunk: with include_usage,
// OpenAI reports usage in a final chunk with no choices. The handler must
// record it AND forward it, cache reads and writes included: the client is
// often another tb that records what it receives (#3017).
func TestHandleOpenAIChatStream_ForwardsUsageOnlyChunk(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := &closeNotifyRecorder{ResponseRecorder: httptest.NewRecorder()}
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	usageChunk := `{"id":"chatcmpl-test","object":"chat.completion.chunk","created":1000,"model":"gpt-4o","choices":[],` +
		`"usage":{"prompt_tokens":2488,"completion_tokens":64,"total_tokens":2552,` +
		`"prompt_tokens_details":{"cached_tokens":2048,"cache_write_tokens":320}}}`
	dec := &fakeChatDecoder{events: []string{
		buildChatContentChunkJSON(t, "Hi"),
		buildChatFinishChunkJSON(t),
		usageChunk,
	}, current: -1}
	stream := openaistream.NewStream[openai.ChatCompletionChunk](dec, nil)

	usage, err := HandleOpenAIChatStream(newTestHandleContext(c), stream)
	require.NoError(t, err)
	assert.Equal(t, 440, usage.InputTokens)
	assert.Equal(t, 2048, usage.CacheReadTokens)
	assert.Equal(t, 320, usage.CacheWriteTokens)
	assert.Equal(t, 64, usage.OutputTokens)

	var forwarded []gjson.Result
	for _, line := range strings.Split(w.Body.String(), "\n") {
		data, ok := strings.CutPrefix(line, "data:")
		if !ok || strings.TrimSpace(data) == "[DONE]" {
			continue
		}
		if u := gjson.Get(data, "usage"); u.Exists() {
			forwarded = append(forwarded, u)
		}
	}
	require.Len(t, forwarded, 1, "exactly one usage chunk reaches the client:\n%s", w.Body.String())
	assert.Equal(t, int64(2488), forwarded[0].Get("prompt_tokens").Int())
	assert.Equal(t, int64(64), forwarded[0].Get("completion_tokens").Int())
	assert.Equal(t, int64(2048), forwarded[0].Get("prompt_tokens_details.cached_tokens").Int())
	assert.Equal(t, int64(320), forwarded[0].Get("prompt_tokens_details.cache_write_tokens").Int())
}

func TestHandleOpenAIChatStream_ZeroReasoningTokens(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := &closeNotifyRecorder{ResponseRecorder: httptest.NewRecorder()}
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	dec := &fakeChatDecoder{events: []string{
		buildChatChunkJSON(t, 10, 5, 0, 0),
	}, current: -1}
	stream := openaistream.NewStream[openai.ChatCompletionChunk](dec, nil)

	hc := newTestHandleContext(c)
	hc.DisableStreamUsage = true

	usage, err := HandleOpenAIChatStream(hc, stream)
	require.NoError(t, err)
	require.NotNil(t, usage)
	// ReasoningTokens must be zero when SDK doesn't surface it
	assert.Equal(t, 0, usage.ReasoningTokens)
}

// TestHandleOpenAIChatStream_ReasoningPassthrough: upstream thinking text in
// the OpenAI spelling (delta.reasoning / delta.reasoning_details, as emitted by
// Command Code / OpenRouter-style providers) must reach the client normalized
// to reasoning_content — the spelling tingly-box itself emits on converter
// paths. The handler rebuilds each delta from a fixed field whitelist, and the
// DeepSeek spelling (delta.reasoning_content) currently isn't in it either, so
// the thinking text is silently dropped (#1773).
func TestHandleOpenAIChatStream_ReasoningPassthrough(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := &closeNotifyRecorder{ResponseRecorder: httptest.NewRecorder()}
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	dec := &fakeChatDecoder{events: []string{
		`{"id":"chatcmpl-test","object":"chat.completion.chunk","created":1000,"model":"gpt-4o","choices":[{"index":0,"delta":{"role":"assistant"},"finish_reason":null}]}`,
		`{"id":"chatcmpl-test","object":"chat.completion.chunk","created":1000,"model":"gpt-4o","choices":[{"index":0,"delta":{"reasoning":"Let me think about this carefully."},"finish_reason":null}]}`,
		`{"id":"chatcmpl-test","object":"chat.completion.chunk","created":1000,"model":"gpt-4o","choices":[{"index":0,"delta":{"reasoning_details":[{"type":"reasoning","text":"Planning the arithmetic."}]},"finish_reason":null}]}`,
		`{"id":"chatcmpl-test","object":"chat.completion.chunk","created":1000,"model":"gpt-4o","choices":[{"index":0,"delta":{"reasoning_content":"DeepSeek spelling streams through."},"finish_reason":null}]}`,
		`{"id":"chatcmpl-test","object":"chat.completion.chunk","created":1000,"model":"gpt-4o","choices":[{"index":0,"delta":{"content":"390"},"finish_reason":null}]}`,
		buildChatFinishChunkJSON(t),
	}, current: -1}
	stream := openaistream.NewStream[openai.ChatCompletionChunk](dec, nil)

	hc := newTestHandleContext(c)
	hc.DisableStreamUsage = true

	_, err := HandleOpenAIChatStream(hc, stream)
	require.NoError(t, err)

	body := w.Body.String()
	// delta.reasoning is normalized into reasoning_content
	assert.Contains(t, body, `"reasoning_content":"Let me think about this carefully."`)
	// so is the text inside delta.reasoning_details
	assert.Contains(t, body, `"reasoning_content":"Planning the arithmetic."`)
	// the DeepSeek spelling passes through unchanged
	assert.Contains(t, body, `"reasoning_content":"DeepSeek spelling streams through."`)
	// the answer text still streams through untouched
	assert.Contains(t, body, `"content":"390"`)
}

// fakeChatDecoder replays chat completion chunks.
type fakeChatDecoder struct {
	events  []string
	current int
	next    int
}

func (f *fakeChatDecoder) Next() bool {
	if f.next >= len(f.events) {
		return false
	}
	f.current = f.next
	f.next++
	return true
}

func (f *fakeChatDecoder) Event() openaistream.Event {
	return openaistream.Event{Data: []byte(f.events[f.current])}
}

func (f *fakeChatDecoder) Close() error { return nil }
func (f *fakeChatDecoder) Err() error   { return nil }

// ---------------------------------------------------------------------------
// HandleOpenAIResponsesStream
// ---------------------------------------------------------------------------

func TestHandleOpenAIResponsesStream_UsageTokens(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := &closeNotifyRecorder{ResponseRecorder: httptest.NewRecorder()}
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

	decoder := newFakeResponsesDecoder([]string{
		buildResponsesCompletedJSON(t, 50, 30, 7, 15),
	})
	stream := openaistream.NewStream[responses.ResponseStreamEventUnion](decoder, nil)

	hc := newTestHandleContext(c)

	usage, err := HandleOpenAIResponsesStream(hc, stream, "gpt-4o")
	require.NoError(t, err)

	// OpenAI Responses API: input=50 total, cached=7 → stored as 50-7=43 (uncached only)
	assert.Equal(t, 43, usage.InputTokens)
	assert.Equal(t, 30, usage.OutputTokens)
	assert.Equal(t, 7, usage.CacheReadTokens)
	assert.Equal(t, 15, usage.ReasoningTokens)
}

func TestHandleOpenAIResponsesStream_ZeroReasoningTokens(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := &closeNotifyRecorder{ResponseRecorder: httptest.NewRecorder()}
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

	decoder := newFakeResponsesDecoder([]string{
		buildResponsesCompletedJSON(t, 20, 10, 0, 0),
	})
	stream := openaistream.NewStream[responses.ResponseStreamEventUnion](decoder, nil)

	hc := newTestHandleContext(c)

	usage, err := HandleOpenAIResponsesStream(hc, stream, "gpt-4o")
	require.NoError(t, err)

	assert.Equal(t, 20, usage.InputTokens)
	assert.Equal(t, 10, usage.OutputTokens)
	assert.Equal(t, 0, usage.CacheReadTokens)
	assert.Equal(t, 0, usage.ReasoningTokens)
}

// TestHandleOpenAIResponsesStream_UpstreamTruncation: an upstream SSE body
// that ends cleanly without any terminal event (completed/failed/incomplete)
// must not be forwarded as a bare EOF — strict clients (Codex) turn that into
// "stream closed before response.completed" with nothing to diagnose (#1384).
// The handler must emit an explicit error event and return an error.
func TestHandleOpenAIResponsesStream_UpstreamTruncation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := &closeNotifyRecorder{ResponseRecorder: httptest.NewRecorder()}
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

	decoder := newFakeResponsesDecoder([]string{
		`{"type":"response.created","response":{"id":"resp_1"}}`,
		`{"type":"response.output_text.delta","item_id":"item_1","output_index":0,"delta":"partial"}`,
	})
	stream := openaistream.NewStream[responses.ResponseStreamEventUnion](decoder, nil)

	hc := newTestHandleContext(c)

	_, err := HandleOpenAIResponsesStream(hc, stream, "gpt-4o")
	require.Error(t, err, "truncated upstream stream must surface an error")
	assert.Contains(t, err.Error(), "without a terminal event")

	body := w.Body.String()
	// Partial content already forwarded stays forwarded.
	assert.Contains(t, body, "partial")
	// An explicit error event reaches the client instead of a bare EOF.
	assert.Contains(t, body, "upstream_truncated")
	// Nothing fabricated a clean completion.
	assert.NotContains(t, body, "response.completed")
}

// TestHandleOpenAIResponsesStream_TerminalEventNoError: the guard above must
// not fire on a normal stream that ends with response.completed.
func TestHandleOpenAIResponsesStream_TerminalEventNoError(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := &closeNotifyRecorder{ResponseRecorder: httptest.NewRecorder()}
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

	decoder := newFakeResponsesDecoder([]string{
		buildResponsesCompletedJSON(t, 50, 30, 7, 15),
	})
	stream := openaistream.NewStream[responses.ResponseStreamEventUnion](decoder, nil)

	hc := newTestHandleContext(c)

	_, err := HandleOpenAIResponsesStream(hc, stream, "gpt-4o")
	require.NoError(t, err)
	assert.NotContains(t, w.Body.String(), "upstream_truncated")
}

// Codex deserializes completion usage strictly. In particular, null is valid,
// but a partial object created by backfilling only reasoning_tokens is not.
func TestHandleOpenAIResponsesStream_CompletionUsageContract(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		name  string
		usage string
	}{
		{"null usage", `null`},
		{"absent usage", ``},
		{"absent details", `{"input_tokens":7,"output_tokens":3,"total_tokens":10}`},
		{"empty details", `{"input_tokens":7,"output_tokens":3,"total_tokens":10,"input_tokens_details":{},"output_tokens_details":{}}`},
		{"null counters", `{"input_tokens":7,"output_tokens":3,"total_tokens":10,"input_tokens_details":{"cached_tokens":null},"output_tokens_details":{"reasoning_tokens":null}}`},
		{"null details", `{"input_tokens":7,"output_tokens":3,"total_tokens":10,"input_tokens_details":null,"output_tokens_details":null}`},
		{"reported counters", `{"input_tokens":7,"output_tokens":3,"total_tokens":10,"input_tokens_details":{"cached_tokens":2,"cache_write_tokens":1},"output_tokens_details":{"reasoning_tokens":1}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := &closeNotifyRecorder{ResponseRecorder: httptest.NewRecorder()}
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
			response := `{"id":"resp_contract","status":"completed"`
			if tc.usage != "" {
				response += `,"usage":` + tc.usage
			}
			response += `}`
			decoder := newFakeResponsesDecoder([]string{`{"type":"response.completed","response":` + response + `}`})
			upstream := openaistream.NewStream[responses.ResponseStreamEventUnion](decoder, nil)
			stat, err := HandleOpenAIResponsesStream(newTestHandleContext(c), upstream, "model")
			require.NoError(t, err)
			events := parseSSEEvents(w.Body.String())
			completed := events["response.completed"]
			require.NotNil(t, completed)
			raw, err := json.Marshal(completed)
			require.NoError(t, err)
			usage := gjson.GetBytes(raw, "response.usage")
			if tc.usage == "" {
				assert.False(t, usage.Exists())
				return
			}
			if tc.usage == "null" {
				assert.True(t, usage.Exists())
				assert.Equal(t, gjson.Null, usage.Type)
				return
			}
			for _, field := range []string{"input_tokens", "output_tokens", "total_tokens"} {
				assert.Equal(t, gjson.Number, usage.Get(field).Type, field)
				assert.Equal(t, gjson.Get(tc.usage, field).Int(), usage.Get(field).Int(), field)
			}
			for _, field := range []string{"input_tokens_details.cached_tokens", "output_tokens_details.reasoning_tokens"} {
				detailsField, _, _ := strings.Cut(field, ".")
				details := usage.Get(detailsField)
				if details.IsObject() {
					assert.Equal(t, gjson.Number, usage.Get(field).Type, field)
					assert.Equal(t, gjson.Get(tc.usage, field).Int(), usage.Get(field).Int(), field)
				}
			}
			if tc.name == "reported counters" {
				assert.Equal(t, int64(1), usage.Get("input_tokens_details.cache_write_tokens").Int())
				assert.Equal(t, 5, stat.InputTokens)
				assert.Equal(t, 2, stat.CacheReadTokens)
				assert.Equal(t, 1, stat.CacheWriteTokens)
				assert.Equal(t, 1, stat.ReasoningTokens)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// HandleOpenAIResponsesStreamToAnthropic
// ---------------------------------------------------------------------------

func TestHandleOpenAIResponsesStreamToAnthropic_UsageTokens(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := &closeNotifyRecorder{ResponseRecorder: httptest.NewRecorder()}
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)

	decoder := newFakeResponsesDecoder([]string{
		buildResponsesCompletedJSON(t, 60, 25, 12, 8),
	})
	stream := openaistream.NewStream[responses.ResponseStreamEventUnion](decoder, nil)

	usage, err := HandleOpenAIResponsesStreamToAnthropic(c, stream, "gpt-4o")
	require.NoError(t, err)

	// OpenAI Responses API: input=60 total, cached=12 → stored as 60-12=48 (uncached only)
	assert.Equal(t, 48, usage.InputTokens)
	assert.Equal(t, 25, usage.OutputTokens)
	assert.Equal(t, 12, usage.CacheReadTokens)
	assert.Equal(t, 8, usage.ReasoningTokens)
}

func TestHandleOpenAIResponsesStreamToAnthropic_ZeroCacheAndReasoning(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := &closeNotifyRecorder{ResponseRecorder: httptest.NewRecorder()}
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)

	decoder := newFakeResponsesDecoder([]string{
		buildResponsesCompletedJSON(t, 30, 15, 0, 0),
	})
	stream := openaistream.NewStream[responses.ResponseStreamEventUnion](decoder, nil)

	usage, err := HandleOpenAIResponsesStreamToAnthropic(c, stream, "gpt-4o")
	require.NoError(t, err)

	assert.Equal(t, 30, usage.InputTokens)
	assert.Equal(t, 15, usage.OutputTokens)
	assert.Equal(t, 0, usage.CacheReadTokens)
	assert.Equal(t, 0, usage.ReasoningTokens)
}

// ---------------------------------------------------------------------------
// HandleAnthropic (passthrough — no reasoning tokens in Anthropic SDK)
// ---------------------------------------------------------------------------

func TestHandleAnthropic_UsageTokens(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := &closeNotifyRecorder{ResponseRecorder: httptest.NewRecorder()}
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)

	// message_delta carries usage in the Anthropic stream
	events := []string{
		buildAnthropicMessageDeltaJSON(t, 35, 18, 5),
	}
	decoder := newFakeAnthropicDecoder(events)
	stream := anthropicstream.NewStream[anthropic.MessageStreamEventUnion](decoder, nil)

	hc := newTestHandleContext(c)

	usage, err := HandleAnthropic(hc, stream)
	require.NoError(t, err)

	assert.Equal(t, 35, usage.InputTokens)
	assert.Equal(t, 18, usage.OutputTokens)
	assert.Equal(t, 5, usage.CacheReadTokens)
	assert.Equal(t, 0, usage.ReasoningTokens) // Anthropic SDK has no reasoning tokens
}

// TestHandleAnthropic_RealStreamFormat verifies input_tokens from message_start are
// captured. The real Anthropic API puts input_tokens in message_start.message.usage
// and only output_tokens in message_delta.usage — not input_tokens in both.
func TestHandleAnthropic_RealStreamFormat(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := &closeNotifyRecorder{ResponseRecorder: httptest.NewRecorder()}
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)

	events := []string{
		buildAnthropicMessageStartJSON(t, 35, 5), // input_tokens=35, cache=5
		buildAnthropicOutputOnlyDeltaJSON(t, 18), // output_tokens=18 only
	}
	decoder := newFakeAnthropicDecoder(events)
	stream := anthropicstream.NewStream[anthropic.MessageStreamEventUnion](decoder, nil)

	hc := newTestHandleContext(c)

	usage, err := HandleAnthropic(hc, stream)
	require.NoError(t, err)

	assert.Equal(t, 35, usage.InputTokens, "input_tokens must come from message_start")
	assert.Equal(t, 18, usage.OutputTokens)
	assert.Equal(t, 5, usage.CacheReadTokens)
}

// ---------------------------------------------------------------------------
// HandleAnthropicBeta
// ---------------------------------------------------------------------------

// TestHandleAnthropicBeta_RealStreamFormat verifies input_tokens from message_start
// are captured for the beta passthrough handler.
func TestHandleAnthropicBeta_RealStreamFormat(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := &closeNotifyRecorder{ResponseRecorder: httptest.NewRecorder()}
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)

	events := []string{
		buildAnthropicMessageStartJSON(t, 40, 8), // input_tokens=40, cache=8
		buildAnthropicOutputOnlyDeltaJSON(t, 22), // output_tokens=22 only
	}
	decoder := newFakeAnthropicDecoder(events)
	stream := anthropicstream.NewStream[anthropic.BetaRawMessageStreamEventUnion](decoder, nil)

	hc := newTestHandleContext(c)

	usage, err := HandleAnthropicBeta(hc, stream)
	require.NoError(t, err)

	assert.Equal(t, 40, usage.InputTokens, "input_tokens must come from message_start")
	assert.Equal(t, 22, usage.OutputTokens)
	assert.Equal(t, 8, usage.CacheReadTokens)
}

// ---------------------------------------------------------------------------
// TTFT for passthrough handlers (which write raw upstream bytes, bypassing
// the converter content gates, so they must mark TTFT themselves).
// ---------------------------------------------------------------------------

// TestHandleAnthropic_Passthrough_MarksTTFT verifies the Anthropic passthrough
// records TTFT on the first content_block_delta, not the message_start frame.
func TestHandleAnthropic_Passthrough_MarksTTFT(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := &closeNotifyRecorder{ResponseRecorder: httptest.NewRecorder()}
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)

	events := []string{
		buildAnthropicMessageStartJSON(t, 5, 0), // structural frame — must NOT mark
		buildAnthropicContentBlockDeltaJSON(t, "hi"),
	}
	stream := anthropicstream.NewStream[anthropic.MessageStreamEventUnion](newFakeAnthropicDecoder(events), nil)

	_, err := HandleAnthropic(newTestHandleContext(c), stream)
	require.NoError(t, err)

	_, ok := c.Get(constant.CtxKeyFirstTokenTime)
	assert.True(t, ok, "Anthropic passthrough must mark TTFT on the content delta")
}

// TestHandleAnthropic_Passthrough_NoTTFTOnStructuralOnly verifies no TTFT is
// recorded when the stream contains only structural events (no content).
func TestHandleAnthropic_Passthrough_NoTTFTOnStructuralOnly(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := &closeNotifyRecorder{ResponseRecorder: httptest.NewRecorder()}
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)

	events := []string{
		buildAnthropicMessageStartJSON(t, 5, 0), // structural only
	}
	stream := anthropicstream.NewStream[anthropic.MessageStreamEventUnion](newFakeAnthropicDecoder(events), nil)

	_, err := HandleAnthropic(newTestHandleContext(c), stream)
	require.NoError(t, err)

	_, ok := c.Get(constant.CtxKeyFirstTokenTime)
	assert.False(t, ok, "no content delta must not mark TTFT")
}

// TestHandleAnthropicBeta_Passthrough_MarksTTFT is the beta-passthrough variant.
func TestHandleAnthropicBeta_Passthrough_MarksTTFT(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := &closeNotifyRecorder{ResponseRecorder: httptest.NewRecorder()}
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)

	events := []string{
		buildAnthropicMessageStartJSON(t, 5, 0),
		buildAnthropicContentBlockDeltaJSON(t, "hi"),
	}
	stream := anthropicstream.NewStream[anthropic.BetaRawMessageStreamEventUnion](newFakeAnthropicDecoder(events), nil)

	_, err := HandleAnthropicBeta(newTestHandleContext(c), stream)
	require.NoError(t, err)

	_, ok := c.Get(constant.CtxKeyFirstTokenTime)
	assert.True(t, ok, "Anthropic beta passthrough must mark TTFT on the content delta")
}

// TestHandleOpenAIChatStream_Passthrough_MarksTTFT verifies the OpenAI Chat
// passthrough records TTFT on the first content chunk, skipping the role-only delta.
func TestHandleOpenAIChatStream_Passthrough_MarksTTFT(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := &closeNotifyRecorder{ResponseRecorder: httptest.NewRecorder()}
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	dec := &fakeChatDecoder{events: []string{
		buildChatRoleOnlyChunkJSON(t), // structural frame — must NOT mark
		buildChatContentChunkJSON(t, "hi"),
		buildChatFinishChunkJSON(t),
	}, current: -1}
	stream := openaistream.NewStream[openai.ChatCompletionChunk](dec, nil)

	hc := newTestHandleContext(c)
	hc.DisableStreamUsage = true
	_, err := HandleOpenAIChatStream(hc, stream)
	require.NoError(t, err)

	_, ok := c.Get(constant.CtxKeyFirstTokenTime)
	assert.True(t, ok, "OpenAI Chat passthrough must mark TTFT on the first content chunk")
}

func TestHandleOpenAIChatStream_Passthrough_TruncatedStreamErrors(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := &closeNotifyRecorder{ResponseRecorder: httptest.NewRecorder()}
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	dec := &fakeChatDecoder{events: []string{
		buildChatRoleOnlyChunkJSON(t),
		buildChatContentChunkJSON(t, "partial"),
	}, current: -1}
	stream := openaistream.NewStream[openai.ChatCompletionChunk](dec, nil)

	hc := newTestHandleContext(c)
	hc.DisableStreamUsage = true
	_, err := HandleOpenAIChatStream(hc, stream)
	require.ErrorContains(t, err, "without a finish reason")
	assert.Contains(t, w.Body.String(), `"type":"stream_error"`)
	assert.NotContains(t, w.Body.String(), "[DONE]")
}

// TestHandleOpenAIChatStream_Passthrough_NoTTFTOnRoleOnly verifies no TTFT is
// recorded when the stream contains only the role-only delta.
func TestHandleOpenAIChatStream_Passthrough_NoTTFTOnRoleOnly(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := &closeNotifyRecorder{ResponseRecorder: httptest.NewRecorder()}
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	dec := &fakeChatDecoder{events: []string{
		buildChatRoleOnlyChunkJSON(t),
	}, current: -1}
	stream := openaistream.NewStream[openai.ChatCompletionChunk](dec, nil)

	hc := newTestHandleContext(c)
	hc.DisableStreamUsage = true
	_, err := HandleOpenAIChatStream(hc, stream)
	require.NoError(t, err)

	_, ok := c.Get(constant.CtxKeyFirstTokenTime)
	assert.False(t, ok, "role-only delta must not mark TTFT")
}

// TestHandleOpenAIChatStream_InvokesStreamEventHooks pins the mechanism the
// recording tap relies on: ProcessStream must invoke every OnStreamEvent hook
// once per chunk before relaying it, so the response fingerprint sees every
// upstream chunk.
func TestHandleOpenAIChatStream_InvokesStreamEventHooks(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := &closeNotifyRecorder{ResponseRecorder: httptest.NewRecorder()}
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	dec := &fakeChatDecoder{events: []string{
		buildChatRoleOnlyChunkJSON(t),
		buildChatContentChunkJSON(t, "hi"),
		buildChatFinishChunkJSON(t),
	}, current: -1}
	stream := openaistream.NewStream[openai.ChatCompletionChunk](dec, nil)

	hc := newTestHandleContext(c)
	hc.DisableStreamUsage = true
	var seen int
	hc.OnStreamEventHooks = append(hc.OnStreamEventHooks, func(event interface{}) error {
		seen++
		return nil
	})
	_, err := HandleOpenAIChatStream(hc, stream)
	require.NoError(t, err)
	assert.Equal(t, 3, seen, "one hook call per chunk")
}

// TestHandleOpenAIResponsesStream_InvokesStreamEventHooks pins the hook
// invocation added to the Responses loop (which does not use ProcessStream).
func TestHandleOpenAIResponsesStream_InvokesStreamEventHooks(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := &closeNotifyRecorder{ResponseRecorder: httptest.NewRecorder()}
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

	decoder := newFakeResponsesDecoder([]string{
		buildResponsesCompletedJSON(t, 50, 30, 7, 15),
	})
	stream := openaistream.NewStream[responses.ResponseStreamEventUnion](decoder, nil)

	hc := newTestHandleContext(c)
	var seen int
	hc.OnStreamEventHooks = append(hc.OnStreamEventHooks, func(event interface{}) error {
		seen++
		return nil
	})
	_, err := HandleOpenAIResponsesStream(hc, stream, "gpt-4o")
	require.NoError(t, err)
	assert.Equal(t, 1, seen, "the Responses loop must invoke stream event hooks")
}
