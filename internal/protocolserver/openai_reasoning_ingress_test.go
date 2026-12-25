package protocolserver

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestOpenAIChatHistoricalReasoningReachesUpstream is the gateway regression
// for #3333: an OpenAI Chat request replayed with assistant reasoning_content
// and tool-call history reaches an OpenAI-compatible provider unchanged.
func TestOpenAIChatHistoricalReasoningReachesUpstream(t *testing.T) {
	gin.SetMode(gin.TestMode)
	upstream, lastBody := newChatBodyRecordingUpstream(t)
	router := newMaxTokensRouter(t, upstream.URL, "client-model", "upstream-model", maxTokensRouterOpts{})

	body := `{
		"model": "client-model",
		"reasoning_effort": "high",
		"messages": [
			{
				"role": "assistant",
				"content": "",
				"reasoning_content": "synthetic history",
				"tool_calls": [
					{"id": "call_test", "type": "function",
					 "function": {"name": "test", "arguments": "{}"}}
				]
			},
			{"role": "tool", "tool_call_id": "call_test", "content": "OK"}
		]
	}`
	req := httptest.NewRequest(http.MethodPost, "/tingly/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	require.Equal(t, http.StatusOK, w.Code, "body: %s", w.Body.String())
	sent := lastBody()
	assert.Equal(t, "high", sent["reasoning_effort"])
	messages, ok := sent["messages"].([]any)
	require.True(t, ok && len(messages) == 2, "unexpected upstream messages: %#v", sent["messages"])

	assistant, ok := messages[0].(map[string]any)
	require.True(t, ok, "assistant message is not an object: %#v", messages[0])
	assert.Equal(t, "synthetic history", assistant["reasoning_content"])
	toolCalls, ok := assistant["tool_calls"].([]any)
	require.True(t, ok && len(toolCalls) == 1, "unexpected upstream tool_calls: %#v", assistant["tool_calls"])
	call, ok := toolCalls[0].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "call_test", call["id"])

	toolMsg, ok := messages[1].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "call_test", toolMsg["tool_call_id"])
	assert.Equal(t, "OK", toolMsg["content"])
}
