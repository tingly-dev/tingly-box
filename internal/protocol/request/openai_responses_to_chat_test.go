package request

import (
	"encoding/json"
	"testing"

	"github.com/openai/openai-go/v4"
	"github.com/openai/openai-go/v4/packages/param"
	"github.com/openai/openai-go/v4/responses"
	"github.com/openai/openai-go/v4/shared"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConvertOpenAIResponsesToChat(t *testing.T) {
	t.Run("string input shorthand", func(t *testing.T) {
		// The Responses API accepts `input` as a plain string (the SDKs'
		// idiomatic form); it must convert to a single user message.
		params := &responses.ResponseNewParams{
			Model: "gpt-4",
			Input: responses.ResponseNewParamsInputUnion{
				OfString: param.NewOpt("Hello, world!"),
			},
		}

		result := ConvertOpenAIResponsesToChat(params, 4096)

		require.Len(t, result.Messages, 1)
		assert.Equal(t, "user", getMessageRole(t, result.Messages[0]))
		assert.Equal(t, "Hello, world!", getMessageContent(t, result.Messages[0]))
	})

	t.Run("simple user message", func(t *testing.T) {
		params := &responses.ResponseNewParams{
			Model: "gpt-4",
			Input: responses.ResponseNewParamsInputUnion{
				OfInputItemList: responses.ResponseInputParam{
					{
						OfMessage: &responses.EasyInputMessageParam{
							Type: responses.EasyInputMessageTypeMessage,
							Role: responses.EasyInputMessageRole("user"),
							Content: responses.EasyInputMessageContentUnionParam{
								OfString: param.NewOpt("Hello, world!"),
							},
						},
					},
				},
			},
			MaxOutputTokens: param.NewOpt(int64(100)),
		}

		result := ConvertOpenAIResponsesToChat(params, 4096)

		assert.Equal(t, openai.ChatModel("gpt-4"), result.Model)
		assert.Equal(t, int64(100), result.MaxTokens.Value)
		assert.Len(t, result.Messages, 1)
		assert.Equal(t, "user", getMessageRole(t, result.Messages[0]))
		assert.Equal(t, "Hello, world!", getMessageContent(t, result.Messages[0]))
	})

	t.Run("system instructions and user message", func(t *testing.T) {
		params := &responses.ResponseNewParams{
			Model:        "gpt-4",
			Instructions: param.NewOpt("You are a helpful assistant."),
			Input: responses.ResponseNewParamsInputUnion{
				OfInputItemList: responses.ResponseInputParam{
					{
						OfMessage: &responses.EasyInputMessageParam{
							Type: responses.EasyInputMessageTypeMessage,
							Role: responses.EasyInputMessageRole("user"),
							Content: responses.EasyInputMessageContentUnionParam{
								OfString: param.NewOpt("What is the capital of France?"),
							},
						},
					},
				},
			},
			MaxOutputTokens: param.NewOpt(int64(200)),
		}

		result := ConvertOpenAIResponsesToChat(params, 4096)

		assert.Len(t, result.Messages, 2)
		assert.Equal(t, "system", getMessageRole(t, result.Messages[0]))
		assert.Equal(t, "You are a helpful assistant.", getMessageContent(t, result.Messages[0]))
		assert.Equal(t, "user", getMessageRole(t, result.Messages[1]))
		assert.Equal(t, "What is the capital of France?", getMessageContent(t, result.Messages[1]))
	})

	t.Run("assistant message with text", func(t *testing.T) {
		params := &responses.ResponseNewParams{
			Model: "gpt-4",
			Input: responses.ResponseNewParamsInputUnion{
				OfInputItemList: responses.ResponseInputParam{
					{
						OfMessage: &responses.EasyInputMessageParam{
							Type: responses.EasyInputMessageTypeMessage,
							Role: responses.EasyInputMessageRole("assistant"),
							Content: responses.EasyInputMessageContentUnionParam{
								OfString: param.NewOpt("The capital of France is Paris."),
							},
						},
					},
				},
			},
		}

		result := ConvertOpenAIResponsesToChat(params, 4096)

		assert.Len(t, result.Messages, 1)
		assert.Equal(t, "assistant", getMessageRole(t, result.Messages[0]))
		assert.Equal(t, "The capital of France is Paris.", getMessageContent(t, result.Messages[0]))
	})

	t.Run("with temperature and top_p", func(t *testing.T) {
		params := &responses.ResponseNewParams{
			Model:           "gpt-4",
			Temperature:     param.NewOpt(0.7),
			TopP:            param.NewOpt(0.9),
			MaxOutputTokens: param.NewOpt(int64(100)),
			Input: responses.ResponseNewParamsInputUnion{
				OfInputItemList: responses.ResponseInputParam{
					{
						OfMessage: &responses.EasyInputMessageParam{
							Type: responses.EasyInputMessageTypeMessage,
							Role: responses.EasyInputMessageRole("user"),
							Content: responses.EasyInputMessageContentUnionParam{
								OfString: param.NewOpt("Hello"),
							},
						},
					},
				},
			},
		}

		result := ConvertOpenAIResponsesToChat(params, 4096)

		assert.InDelta(t, 0.7, result.Temperature.Value, 0.01)
		assert.InDelta(t, 0.9, result.TopP.Value, 0.01)
	})

	t.Run("default max tokens when not set", func(t *testing.T) {
		params := &responses.ResponseNewParams{
			Model: "gpt-4",
			Input: responses.ResponseNewParamsInputUnion{
				OfInputItemList: responses.ResponseInputParam{
					{
						OfMessage: &responses.EasyInputMessageParam{
							Type: responses.EasyInputMessageTypeMessage,
							Role: responses.EasyInputMessageRole("user"),
							Content: responses.EasyInputMessageContentUnionParam{
								OfString: param.NewOpt("Hello"),
							},
						},
					},
				},
			},
		}

		result := ConvertOpenAIResponsesToChat(params, 4096)

		assert.Equal(t, int64(4096), result.MaxTokens.Value)
	})

	t.Run("multi-turn conversation", func(t *testing.T) {
		params := &responses.ResponseNewParams{
			Model:        "gpt-4",
			Instructions: param.NewOpt("You are a helpful assistant."),
			Input: responses.ResponseNewParamsInputUnion{
				OfInputItemList: responses.ResponseInputParam{
					// User message
					{
						OfMessage: &responses.EasyInputMessageParam{
							Type: responses.EasyInputMessageTypeMessage,
							Role: responses.EasyInputMessageRole("user"),
							Content: responses.EasyInputMessageContentUnionParam{
								OfString: param.NewOpt("What's 2+2?"),
							},
						},
					},
					// Assistant message
					{
						OfMessage: &responses.EasyInputMessageParam{
							Type: responses.EasyInputMessageTypeMessage,
							Role: responses.EasyInputMessageRole("assistant"),
							Content: responses.EasyInputMessageContentUnionParam{
								OfString: param.NewOpt("2+2 equals 4."),
							},
						},
					},
					// User follow-up
					{
						OfMessage: &responses.EasyInputMessageParam{
							Type: responses.EasyInputMessageTypeMessage,
							Role: responses.EasyInputMessageRole("user"),
							Content: responses.EasyInputMessageContentUnionParam{
								OfString: param.NewOpt("And what's 3+3?"),
							},
						},
					},
				},
			},
		}

		result := ConvertOpenAIResponsesToChat(params, 4096)

		assert.Len(t, result.Messages, 4) // system + 3 messages
		assert.Equal(t, "system", getMessageRole(t, result.Messages[0]))
		assert.Equal(t, "user", getMessageRole(t, result.Messages[1]))
		assert.Equal(t, "assistant", getMessageRole(t, result.Messages[2]))
		assert.Equal(t, "user", getMessageRole(t, result.Messages[3]))
	})

	t.Run("function call and output", func(t *testing.T) {
		params := &responses.ResponseNewParams{
			Model: "gpt-4",
			Input: responses.ResponseNewParamsInputUnion{
				OfInputItemList: responses.ResponseInputParam{
					// User message
					{
						OfMessage: &responses.EasyInputMessageParam{
							Type: responses.EasyInputMessageTypeMessage,
							Role: responses.EasyInputMessageRole("user"),
							Content: responses.EasyInputMessageContentUnionParam{
								OfString: param.NewOpt("What's the weather in NYC?"),
							},
						},
					},
					// Function call
					{
						OfFunctionCall: &responses.ResponseFunctionToolCallParam{
							CallID:    "call_123",
							Name:      "get_weather",
							Arguments: `{"location":"NYC"}`,
						},
					},
					// Function output
					{
						OfFunctionCallOutput: &responses.ResponseInputItemFunctionCallOutputParam{
							CallID: param.NewOpt("call_123"),
							Output: responses.ResponseInputItemFunctionCallOutputOutputUnionParam{
								OfString: param.NewOpt("Sunny, 22°C"),
							},
							Status: "completed",
						},
					},
				},
			},
		}

		result := ConvertOpenAIResponsesToChat(params, 4096)

		assert.Len(t, result.Messages, 3)

		// First message: user
		assert.Equal(t, "user", getMessageRole(t, result.Messages[0]))

		// Second message: assistant with tool_calls
		assert.Equal(t, "assistant", getMessageRole(t, result.Messages[1]))
		toolCalls := getToolCalls(t, result.Messages[1])
		require.Len(t, toolCalls, 1)
		assert.Equal(t, "call_123", toolCalls[0]["id"])
		assert.Equal(t, "get_weather", toolCalls[0]["function"].(map[string]interface{})["name"])

		// Third message: tool result
		assert.Equal(t, "tool", getMessageRole(t, result.Messages[2]))
		assert.Equal(t, "call_123", getToolCallID(t, result.Messages[2]))
	})

	t.Run("with tools", func(t *testing.T) {
		params := &responses.ResponseNewParams{
			Model: "gpt-4",
			Input: responses.ResponseNewParamsInputUnion{
				OfInputItemList: responses.ResponseInputParam{
					{
						OfMessage: &responses.EasyInputMessageParam{
							Type: responses.EasyInputMessageTypeMessage,
							Role: responses.EasyInputMessageRole("user"),
							Content: responses.EasyInputMessageContentUnionParam{
								OfString: param.NewOpt("Hello"),
							},
						},
					},
				},
			},
			Tools: []responses.ToolUnionParam{
				{
					OfFunction: &responses.FunctionToolParam{
						Type:        "function",
						Name:        "get_weather",
						Description: param.NewOpt("Get the current weather"),
						Parameters: map[string]interface{}{
							"type": "object",
							"properties": map[string]interface{}{
								"location": map[string]interface{}{
									"type":        "string",
									"description": "The location",
								},
							},
							"required": []string{"location"},
						},
					},
				},
			},
		}

		result := ConvertOpenAIResponsesToChat(params, 4096)

		require.Len(t, result.Tools, 1)
		tool := result.Tools[0].GetFunction()
		require.NotNil(t, tool)
		assert.Equal(t, "get_weather", tool.Name)
		assert.Equal(t, "Get the current weather", tool.Description.Value)
	})

	t.Run("with tool choice auto", func(t *testing.T) {
		params := &responses.ResponseNewParams{
			Model: "gpt-4",
			Input: responses.ResponseNewParamsInputUnion{
				OfInputItemList: responses.ResponseInputParam{
					{
						OfMessage: &responses.EasyInputMessageParam{
							Type: responses.EasyInputMessageTypeMessage,
							Role: responses.EasyInputMessageRole("user"),
							Content: responses.EasyInputMessageContentUnionParam{
								OfString: param.NewOpt("Hello"),
							},
						},
					},
				},
			},
			ToolChoice: responses.ResponseNewParamsToolChoiceUnion{
				OfToolChoiceMode: param.NewOpt(responses.ToolChoiceOptions("auto")),
			},
		}

		result := ConvertOpenAIResponsesToChat(params, 4096)

		assert.Equal(t, "auto", result.ToolChoice.OfAuto.Value)
	})

	t.Run("with tool choice specific function", func(t *testing.T) {
		params := &responses.ResponseNewParams{
			Model: "gpt-4",
			Input: responses.ResponseNewParamsInputUnion{
				OfInputItemList: responses.ResponseInputParam{
					{
						OfMessage: &responses.EasyInputMessageParam{
							Type: responses.EasyInputMessageTypeMessage,
							Role: responses.EasyInputMessageRole("user"),
							Content: responses.EasyInputMessageContentUnionParam{
								OfString: param.NewOpt("Hello"),
							},
						},
					},
				},
			},
			ToolChoice: responses.ResponseNewParamsToolChoiceUnion{
				OfFunctionTool: &responses.ToolChoiceFunctionParam{
					Name: "get_weather",
				},
			},
		}

		result := ConvertOpenAIResponsesToChat(params, 4096)

		assert.NotNil(t, result.ToolChoice.OfFunctionToolChoice)
		assert.Equal(t, "get_weather", result.ToolChoice.OfFunctionToolChoice.Function.Name)
	})
}

func TestConvertResponsesInputToMessages(t *testing.T) {
	t.Run("empty input", func(t *testing.T) {
		messages := ConvertResponsesInputToMessages(responses.ResponseInputParam{})
		assert.Nil(t, messages)
	})

	t.Run("content array with multiple text items", func(t *testing.T) {
		input := responses.ResponseInputParam{
			{
				OfMessage: &responses.EasyInputMessageParam{
					Type: responses.EasyInputMessageTypeMessage,
					Role: responses.EasyInputMessageRole("user"),
					Content: responses.EasyInputMessageContentUnionParam{
						OfInputItemContentList: responses.ResponseInputMessageContentListParam{
							{
								OfInputText: &responses.ResponseInputTextParam{
									Type: "input_text",
									Text: "Hello, ",
								},
							},
							{
								OfInputText: &responses.ResponseInputTextParam{
									Type: "input_text",
									Text: "world!",
								},
							},
						},
					},
				},
			},
		}

		messages := ConvertResponsesInputToMessages(input)

		require.Len(t, messages, 1)
		assert.Equal(t, "user", getMessageRole(t, messages[0]))
		assert.Equal(t, "Hello, world!", getMessageContent(t, messages[0]))
	})

	t.Run("cached developer content preserves role", func(t *testing.T) {
		input := responses.ResponseInputParam{
			{
				OfMessage: &responses.EasyInputMessageParam{
					Type: responses.EasyInputMessageTypeMessage,
					Role: responses.EasyInputMessageRole("developer"),
					Content: responses.EasyInputMessageContentUnionParam{
						OfInputItemContentList: responses.ResponseInputMessageContentListParam{
							{
								OfInputText: &responses.ResponseInputTextParam{
									Text:                  "developer instruction",
									PromptCacheBreakpoint: responses.NewResponseInputTextPromptCacheBreakpointParam(),
								},
							},
						},
					},
				},
			},
		}

		messages := ConvertResponsesInputToMessages(input)

		require.Len(t, messages, 1)
		require.NotNil(t, messages[0].OfDeveloper)
		require.Len(t, messages[0].OfDeveloper.Content.OfArrayOfContentParts, 1)
		part := messages[0].OfDeveloper.Content.OfArrayOfContentParts[0]
		require.Equal(t, "developer instruction", part.Text)
		require.False(t, param.IsOmitted(part.PromptCacheBreakpoint))
	})
}

// TestConvertResponsesInputToMessages_ToolCallSequencing covers the
// DeepSeek/OpenAI chat invariant: every assistant tool_calls message is
// immediately followed by one tool message per call. Codex replays history that violates this
// (interrupted tool calls, outputs separated from their calls), which used to
// surface as "An assistant message with 'tool_calls' must be followed by tool
// messages responding to each 'tool_call_id'".
func TestConvertResponsesInputToMessages_ToolCallSequencing(t *testing.T) {
	userMsg := func(text string) responses.ResponseInputItemUnionParam {
		return responses.ResponseInputItemUnionParam{
			OfMessage: &responses.EasyInputMessageParam{
				Type:    responses.EasyInputMessageTypeMessage,
				Role:    responses.EasyInputMessageRole("user"),
				Content: responses.EasyInputMessageContentUnionParam{OfString: param.NewOpt(text)},
			},
		}
	}
	fnCall := func(id, name string) responses.ResponseInputItemUnionParam {
		return responses.ResponseInputItemUnionParam{
			OfFunctionCall: &responses.ResponseFunctionToolCallParam{CallID: id, Name: name, Arguments: "{}"},
		}
	}
	fnOutput := func(id, out string) responses.ResponseInputItemUnionParam {
		return responses.ResponseInputItemUnionParam{
			OfFunctionCallOutput: &responses.ResponseInputItemFunctionCallOutputParam{
				CallID: param.NewOpt(id),
				Output: responses.ResponseInputItemFunctionCallOutputOutputUnionParam{OfString: param.NewOpt(out)},
			},
		}
	}
	roles := func(msgs []openai.ChatCompletionMessageParamUnion) []string {
		out := make([]string, 0, len(msgs))
		for _, m := range msgs {
			out = append(out, getMessageRole(t, m))
		}
		return out
	}

	t.Run("interrupted call gets a placeholder tool message before the next user turn", func(t *testing.T) {
		messages := ConvertResponsesInputToMessages(responses.ResponseInputParam{
			userMsg("run it"),
			fnCall("call_1", "shell"),
			userMsg("stop, do something else"),
		})

		require.Equal(t, []string{"user", "assistant", "tool", "user"}, roles(messages))
		require.Len(t, getToolCalls(t, messages[1]), 1)
		assert.Equal(t, "call_1", getToolCallID(t, messages[2]))
		assert.Equal(t, missingToolOutputPlaceholder, getMessageContent(t, messages[2]))
	})

	t.Run("trailing call without output is still answered", func(t *testing.T) {
		messages := ConvertResponsesInputToMessages(responses.ResponseInputParam{
			userMsg("run it"),
			fnCall("call_1", "shell"),
		})

		require.Equal(t, []string{"user", "assistant", "tool"}, roles(messages))
		assert.Equal(t, "call_1", getToolCallID(t, messages[2]))
	})

	t.Run("output separated from its call is re-attached", func(t *testing.T) {
		messages := ConvertResponsesInputToMessages(responses.ResponseInputParam{
			userMsg("run it"),
			fnCall("call_1", "shell"),
			userMsg("interjection"),
			fnOutput("call_1", "done"),
			userMsg("next"),
		})

		require.Equal(t, []string{"user", "assistant", "tool", "user", "user"}, roles(messages))
		assert.Equal(t, "call_1", getToolCallID(t, messages[2]))
		assert.Equal(t, "done", getMessageContent(t, messages[2]))
	})

	t.Run("parallel calls flush as one assistant message with all outputs in order", func(t *testing.T) {
		messages := ConvertResponsesInputToMessages(responses.ResponseInputParam{
			userMsg("run both"),
			fnCall("call_a", "shell"),
			fnCall("call_b", "shell"),
			fnOutput("call_b", "b-out"),
			fnOutput("call_a", "a-out"),
		})

		require.Equal(t, []string{"user", "assistant", "tool", "tool"}, roles(messages))
		require.Len(t, getToolCalls(t, messages[1]), 2)
		assert.Equal(t, "call_a", getToolCallID(t, messages[2]))
		assert.Equal(t, "a-out", getMessageContent(t, messages[2]))
		assert.Equal(t, "call_b", getToolCallID(t, messages[3]))
		assert.Equal(t, "b-out", getMessageContent(t, messages[3]))
	})

	t.Run("parallel calls interrupted after the first output are all answered", func(t *testing.T) {
		// Codex ran two parallel tool calls, only the first finished before the
		// user interrupted and sent a new prompt. Previously this produced
		// assistant(a,b) followed by a single tool message, which DeepSeek
		// rejects as "insufficient tool messages following tool_calls message".
		messages := ConvertResponsesInputToMessages(responses.ResponseInputParam{
			userMsg("run both"),
			fnCall("call_a", "shell"),
			fnCall("call_b", "shell"),
			fnOutput("call_a", "a-out"),
			userMsg("stop"),
		})

		require.Equal(t, []string{"user", "assistant", "tool", "tool", "user"}, roles(messages))
		require.Len(t, getToolCalls(t, messages[1]), 2)
		assert.Equal(t, "call_a", getToolCallID(t, messages[2]))
		assert.Equal(t, "a-out", getMessageContent(t, messages[2]))
		assert.Equal(t, "call_b", getToolCallID(t, messages[3]))
		assert.Equal(t, missingToolOutputPlaceholder, getMessageContent(t, messages[3]))
	})

	t.Run("output without a preceding call becomes a user message", func(t *testing.T) {
		// A bare tool message is rejected by DeepSeek/OpenAI ("Messages with
		// role 'tool' must be a response to a preceding message with
		// 'tool_calls'"); plain user text carries no such constraint.
		messages := ConvertResponsesInputToMessages(responses.ResponseInputParam{
			userMsg("hi"),
			fnOutput("call_ghost", "stale"),
			userMsg("again"),
		})

		require.Equal(t, []string{"user", "user", "user"}, roles(messages))
		assert.Equal(t, "[tool output: call_ghost]\nstale", getMessageContent(t, messages[1]))
	})
}

func TestConvertResponsesToolsToChatTools(t *testing.T) {
	t.Run("empty tools", func(t *testing.T) {
		tools := ConvertResponsesToolsToChatTools([]responses.ToolUnionParam{})
		assert.Nil(t, tools)
	})

	t.Run("function tool without parameters", func(t *testing.T) {
		tools := ConvertResponsesToolsToChatTools([]responses.ToolUnionParam{
			{
				OfFunction: &responses.FunctionToolParam{
					Type:        "function",
					Name:        "simple_tool",
					Description: param.NewOpt("A simple tool"),
				},
			},
		})

		require.Len(t, tools, 1)
		tool := tools[0].GetFunction()
		require.NotNil(t, tool)
		assert.Equal(t, "simple_tool", tool.Name)
		assert.NotNil(t, tool.Parameters)
	})
}

func TestConvertResponsesToolChoiceToChat(t *testing.T) {
	t.Run("auto mode", func(t *testing.T) {
		choice := responses.ResponseNewParamsToolChoiceUnion{
			OfToolChoiceMode: param.NewOpt(responses.ToolChoiceOptions("auto")),
		}

		result := ConvertResponsesToolChoiceToChat(choice)
		assert.Equal(t, "auto", result.OfAuto.Value)
	})

	t.Run("required mode", func(t *testing.T) {
		choice := responses.ResponseNewParamsToolChoiceUnion{
			OfToolChoiceMode: param.NewOpt(responses.ToolChoiceOptions("required")),
		}

		result := ConvertResponsesToolChoiceToChat(choice)
		assert.Equal(t, "required", result.OfAuto.Value)
	})

	t.Run("specific function", func(t *testing.T) {
		choice := responses.ResponseNewParamsToolChoiceUnion{
			OfFunctionTool: &responses.ToolChoiceFunctionParam{
				Name: "get_weather",
			},
		}

		result := ConvertResponsesToolChoiceToChat(choice)
		assert.NotNil(t, result.OfFunctionToolChoice)
		assert.Equal(t, "get_weather", result.OfFunctionToolChoice.Function.Name)
	})
}

// Helper functions to extract message properties

func getMessageRole(t *testing.T, msg openai.ChatCompletionMessageParamUnion) string {
	t.Helper()
	raw, _ := json.Marshal(msg)
	var m map[string]interface{}
	require.NoError(t, json.Unmarshal(raw, &m))
	role, _ := m["role"].(string)
	return role
}

func getMessageContent(t *testing.T, msg openai.ChatCompletionMessageParamUnion) string {
	t.Helper()
	raw, _ := json.Marshal(msg)
	var m map[string]interface{}
	require.NoError(t, json.Unmarshal(raw, &m))
	content, _ := m["content"].(string)
	return content
}

func getToolCalls(t *testing.T, msg openai.ChatCompletionMessageParamUnion) []map[string]interface{} {
	t.Helper()
	raw, _ := json.Marshal(msg)
	var m map[string]interface{}
	require.NoError(t, json.Unmarshal(raw, &m))
	toolCalls, _ := m["tool_calls"].([]interface{})
	result := make([]map[string]interface{}, 0, len(toolCalls))
	for _, tc := range toolCalls {
		if tcMap, ok := tc.(map[string]interface{}); ok {
			result = append(result, tcMap)
		}
	}
	return result
}

func getToolCallID(t *testing.T, msg openai.ChatCompletionMessageParamUnion) string {
	t.Helper()
	raw, _ := json.Marshal(msg)
	var m map[string]interface{}
	require.NoError(t, json.Unmarshal(raw, &m))
	id, _ := m["tool_call_id"].(string)
	return id
}

// TestConvertOpenAIResponsesToChat_ReasoningEffort pins that reasoning.effort
// reaches Chat's reasoning_effort and marks thinking on in the config the
// vendor transforms read (#1897).
func TestConvertOpenAIResponsesToChat_ReasoningEffort(t *testing.T) {
	for _, tc := range []struct {
		effort       shared.ReasoningEffort
		wantThinking bool
	}{
		{"", false},
		{shared.ReasoningEffortNone, false},
		{shared.ReasoningEffortMinimal, true},
		{shared.ReasoningEffortMedium, true},
		{shared.ReasoningEffortXhigh, true},
	} {
		t.Run(string(tc.effort), func(t *testing.T) {
			params := &responses.ResponseNewParams{
				Model:     "gpt-5",
				Reasoning: shared.ReasoningParam{Effort: tc.effort},
			}
			chat := ConvertOpenAIResponsesToChat(params, 0)
			assert.Equal(t, tc.effort, chat.ReasoningEffort)

			config := OpenAIConfigFromResponses(params)
			assert.Equal(t, tc.wantThinking, config.HasThinking)
			if tc.wantThinking {
				// The config carries the protocol's own effort type, while
				// tc.effort is the SDK's enum; compare the effort strings.
				assert.Equal(t, string(tc.effort), string(config.ReasoningEffort))
			}
		})
	}
}

// Codex sends MCP tools as `namespace` tools and replays their calls with a
// `namespace` field. A Chat upstream knows neither, so both must be flattened.
const codexNamespaceRequest = `{
  "model": "gpt-5",
  "input": [
    {"type":"message","role":"user","content":"list my linear issues"},
    {"type":"function_call","call_id":"call_1","namespace":"mcp__linear__","name":"list_issues","arguments":"{}"},
    {"type":"function_call_output","call_id":"call_1","output":"[]"}
  ],
  "tools": [
    {"type":"function","name":"shell","parameters":{"type":"object","properties":{}}},
    {"type":"namespace","name":"mcp__linear__","description":"Linear MCP","tools":[
      {"type":"function","name":"list_issues","description":"List issues","parameters":{"type":"object","properties":{}}},
      {"type":"function","name":"get_issue","parameters":{"type":"object","properties":{}}}
    ]}
  ]
}`

func TestConvertOpenAIResponsesToChat_NamespaceTools(t *testing.T) {
	var params responses.ResponseNewParams
	require.NoError(t, json.Unmarshal([]byte(codexNamespaceRequest), &params))

	chat := ConvertOpenAIResponsesToChat(&params, 4096)

	var tools []string
	for _, tool := range chat.Tools {
		tools = append(tools, tool.OfFunction.Function.Name)
	}
	assert.Equal(t, []string{"shell", "mcp__linear__list_issues", "mcp__linear__get_issue"}, tools)

	// The replayed call must carry the same flat name the model was offered.
	var calledAs string
	for _, msg := range chat.Messages {
		if msg.OfAssistant != nil && len(msg.OfAssistant.ToolCalls) > 0 {
			calledAs = msg.OfAssistant.ToolCalls[0].OfFunction.Function.Name
		}
	}
	assert.Equal(t, "mcp__linear__list_issues", calledAs)
}

// A namespace member must come out of both converters exactly as a plain
// function with the same definition does, and plain functions must not change.
func TestResponsesNamespaceMemberConvertsLikeAPlainFunction(t *testing.T) {
	const schema = `{"type":"object","properties":{"id":{"type":"string"}},"required":["id"],"additionalProperties":false}`
	var plain, namespaced responses.ResponseNewParams
	require.NoError(t, json.Unmarshal([]byte(`{"model":"m","input":"hi","tools":[
	  {"type":"function","name":"mcp__crm__find","description":"Find a customer","parameters":`+schema+`},
	  {"type":"function","name":"mcp__crm__ping"}]}`), &plain))
	require.NoError(t, json.Unmarshal([]byte(`{"model":"m","input":"hi","tools":[{"type":"namespace","name":"mcp__crm__","description":"CRM","tools":[
	  {"type":"function","name":"find","description":"Find a customer","parameters":`+schema+`},
	  {"type":"function","name":"ping"}]}]}`), &namespaced))

	wantChat, _ := json.Marshal(ConvertOpenAIResponsesToChat(&plain, 4096).Tools)
	gotChat, _ := json.Marshal(ConvertOpenAIResponsesToChat(&namespaced, 4096).Tools)
	assert.JSONEq(t, string(wantChat), string(gotChat))
	assert.Contains(t, string(gotChat), `"required":["id"]`)
	assert.Contains(t, string(gotChat), `"additionalProperties":false`)

	wantAnthropic, _ := json.Marshal(ConvertOpenAIResponsesToAnthropicBetaRequest(plain, 4096).Tools)
	gotAnthropic, _ := json.Marshal(ConvertOpenAIResponsesToAnthropicBetaRequest(namespaced, 4096).Tools)
	assert.JSONEq(t, string(wantAnthropic), string(gotAnthropic))
}

// strict is not forwarded to a Chat upstream (the converter never set it); a
// namespace member must behave exactly like a plain function here, so moving
// a tool into a namespace never changes whether strict reaches the upstream.
func TestResponsesStrictBehavesTheSameInANamespace(t *testing.T) {
	var plain, namespaced responses.ResponseNewParams
	require.NoError(t, json.Unmarshal([]byte(`{"model":"m","input":"hi","tools":[
	  {"type":"function","name":"mcp__crm__find","strict":true,"parameters":{"type":"object"}}]}`), &plain))
	require.NoError(t, json.Unmarshal([]byte(`{"model":"m","input":"hi","tools":[{"type":"namespace","name":"mcp__crm__","description":"CRM","tools":[
	  {"type":"function","name":"find","strict":true,"parameters":{"type":"object"}}]}]}`), &namespaced))

	want, _ := json.Marshal(ConvertOpenAIResponsesToChat(&plain, 4096).Tools)
	got, _ := json.Marshal(ConvertOpenAIResponsesToChat(&namespaced, 4096).Tools)
	assert.JSONEq(t, string(want), string(got))
}
