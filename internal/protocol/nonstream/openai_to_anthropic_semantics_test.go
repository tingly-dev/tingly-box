package nonstream

import (
	"encoding/json"
	"testing"

	"github.com/openai/openai-go/v4"
	"github.com/openai/openai-go/v4/responses"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResponsesToAnthropicUsesCallID(t *testing.T) {
	var response responses.Response
	require.NoError(t, json.Unmarshal([]byte(`{
		"id":"resp_tool","object":"response","status":"completed","model":"provider-model",
		"output":[{"id":"fc_item","call_id":"call_weather","type":"function_call","name":"get_weather","arguments":"{\"city\":\"Paris\"}","status":"completed"}],
		"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2,"input_tokens_details":{"cached_tokens":0},"output_tokens_details":{"reasoning_tokens":0}}
	}`), &response))

	beta, err := HandleResponsesToAnthropicBeta(&response, "public-model")
	require.NoError(t, err)
	require.Len(t, beta.Content, 1)
	assert.Equal(t, "tool_use", beta.Content[0].Type)
	assert.Equal(t, "call_weather", beta.Content[0].ID)
}

func TestCompleteConversionsPreserveTruncation(t *testing.T) {
	chat := &openai.ChatCompletion{
		ID: "chatcmpl-length",
		Choices: []openai.ChatCompletionChoice{{
			FinishReason: "length",
			Message:      openai.ChatCompletionMessage{Role: "assistant", Content: "partial"},
		}},
	}
	v1, err := ConvertOpenAIChatToAnthropicV1(chat, "public-model")
	require.NoError(t, err)
	assert.Equal(t, "max_tokens", string(v1.StopReason))
	beta, err := ConvertOpenAIChatToAnthropicBeta(chat, "public-model")
	require.NoError(t, err)
	assert.Equal(t, "max_tokens", string(beta.StopReason))

	var response responses.Response
	require.NoError(t, json.Unmarshal([]byte(`{
		"id":"resp_incomplete","object":"response","status":"incomplete","model":"provider-model",
		"incomplete_details":{"reason":"max_output_tokens"},
		"output":[{"id":"msg_1","type":"message","role":"assistant","status":"incomplete","content":[{"type":"output_text","text":"partial","annotations":[]}]}],
		"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2,"input_tokens_details":{"cached_tokens":0},"output_tokens_details":{"reasoning_tokens":0}}
	}`), &response))
	responsesBeta, err := HandleResponsesToAnthropicBeta(&response, "public-model")
	require.NoError(t, err)
	assert.Equal(t, "max_tokens", string(responsesBeta.StopReason))
}

func TestResponsesToAnthropicEmptyIncompleteIsError(t *testing.T) {
	// Shape returned by the ChatGPT Codex backend when it rejects the request
	// before processing it: incomplete/max_output_tokens with zero usage and
	// an empty output array. Reporting max_tokens would be misleading.
	var response responses.Response
	require.NoError(t, json.Unmarshal([]byte(`{
		"id":"resp_rejected","object":"response","status":"incomplete","model":"provider-model",
		"incomplete_details":{"reason":"max_output_tokens"},
		"usage":{"input_tokens":0,"output_tokens":0,"total_tokens":0,"input_tokens_details":{"cached_tokens":0},"output_tokens_details":{"reasoning_tokens":0}},
		"output":[]
	}`), &response))

	_, err := HandleResponsesToAnthropicBeta(&response, "public-model")
	require.Error(t, err)
	assert.Contains(t, err.Error(), `"max_output_tokens"`)
	assert.Contains(t, err.Error(), "zero input/output usage")
	assert.Contains(t, err.Error(), "rejected the request before processing")
}

func TestResponsesToAnthropicIncompleteWithContentOrUsageKeepsMaxTokens(t *testing.T) {
	// Genuine truncation reports usage and/or produced content; only the
	// empty, zero-usage terminal is an upstream rejection.
	cases := map[string]string{
		"produced output": `{
			"id":"resp_text","object":"response","status":"incomplete","model":"provider-model",
			"incomplete_details":{"reason":"max_output_tokens"},
			"usage":{"input_tokens":0,"output_tokens":0,"total_tokens":0,"input_tokens_details":{"cached_tokens":0},"output_tokens_details":{"reasoning_tokens":0}},
			"output":[{"id":"msg_1","type":"message","role":"assistant","status":"incomplete","content":[{"type":"output_text","text":"partial","annotations":[]}]}]
		}`,
		"reported usage": `{
			"id":"resp_usage","object":"response","status":"incomplete","model":"provider-model",
			"incomplete_details":{"reason":"max_output_tokens"},
			"usage":{"input_tokens":0,"output_tokens":7,"total_tokens":7,"input_tokens_details":{"cached_tokens":0},"output_tokens_details":{"reasoning_tokens":0}},
			"output":[]
		}`,
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			var response responses.Response
			require.NoError(t, json.Unmarshal([]byte(raw), &response))
			beta, err := HandleResponsesToAnthropicBeta(&response, "public-model")
			require.NoError(t, err)
			assert.Equal(t, "max_tokens", string(beta.StopReason))
		})
	}
}

func TestChatToAnthropicSyntheticIDsAreUnique(t *testing.T) {
	chat := &openai.ChatCompletion{
		ID: "chatcmpl-source",
		Choices: []openai.ChatCompletionChoice{{
			FinishReason: "stop",
			Message:      openai.ChatCompletionMessage{Role: "assistant", Content: "hello"},
		}},
	}
	first, err := ConvertOpenAIChatToAnthropicV1(chat, "public-model")
	require.NoError(t, err)
	second, err := ConvertOpenAIChatToAnthropicV1(chat, "public-model")
	require.NoError(t, err)
	assert.NotEqual(t, first.ID, second.ID)
}
