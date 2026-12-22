package nonstream

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/genai"

	"github.com/tingly-dev/tingly-box/internal/protocol/request"
)

// TestConvertGoogleToOpenAIResponseComplex tests complex Google to OpenAI response conversions
func TestConvertGoogleToOpenAIResponseComplex(t *testing.T) {
	t.Run("response with text and multiple function calls", func(t *testing.T) {
		resp := &genai.GenerateContentResponse{
			Candidates: []*genai.Candidate{
				{
					Content: &genai.Content{
						Role: "model",
						Parts: []*genai.Part{
							genai.NewPartFromText("I'll check the weather for both cities."),
							{
								FunctionCall: &genai.FunctionCall{
									ID:   "call_1",
									Name: "get_weather",
									Args: map[string]interface{}{"location": "NYC"},
								},
							},
							{
								FunctionCall: &genai.FunctionCall{
									ID:   "call_2",
									Name: "get_weather",
									Args: map[string]interface{}{"location": "Tokyo"},
								},
							},
						},
					},
					FinishReason: genai.FinishReasonStop,
				},
			},
			UsageMetadata: &genai.GenerateContentResponseUsageMetadata{
				PromptTokenCount:     20,
				CandidatesTokenCount: 30,
				TotalTokenCount:      50,
			},
		}

		result := HandleGoogleToOpenAI(resp, "gemini-pro")

		// Check basic structure
		assert.Equal(t, "gemini-pro", result["model"])
		assert.Equal(t, "chat.completion", result["object"])

		// Check choices
		choices := result["choices"].([]map[string]interface{})
		require.Len(t, choices, 1)

		message := choices[0]["message"].(map[string]interface{})
		assert.Equal(t, "assistant", message["role"])
		assert.Contains(t, message["content"], "check the weather")

		// Check tool calls
		toolCalls, ok := message["tool_calls"].([]map[string]interface{})
		require.True(t, ok)
		assert.Len(t, toolCalls, 2)

		// Verify first tool call
		assert.Equal(t, "call_1", toolCalls[0]["id"])
		fn1 := toolCalls[0]["function"].(map[string]interface{})
		assert.Equal(t, "get_weather", fn1["name"])
		assert.Contains(t, fn1["arguments"], "NYC")

		// Verify second tool call
		assert.Equal(t, "call_2", toolCalls[1]["id"])

		// Check usage
		usage := result["usage"].(map[string]interface{})
		assert.Equal(t, 20, usage["prompt_tokens"])
		assert.Equal(t, 30, usage["completion_tokens"])
		assert.Equal(t, 50, usage["total_tokens"])
	})

	t.Run("function call with complex nested arguments", func(t *testing.T) {
		resp := &genai.GenerateContentResponse{
			Candidates: []*genai.Candidate{
				{
					Content: &genai.Content{
						Role: "model",
						Parts: []*genai.Part{
							{
								FunctionCall: &genai.FunctionCall{
									ID:   "call_complex",
									Name: "process_data",
									Args: map[string]interface{}{
										"query": map[string]interface{}{
											"filters": []interface{}{
												map[string]interface{}{
													"field": "category",
													"value": "tech",
												},
											},
											"limit": 10,
										},
										"options": map[string]interface{}{
											"verbose": true,
											"format":  "json",
										},
									},
								},
							},
						},
					},
					FinishReason: genai.FinishReasonStop,
				},
			},
		}

		result := HandleGoogleToOpenAI(resp, "gemini-pro")

		choices := result["choices"].([]map[string]interface{})
		message := choices[0]["message"].(map[string]interface{})
		toolCalls := message["tool_calls"].([]map[string]interface{})

		require.Len(t, toolCalls, 1)
		fn := toolCalls[0]["function"].(map[string]interface{})

		// Arguments should be JSON string
		argsStr, ok := fn["arguments"].(string)
		require.True(t, ok)

		var args map[string]interface{}
		err := json.Unmarshal([]byte(argsStr), &args)
		require.NoError(t, err)

		// Verify nested structure is preserved
		assert.Contains(t, args, "query")
		assert.Contains(t, args, "options")
	})

	t.Run("max tokens finish reason", func(t *testing.T) {
		resp := &genai.GenerateContentResponse{
			Candidates: []*genai.Candidate{
				{
					Content: &genai.Content{
						Role:  "model",
						Parts: []*genai.Part{genai.NewPartFromText("Partial response...")},
					},
					FinishReason: genai.FinishReasonMaxTokens,
				},
			},
		}

		result := HandleGoogleToOpenAI(resp, "gemini-pro")

		choices := result["choices"].([]map[string]interface{})
		assert.Equal(t, "length", choices[0]["finish_reason"])
	})

	t.Run("safety finish reason", func(t *testing.T) {
		resp := &genai.GenerateContentResponse{
			Candidates: []*genai.Candidate{
				{
					Content: &genai.Content{
						Role:  "model",
						Parts: []*genai.Part{},
					},
					FinishReason: genai.FinishReasonSafety,
				},
			},
		}

		result := HandleGoogleToOpenAI(resp, "gemini-pro")

		choices := result["choices"].([]map[string]interface{})
		assert.Equal(t, "content_filter", choices[0]["finish_reason"])
	})

	t.Run("nil response", func(t *testing.T) {
		result := HandleGoogleToOpenAI(nil, "gemini-pro")
		assert.Nil(t, result)
	})

	t.Run("empty candidates", func(t *testing.T) {
		resp := &genai.GenerateContentResponse{
			Candidates: []*genai.Candidate{},
		}

		result := HandleGoogleToOpenAI(resp, "gemini-pro")

		// Should still return a valid response structure
		assert.NotNil(t, result)
		assert.Equal(t, "gemini-pro", result["model"])
		choices := result["choices"].([]map[string]interface{})
		assert.Len(t, choices, 1)
		assert.Equal(t, "stop", choices[0]["finish_reason"])
	})
}

// TestHandleGoogleToOpenAI tests converting Google response to OpenAI format
func TestHandleGoogleToOpenAI(t *testing.T) {
	t.Run("text only response", func(t *testing.T) {
		resp := &genai.GenerateContentResponse{
			Candidates: []*genai.Candidate{
				{
					Content: &genai.Content{
						Role: "model",
						Parts: []*genai.Part{
							genai.NewPartFromText("Hello!"),
						},
					},
					FinishReason: genai.FinishReasonStop,
				},
			},
			UsageMetadata: &genai.GenerateContentResponseUsageMetadata{
				PromptTokenCount:     10,
				CandidatesTokenCount: 5,
				TotalTokenCount:      15,
			},
		}

		openaiResp := HandleGoogleToOpenAI(resp, "gemini-pro")

		if openaiResp["model"] != "gemini-pro" {
			t.Errorf("expected model 'gemini-pro', got '%v'", openaiResp["model"])
		}
		choices := openaiResp["choices"].([]map[string]interface{})
		if len(choices) != 1 {
			t.Errorf("expected 1 choice, got %d", len(choices))
		}
		if choices[0]["message"].(map[string]interface{})["content"] != "Hello!" {
			t.Errorf("expected content 'Hello!', got '%v'", choices[0]["message"].(map[string]interface{})["content"])
		}
	})

	t.Run("with function call", func(t *testing.T) {
		resp := &genai.GenerateContentResponse{
			Candidates: []*genai.Candidate{
				{
					Content: &genai.Content{
						Role: "model",
						Parts: []*genai.Part{
							{
								FunctionCall: &genai.FunctionCall{
									ID:   "call_123",
									Name: "get_weather",
									Args: map[string]interface{}{"loc": "NYC"},
								},
							},
						},
					},
					FinishReason: genai.FinishReasonStop,
				},
			},
		}

		openaiResp := HandleGoogleToOpenAI(resp, "gemini-pro")

		choices := openaiResp["choices"].([]map[string]interface{})
		toolCalls := choices[0]["message"].(map[string]interface{})["tool_calls"].([]map[string]interface{})
		if len(toolCalls) != 1 {
			t.Errorf("expected 1 tool call, got %d", len(toolCalls))
		}
		if toolCalls[0]["function"].(map[string]interface{})["name"] != "get_weather" {
			t.Errorf("expected function name 'get_weather', got '%v'", toolCalls[0]["function"].(map[string]interface{})["name"])
		}
	})
}

// TestConvertGoogleToolsToOpenAI tests converting Google tools to OpenAI format
func TestConvertGoogleToolsToOpenAI(t *testing.T) {
	t.Run("single tool", func(t *testing.T) {
		funcs := []*genai.FunctionDeclaration{
			{
				Name:        "get_weather",
				Description: "Get weather info",
				Parameters: &genai.Schema{
					Type: "object",
				},
			},
		}

		tools := request.ConvertGoogleToolsToOpenAI(funcs)

		if len(tools) != 1 {
			t.Errorf("expected 1 tool, got %d", len(tools))
		}
	})

	t.Run("nil tools", func(t *testing.T) {
		tools := request.ConvertGoogleToolsToOpenAI(nil)
		if tools != nil {
			t.Errorf("expected nil, got %v", tools)
		}
	})
}
