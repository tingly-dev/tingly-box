package stream

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/openai/openai-go/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/protocol/wire"
)

// TestHandleOpenAIChatToResponsesStream_TextOnly tests the Chat to Responses stream conversion
// with text-only content (no tool calls). The upstream stream is synthetic,
// so the test runs offline through the real SDK decoder and handler path.
func TestHandleOpenAIChatToResponsesStream_TextOnly(t *testing.T) {
	model := "gpt-4o-mini"

	stream := newChatChunkStream(chunkSSE(t, []map[string]any{
		{
			"id": "chatcmpl-test", "object": "chat.completion.chunk", "created": 1, "model": model,
			"choices": []any{map[string]any{
				"index": 0,
				"delta": map[string]any{"role": "assistant", "content": "Hello, World!"},
			}},
		},
		{
			"choices": []any{map[string]any{
				"index": 0, "delta": map[string]any{}, "finish_reason": "stop",
			}},
			"usage": map[string]any{"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15},
		},
	}))

	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	usage, err := HandleOpenAIChatToResponsesStream(protocol.NewHandleContext(c, model), stream, model)
	require.NoError(t, err)

	t.Logf("Usage stats: input=%d, output=%d", usage.InputTokens, usage.OutputTokens)

	body := w.Body.String()
	t.Logf("Response body:\n%s", body)

	events := parseResponsesSSEEvents(t, body)

	createdEvent, ok := events["response.created"]
	require.True(t, ok, "Should have response.created event")
	require.Contains(t, createdEvent, "response")
	response := createdEvent["response"].(map[string]interface{})
	assert.Equal(t, "in_progress", response["status"])

	foundTextDelta := false
	for eventType, eventData := range events {
		if eventType == "response.output_text.delta" {
			foundTextDelta = true
			delta := eventData["delta"].(string)
			t.Logf("Text delta: %s", delta)
		}
	}
	assert.True(t, foundTextDelta, "Should have response.output_text.delta event")

	completedEvent, ok := events["response.completed"]
	require.True(t, ok, "Should have response.completed event")
	completedResponse := completedEvent["response"].(map[string]interface{})
	assert.Equal(t, "completed", completedResponse["status"])

	assert.Contains(t, body, "data: [DONE]")
	assert.Equal(t, "text/event-stream; charset=utf-8", w.Header().Get("Content-Type"))
}

// TestHandleOpenAIChatToResponsesStream_WithToolCalls tests the Chat to Responses stream conversion
// with tool calls. The upstream stream is synthetic, so the test runs offline
// through the real SDK decoder and handler path.
func TestHandleOpenAIChatToResponsesStream_WithToolCalls(t *testing.T) {
	model := "gpt-4o-mini"

	stream := newChatChunkStream(chunkSSE(t, []map[string]any{
		{
			"id": "chatcmpl-test", "object": "chat.completion.chunk", "created": 1, "model": model,
			"choices": []any{map[string]any{
				"index": 0,
				"delta": map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{
					"index": 0, "id": "call_1", "type": "function",
					"function": map[string]any{"name": "get_weather", "arguments": `{"location":`},
				}}},
			}},
		},
		{
			"choices": []any{map[string]any{
				"index": 0,
				"delta": map[string]any{"tool_calls": []any{map[string]any{
					"index":    0,
					"function": map[string]any{"arguments": `"London, UK"}`},
				}}},
			}},
		},
		{
			"choices": []any{map[string]any{
				"index": 0, "delta": map[string]any{}, "finish_reason": "tool_calls",
			}},
			"usage": map[string]any{"prompt_tokens": 12, "completion_tokens": 8, "total_tokens": 20},
		},
	}))

	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	usage, err := HandleOpenAIChatToResponsesStream(protocol.NewHandleContext(c, model), stream, model)
	require.NoError(t, err)

	t.Logf("Usage stats: input=%d, output=%d", usage.InputTokens, usage.OutputTokens)

	body := w.Body.String()
	t.Logf("Response body:\n%s", body)

	events := parseResponsesSSEEvents(t, body)

	_, ok := events["response.created"]
	require.True(t, ok, "Should have response.created event")

	foundItemAdded := false
	foundArgsDelta := false

	for eventType, eventData := range events {
		switch eventType {
		case "response.output_item.added":
			foundItemAdded = true
			item := eventData["item"].(map[string]interface{})
			assert.Equal(t, "function_call", item["type"])
			t.Logf("Tool call added: name=%s", item["name"])

		case "response.function_call_arguments.delta":
			foundArgsDelta = true
		}
	}

	assert.True(t, foundItemAdded, "Should have response.output_item.added event")
	assert.True(t, foundArgsDelta, "Should have response.function_call_arguments.delta event")

	completedEvent, ok := events["response.completed"]
	require.True(t, ok, "Should have response.completed event")
	completedResponse := completedEvent["response"].(map[string]interface{})
	output := completedResponse["output"].([]interface{})
	assert.NotEmpty(t, output, "Output should not be empty")
}

// TestSendChatToResponsesEvent tests the helper function
func TestSendChatToResponsesEvent(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	eventData := map[string]interface{}{
		"type": "response.created",
		"response": map[string]interface{}{
			"id":     "resp_123",
			"status": "in_progress",
		},
	}

	OpenAISSE(c, eventData)

	body := w.Body.String()
	assert.Contains(t, body, "data:")
	assert.Contains(t, body, `"type":"response.created"`)
}

// TestResponsesSSEWriter tests the responsesSSEWriter helper.
func TestResponsesSSEWriter(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	writer := responsesSSEWriter(c)

	evt := wire.ResponsesCreatedEvent{
		Type:           "response.created",
		SequenceNumber: 1,
		Response: wire.ResponsesWireResponse{
			ID:     "resp_test_123",
			Object: "response",
			Status: "in_progress",
			Output: []wire.ResponsesOutputItemWire{},
		},
	}
	err := writer(evt)
	require.NoError(t, err)

	body := w.Body.String()
	assert.Contains(t, body, `"type":"response.created"`)
	assert.Contains(t, body, `"id":"resp_test_123"`)
}

// TestChatToResponsesConverter_TextDelta tests that the converter emits
// the correct events for a text content delta.
func TestChatToResponsesConverter_TextDelta(t *testing.T) {
	conv := NewChatToResponsesConverter(nil, "gpt-4o-mini", nil)
	// Simulate processing a chunk with text content
	conv.processChunk(&openai.ChatCompletionChunk{
		Choices: []openai.ChatCompletionChunkChoice{
			{Delta: openai.ChatCompletionChunkChoiceDelta{Content: "Hello, World!"}},
		},
	})

	// Should emit the complete Responses text lifecycle before the delta.
	require.Len(t, conv.pending, 5)
	assert.Equal(t, "response.created", conv.pending[0].(wire.ResponsesCreatedEvent).Type)
	assert.Equal(t, "response.in_progress", conv.pending[1].(wire.ResponsesInProgressEvent).Type)
	assert.Equal(t, "response.output_item.added", conv.pending[2].(wire.ResponsesOutputItemAddedEvent).Type)
	assert.Equal(t, "response.content_part.added", conv.pending[3].(wire.ResponsesContentPartAddedEvent).Type)
	assert.Equal(t, "response.output_text.delta", conv.pending[4].(wire.ResponsesOutputTextDeltaEvent).Type)

	delta := conv.pending[4].(wire.ResponsesOutputTextDeltaEvent)
	assert.Equal(t, "Hello, World!", delta.Delta)
}

// TestChatToResponsesConverter_ToolCall tests that the converter emits
// tool call events correctly.
func TestChatToResponsesConverter_ToolCall(t *testing.T) {
	conv := NewChatToResponsesConverter(nil, "gpt-4o-mini", nil)
	conv.hasSentCreated = true // skip created event

	conv.processChunk(&openai.ChatCompletionChunk{
		Choices: []openai.ChatCompletionChunkChoice{
			{Delta: openai.ChatCompletionChunkChoiceDelta{
				ToolCalls: []openai.ChatCompletionChunkChoiceDeltaToolCall{
					{
						Index:    0,
						ID:       "call_123",
						Function: openai.ChatCompletionChunkChoiceDeltaToolCallFunction{Name: "get_weather", Arguments: `{"loc`},
					},
				},
			}},
		},
	})

	require.Len(t, conv.pending, 2)
	added := conv.pending[0].(wire.ResponsesOutputItemAddedEvent)
	assert.Equal(t, "response.output_item.added", added.Type)
	assert.Equal(t, "get_weather", added.Item.Name)

	argsDelta := conv.pending[1].(wire.ResponsesFunctionCallArgumentsDeltaEvent)
	assert.Equal(t, "response.function_call_arguments.delta", argsDelta.Type)
	assert.Equal(t, `{"loc`, argsDelta.Delta)
}

func TestChatToResponsesConverter_ToolOnlyUsesFirstOutputIndex(t *testing.T) {
	conv := NewChatToResponsesConverter(nil, "gpt-4o-mini", nil)
	conv.hasSentCreated = true

	conv.processChunk(&openai.ChatCompletionChunk{Choices: []openai.ChatCompletionChunkChoice{{
		Delta: openai.ChatCompletionChunkChoiceDelta{ToolCalls: []openai.ChatCompletionChunkChoiceDeltaToolCall{{
			Index: 0,
			ID:    "call_123",
			Function: openai.ChatCompletionChunkChoiceDeltaToolCallFunction{
				Name: "get_weather", Arguments: `{"city":"Paris"}`,
			},
		}}},
	}}})
	conv.processChunk(&openai.ChatCompletionChunk{Choices: []openai.ChatCompletionChunkChoice{{
		FinishReason: "tool_calls",
	}}})
	conv.emitCompletionEvents() // clean upstream end after the finish chunk

	added := conv.pending[0].(wire.ResponsesOutputItemAddedEvent)
	assert.Equal(t, 0, added.OutputIndex)

	var done wire.ResponsesOutputItemDoneEvent
	var completed wire.ResponsesCompletedEvent
	for _, event := range conv.pending {
		switch event := event.(type) {
		case wire.ResponsesOutputItemDoneEvent:
			done = event
		case wire.ResponsesCompletedEvent:
			completed = event
		}
	}
	assert.Equal(t, 0, done.OutputIndex)
	require.Len(t, completed.Response.Output, 1)
	assert.Equal(t, "function_call", completed.Response.Output[0].Type)
	assert.Equal(t, "call_123", completed.Response.Output[0].CallID)
}

// TestChatToResponsesConverter_CompletedEvent tests usage propagation
// into the response.completed event.
func TestChatToResponsesConverter_CompletedEvent(t *testing.T) {
	conv := NewChatToResponsesConverter(nil, "gpt-4o-mini", nil)
	conv.hasSentCreated = true
	conv.usage = protocol.NewTokenUsage(10, 20)
	conv.hasUsage = true

	conv.processChunk(&openai.ChatCompletionChunk{
		Choices: []openai.ChatCompletionChunkChoice{
			{FinishReason: "stop"},
		},
	})
	conv.emitCompletionEvents() // clean upstream end after the finish chunk

	// Should emit response.completed
	var completed *wire.ResponsesCompletedEvent
	for _, evt := range conv.pending {
		if ce, ok := evt.(wire.ResponsesCompletedEvent); ok {
			completed = &ce
		}
	}
	require.NotNil(t, completed, "should emit response.completed")
	assert.Equal(t, "completed", completed.Response.Status)
	assert.Equal(t, int64(10), completed.Response.Usage.InputTokens)
	assert.Equal(t, int64(20), completed.Response.Usage.OutputTokens)
}

// TestChatToResponsesConverter_WithReasoningTokens verifies reasoning_tokens
// are propagated into the wire response's output_tokens_details.
func TestChatToResponsesConverter_WithReasoningTokens(t *testing.T) {
	conv := NewChatToResponsesConverter(nil, "o3-mini", nil)
	conv.hasSentCreated = true
	conv.usage = protocol.NewTokenUsageFull(45, 30, 5, 0, 12)
	conv.hasUsage = true

	conv.processChunk(&openai.ChatCompletionChunk{
		Choices: []openai.ChatCompletionChunkChoice{
			{FinishReason: "stop"},
		},
	})
	conv.emitCompletionEvents() // clean upstream end after the finish chunk

	var completed *wire.ResponsesCompletedEvent
	for _, evt := range conv.pending {
		if ce, ok := evt.(wire.ResponsesCompletedEvent); ok {
			completed = &ce
		}
	}
	require.NotNil(t, completed)

	usage := completed.Response.Usage
	require.NotNil(t, usage)
	assert.Equal(t, int64(50), usage.InputTokens)
	assert.Equal(t, int64(30), usage.OutputTokens)
	assert.Equal(t, int64(80), usage.TotalTokens)
	assert.Equal(t, int64(5), usage.InputTokensDetails.CachedTokens)
	assert.Equal(t, int64(12), usage.OutputTokensDetails.ReasoningTokens)
}

// TestChatStreamUsage_DetailFields verifies that wire.ChatStreamUsage
// serialises prompt_tokens_details and completion_tokens_details when non-nil.
func TestChatStreamUsage_DetailFields(t *testing.T) {
	usage := wire.ChatStreamUsage{
		PromptTokens:     100,
		CompletionTokens: 40,
		TotalTokens:      140,
		PromptTokensDetails: &wire.ChatStreamPromptTokenDetails{
			CachedTokens: 20,
		},
		CompletionTokensDetails: &wire.ChatStreamOutputTokenDetails{
			ReasoningTokens: 15,
		},
	}

	data, err := json.Marshal(usage)
	require.NoError(t, err)

	var out map[string]interface{}
	require.NoError(t, json.Unmarshal(data, &out))

	assert.Equal(t, float64(100), out["prompt_tokens"])
	assert.Equal(t, float64(40), out["completion_tokens"])
	assert.Equal(t, float64(140), out["total_tokens"])

	pt := out["prompt_tokens_details"].(map[string]interface{})
	assert.Equal(t, float64(20), pt["cached_tokens"])

	ct := out["completion_tokens_details"].(map[string]interface{})
	assert.Equal(t, float64(15), ct["reasoning_tokens"])
}

// TestChatStreamUsage_NilDetails verifies that nil detail fields are omitted from JSON.
func TestChatStreamUsage_NilDetails(t *testing.T) {
	usage := wire.ChatStreamUsage{
		PromptTokens:     10,
		CompletionTokens: 5,
		TotalTokens:      15,
	}
	data, err := json.Marshal(usage)
	require.NoError(t, err)

	var out map[string]interface{}
	require.NoError(t, json.Unmarshal(data, &out))
	assert.NotContains(t, out, "prompt_tokens_details")
	assert.NotContains(t, out, "completion_tokens_details")
}

// parseResponsesSSEEvents parses SSE response body into a map of events
func parseResponsesSSEEvents(t *testing.T, body string) map[string]map[string]interface{} {
	events := make(map[string]map[string]interface{})
	lines := strings.SplitSeq(body, "\n")

	for line := range lines {
		line = strings.TrimSpace(line)

		if strings.HasPrefix(line, "data: ") {
			data := strings.TrimSpace(strings.TrimPrefix(line, "data: "))

			if data == "[DONE]" {
				continue
			}

			if data != "" {
				var eventData map[string]interface{}
				err := json.Unmarshal([]byte(data), &eventData)
				require.NoError(t, err, "SSE data should be valid JSON")

				eventType, ok := eventData["type"].(string)
				require.True(t, ok, "Event should have a type field")

				events[eventType] = eventData
			}
		}
	}

	return events
}

// TestChatToResponsesConverter_ItemIDsAreCanonicalAndStable verifies the id
// rules Codex relies on (see .design/codex.md): function_call items carry a
// canonical fc_ id distinct from the upstream call_id, parallel calls get
// distinct ids, and output_item.added, output_item.done and the final
// response.completed output all agree on the same id.
func TestChatToResponsesConverter_ItemIDsAreCanonicalAndStable(t *testing.T) {
	conv := NewChatToResponsesConverter(nil, "deepseek-chat", nil)
	conv.hasSentCreated = true

	conv.processChunk(&openai.ChatCompletionChunk{
		Choices: []openai.ChatCompletionChunkChoice{
			{Delta: openai.ChatCompletionChunkChoiceDelta{
				ToolCalls: []openai.ChatCompletionChunkChoiceDeltaToolCall{
					{Index: 0, ID: "call_00_U1b2d3AQCK8kijYksjUn7696", Function: openai.ChatCompletionChunkChoiceDeltaToolCallFunction{Name: "shell", Arguments: `{"cmd":"ls"}`}},
					{Index: 1, ID: "call_01_RvsMG2LRfuzuduZWkC4Q4980", Function: openai.ChatCompletionChunkChoiceDeltaToolCallFunction{Name: "shell", Arguments: `{"cmd":"pwd"}`}},
				},
			}},
		},
	})
	conv.processChunk(&openai.ChatCompletionChunk{
		Choices: []openai.ChatCompletionChunkChoice{{FinishReason: "tool_calls"}},
	})
	conv.emitCompletionEvents() // clean upstream end after the finish chunk

	added := map[string]string{} // call_id -> item id
	done := map[string]string{}
	var final []wire.ResponsesOutputItemWire
	for _, evt := range conv.pending {
		switch e := evt.(type) {
		case wire.ResponsesOutputItemAddedEvent:
			added[e.Item.CallID] = e.Item.ID
		case wire.ResponsesOutputItemDoneEvent:
			done[e.Item.CallID] = e.Item.ID
		case wire.ResponsesCompletedEvent:
			final = e.Response.Output
		}
	}

	require.Len(t, added, 2)
	require.Len(t, done, 2)
	require.Len(t, final, 2)
	assert.Regexp(t, `^resp_[0-9a-f]{32}$`, conv.responseID)
	for callID, itemID := range added {
		assert.Regexp(t, `^fc_[0-9a-f]{32}$`, itemID)
		assert.NotEqual(t, callID, itemID)
		assert.Equal(t, itemID, done[callID], "output_item.done must reuse the added id")
	}
	assert.NotEqual(t, added["call_00_U1b2d3AQCK8kijYksjUn7696"], added["call_01_RvsMG2LRfuzuduZWkC4Q4980"])
	for _, item := range final {
		assert.Equal(t, added[item.CallID], item.ID, "final output must reuse the streamed id")
	}
}
