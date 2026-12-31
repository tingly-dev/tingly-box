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

	beta := HandleResponsesToAnthropicBeta(&response, "public-model")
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
	responsesBeta := HandleResponsesToAnthropicBeta(&response, "public-model")
	assert.Equal(t, "max_tokens", string(responsesBeta.StopReason))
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

// chatAnthropicContentBlocks marshals a converted response and returns its
// content blocks as generic maps so V1 and Beta can be checked alike.
func chatAnthropicContentBlocks(t *testing.T, resp any) []map[string]any {
	t.Helper()
	raw, err := json.Marshal(resp)
	require.NoError(t, err)
	var wireResp map[string]any
	require.NoError(t, json.Unmarshal(raw, &wireResp))
	rawBlocks, ok := wireResp["content"].([]any)
	require.True(t, ok, "content must be an array, got %T", wireResp["content"])
	blocks := make([]map[string]any, 0, len(rawBlocks))
	for _, rawBlock := range rawBlocks {
		block, ok := rawBlock.(map[string]any)
		require.True(t, ok, "content block must be an object, got %T", rawBlock)
		blocks = append(blocks, block)
	}
	return blocks
}

// TestChatToAnthropicPreservesReasoningSpellings pins #1863: thinking text
// sent as reasoning_content (DeepSeek), reasoning or reasoning_details
// (OpenRouter) must become an Anthropic thinking block in both non-stream
// converters, with the ExtractReasoningText precedence, and none of these
// fields may leak into the converted response.
func TestChatToAnthropicPreservesReasoningSpellings(t *testing.T) {
	cases := []struct {
		name         string
		messageBody  string
		wantThinking string
	}{
		{
			name:         "reasoning_content",
			messageBody:  `"reasoning_content":"deepseek thought"`,
			wantThinking: "deepseek thought",
		},
		{
			name:         "reasoning",
			messageBody:  `"reasoning":"openrouter thought"`,
			wantThinking: "openrouter thought",
		},
		{
			name:         "reasoning_details concatenates text entries",
			messageBody:  `"reasoning_details":[{"type":"reasoning.text","text":"part one "},{"type":"reasoning.summary","summary":"ignored"},{"type":"reasoning.text","text":"part two"}]`,
			wantThinking: "part one part two",
		},
		{
			name:         "precedence reasoning_content over reasoning and reasoning_details",
			messageBody:  `"reasoning_content":"first","reasoning":"second","reasoning_details":[{"type":"reasoning.text","text":"third"}]`,
			wantThinking: "first",
		},
		{
			name:         "precedence reasoning over reasoning_details",
			messageBody:  `"reasoning":"second","reasoning_details":[{"type":"reasoning.text","text":"third"}]`,
			wantThinking: "second",
		},
		{
			name:         "reasoning_details without text entries",
			messageBody:  `"reasoning_details":[{"type":"reasoning.encrypted","data":"opaque"}]`,
			wantThinking: "",
		},
		{
			name:         "no thinking text",
			messageBody:  `"provider_extra":"ignored"`,
			wantThinking: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var chat openai.ChatCompletion
			require.NoError(t, json.Unmarshal([]byte(`{
				"id":"chatcmpl-1",
				"choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"answer",`+tc.messageBody+`}}]
			}`), &chat))

			v1, err := ConvertOpenAIChatToAnthropicV1(&chat, "public-model")
			require.NoError(t, err)
			beta, err := ConvertOpenAIChatToAnthropicBeta(&chat, "public-model")
			require.NoError(t, err)

			for _, variant := range []struct {
				name string
				resp any
			}{{"v1", v1}, {"beta", beta}} {
				blocks := chatAnthropicContentBlocks(t, variant.resp)
				var thinking, text string
				thinkingBlocks := 0
				for _, block := range blocks {
					switch block["type"] {
					case "thinking":
						thinkingBlocks++
						thinking, _ = block["thinking"].(string)
					case "text":
						text, _ = block["text"].(string)
					}
				}
				assert.Equal(t, tc.wantThinking, thinking, variant.name)
				assert.Equal(t, "answer", text, variant.name)
				if tc.wantThinking == "" {
					assert.Zero(t, thinkingBlocks, variant.name+": no thinking block without thinking text")
				} else {
					assert.Equal(t, 1, thinkingBlocks, variant.name+": thinking text must use a single thinking block")
				}

				raw, err := json.Marshal(variant.resp)
				require.NoError(t, err)
				for _, field := range []string{"reasoning_content", "reasoning", "reasoning_details", "provider_extra"} {
					assert.NotContains(t, string(raw), `"`+field+`"`, variant.name+": %s must not leak into the response", field)
				}
			}
		})
	}
}
