package protocol

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// TestOpenAIChatCompletionRequestPreservesAssistantReasoningContent is the
// ingress regression for #3333: historical assistant messages[].reasoning_content
// (including tool-call turns) must survive the decode -> encode round trip so
// an OpenAI-compatible provider receives it unchanged.
func TestOpenAIChatCompletionRequestPreservesAssistantReasoningContent(t *testing.T) {
	tests := []struct {
		name      string
		stream    bool
		reasoning string
	}{
		{name: "text", reasoning: `"synthetic history"`},
		{name: "streaming", stream: true, reasoning: `"synthetic history"`},
		{name: "empty string", reasoning: `""`},
		{name: "null", reasoning: `null`},
		{name: "unicode", reasoning: `"推論：ツールを呼び出す"`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := []byte(`{
				"model": "test",
				"stream": ` + map[bool]string{true: "true", false: "false"}[tt.stream] + `,
				"reasoning_effort": "high",
				"messages": [
					{
						"role": "assistant",
						"content": "",
						"reasoning_content": ` + tt.reasoning + `,
						"tool_calls": [
							{"id": "call_test", "type": "function",
							 "function": {"name": "test", "arguments": "{}"}}
						]
					},
					{"role": "tool", "tool_call_id": "call_test", "content": "OK"}
				]
			}`)

			var req OpenAIChatCompletionRequest
			require.NoError(t, json.Unmarshal(body, &req))

			out, err := json.Marshal(&req)
			require.NoError(t, err)

			assert.Equal(t, tt.stream, gjson.GetBytes(out, "stream").Bool())
			got := gjson.GetBytes(out, "messages.0.reasoning_content")
			require.True(t, got.Exists(), "reasoning_content was lost during round trip: %s", out)
			assert.Equal(t, tt.reasoning, got.Raw)
			assert.Equal(t, "high", gjson.GetBytes(out, "reasoning_effort").Str)
			assert.Equal(t, "call_test", gjson.GetBytes(out, "messages.0.tool_calls.0.id").Str)
			assert.Equal(t, "call_test", gjson.GetBytes(out, "messages.1.tool_call_id").Str)
			assert.Equal(t, "OK", gjson.GetBytes(out, "messages.1.content").Str)
		})
	}
}

// Omitted reasoning_content must stay omitted rather than gaining an empty or
// null field.
func TestOpenAIChatCompletionRequestOmitsAbsentAssistantReasoningContent(t *testing.T) {
	body := []byte(`{"model":"test","messages":[{"role":"assistant","content":"hi"}]}`)

	var req OpenAIChatCompletionRequest
	require.NoError(t, json.Unmarshal(body, &req))

	out, err := json.Marshal(&req)
	require.NoError(t, err)
	assert.False(t, gjson.GetBytes(out, "messages.0.reasoning_content").Exists(),
		"absent reasoning_content must stay absent: %s", out)
}

// reasoning_content is a string-or-null assistant extension; other JSON value
// types are rejected at ingress instead of being silently dropped.
func TestOpenAIChatCompletionRequestRejectsInvalidAssistantReasoningContent(t *testing.T) {
	for _, raw := range []string{`123`, `true`, `{"value":"x"}`, `["x"]`} {
		t.Run(raw, func(t *testing.T) {
			body := []byte(`{"model":"test","messages":[{"role":"assistant","content":"","reasoning_content":` + raw + `}]}`)
			var req OpenAIChatCompletionRequest
			require.Error(t, json.Unmarshal(body, &req))
		})
	}
}
