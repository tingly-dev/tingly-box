package nonstream

import (
	"encoding/json"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/genai"

	"github.com/tingly-dev/tingly-box/internal/protocol/request"
)

// TestConvertGoogleToAnthropicResponseComplex tests complex Google to Anthropic response conversions
func TestConvertGoogleToAnthropicResponseComplex(t *testing.T) {
	t.Run("response with text and tool use", func(t *testing.T) {
		resp := &genai.GenerateContentResponse{
			Candidates: []*genai.Candidate{
				{
					Content: &genai.Content{
						Role: "model",
						Parts: []*genai.Part{
							genai.NewPartFromText("I'll search for that."),
							{
								FunctionCall: &genai.FunctionCall{
									ID:   "toolu_123",
									Name: "search",
									Args: map[string]interface{}{
										"query": "latest AI news",
										"limit": 5,
									},
								},
							},
						},
					},
					FinishReason: genai.FinishReasonStop,
				},
			},
			UsageMetadata: &genai.GenerateContentResponseUsageMetadata{
				PromptTokenCount:     15,
				CandidatesTokenCount: 25,
				TotalTokenCount:      40,
			},
		}

		result := HandleGoogleToAnthropic(resp, "gemini-pro")

		// Check basic structure - convert typed fields to strings for comparison
		assert.Equal(t, "assistant", string(result.Role))
		assert.Equal(t, "message", string(result.Type))
		assert.Equal(t, "gemini-pro", string(result.Model))

		// Should have 2 content blocks: text and tool_use
		assert.Len(t, result.Content, 2)

		// First block: text
		assert.Equal(t, "text", result.Content[0].Type)
		assert.Contains(t, result.Content[0].Text, "search for that")

		// Second block: tool_use
		assert.Equal(t, "tool_use", result.Content[1].Type)
		assert.Equal(t, "toolu_123", result.Content[1].ID)
		assert.Equal(t, "search", result.Content[1].Name)

		// Verify tool arguments
		var args map[string]interface{}
		err := json.Unmarshal(result.Content[1].Input, &args)
		require.NoError(t, err)
		assert.Equal(t, "latest AI news", args["query"])
		assert.Equal(t, float64(5), args["limit"])

		// Check stop reason - convert to string for comparison
		assert.Equal(t, "end_turn", string(result.StopReason))

		// Check usage
		assert.Equal(t, int64(15), result.Usage.InputTokens)
		assert.Equal(t, int64(25), result.Usage.OutputTokens)
	})

	t.Run("multiple tool uses in single response", func(t *testing.T) {
		resp := &genai.GenerateContentResponse{
			Candidates: []*genai.Candidate{
				{
					Content: &genai.Content{
						Role: "model",
						Parts: []*genai.Part{
							{
								FunctionCall: &genai.FunctionCall{
									ID:   "toolu_1",
									Name: "get_weather",
									Args: map[string]interface{}{"city": "NYC"},
								},
							},
							{
								FunctionCall: &genai.FunctionCall{
									ID:   "toolu_2",
									Name: "get_weather",
									Args: map[string]interface{}{"city": "Tokyo"},
								},
							},
							{
								FunctionCall: &genai.FunctionCall{
									ID:   "toolu_3",
									Name: "get_weather",
									Args: map[string]interface{}{"city": "London"},
								},
							},
						},
					},
					FinishReason: genai.FinishReasonStop,
				},
			},
		}

		result := HandleGoogleToAnthropic(resp, "gemini-pro")

		assert.Len(t, result.Content, 3)

		// Verify all tool uses
		for i, block := range result.Content {
			assert.Equal(t, "tool_use", block.Type)
			assert.Equal(t, "get_weather", block.Name)
			assert.Equal(t, []string{"toolu_1", "toolu_2", "toolu_3"}[i], block.ID)
		}
	})

	t.Run("max tokens stop reason", func(t *testing.T) {
		resp := &genai.GenerateContentResponse{
			Candidates: []*genai.Candidate{
				{
					Content: &genai.Content{
						Role:  "model",
						Parts: []*genai.Part{genai.NewPartFromText("...")},
					},
					FinishReason: genai.FinishReasonMaxTokens,
				},
			},
		}

		result := HandleGoogleToAnthropic(resp, "gemini-pro")
		assert.Equal(t, "max_tokens", string(result.StopReason))
	})

	t.Run("safety stop reason", func(t *testing.T) {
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

		result := HandleGoogleToAnthropic(resp, "gemini-pro")
		assert.Equal(t, "content_filter", string(result.StopReason))
	})

	t.Run("complex nested tool arguments", func(t *testing.T) {
		resp := &genai.GenerateContentResponse{
			Candidates: []*genai.Candidate{
				{
					Content: &genai.Content{
						Role: "model",
						Parts: []*genai.Part{
							{
								FunctionCall: &genai.FunctionCall{
									ID:   "toolu_complex",
									Name: "complex_query",
									Args: map[string]interface{}{
										"filters": []interface{}{
											map[string]interface{}{
												"field":    "status",
												"operator": "=",
												"value":    "active",
											},
										},
										"sort": []interface{}{
											map[string]interface{}{
												"field":     "created",
												"direction": "desc",
											},
										},
										"pagination": map[string]interface{}{
											"page": 1,
											"size": 20,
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

		result := HandleGoogleToAnthropic(resp, "gemini-pro")

		require.Len(t, result.Content, 1)
		block := result.Content[0]

		assert.Equal(t, "tool_use", block.Type)
		assert.Equal(t, "complex_query", block.Name)

		var args map[string]interface{}
		err := json.Unmarshal(block.Input, &args)
		require.NoError(t, err)

		// Verify complex nested structure
		assert.Contains(t, args, "filters")
		assert.Contains(t, args, "sort")
		assert.Contains(t, args, "pagination")

		filters, ok := args["filters"].([]interface{})
		require.True(t, ok)
		require.Len(t, filters, 1)
	})

	t.Run("nil response", func(t *testing.T) {
		result := HandleGoogleToAnthropic(nil, "gemini-pro")
		assert.Equal(t, &anthropic.BetaMessage{}, result)
	})
}

// TestHandleGoogleToAnthropic tests converting Google response to Anthropic format
func TestHandleGoogleToAnthropic(t *testing.T) {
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
			},
		}

		anthropicResp := HandleGoogleToAnthropic(resp, "gemini-pro")

		if anthropicResp.Role != "assistant" {
			t.Errorf("expected role 'assistant', got '%s'", anthropicResp.Role)
		}
		if len(anthropicResp.Content) != 1 {
			t.Errorf("expected 1 content block, got %d", len(anthropicResp.Content))
		}
		if anthropicResp.Content[0].Type != "text" {
			t.Errorf("expected type 'text', got '%s'", anthropicResp.Content[0].Type)
		}
		if anthropicResp.Content[0].Text != "Hello!" {
			t.Errorf("expected text 'Hello!', got '%s'", anthropicResp.Content[0].Text)
		}
		if anthropicResp.StopReason != "end_turn" {
			t.Errorf("expected stop reason 'end_turn', got '%s'", anthropicResp.StopReason)
		}
	})

	t.Run("maps cached content to cache_read_input_tokens", func(t *testing.T) {
		resp := &genai.GenerateContentResponse{
			Candidates: []*genai.Candidate{
				{
					Content:      &genai.Content{Role: "model", Parts: []*genai.Part{genai.NewPartFromText("hi")}},
					FinishReason: genai.FinishReasonStop,
				},
			},
			UsageMetadata: &genai.GenerateContentResponseUsageMetadata{
				PromptTokenCount:        30,
				CandidatesTokenCount:    5,
				CachedContentTokenCount: 12,
			},
		}

		anthropicResp := HandleGoogleToAnthropic(resp, "gemini-pro")

		// Gemini cached-content tokens must surface as Anthropic cache-read in the
		// client-facing response body, not be dropped to 0.
		if anthropicResp.Usage.CacheReadInputTokens != 12 {
			t.Errorf("expected cache_read_input_tokens 12, got %d", anthropicResp.Usage.CacheReadInputTokens)
		}
		// Gemini's prompt count (30) includes the 12 cached tokens; Anthropic's
		// input_tokens does not.
		if anthropicResp.Usage.InputTokens != 18 {
			t.Errorf("expected input_tokens 18, got %d", anthropicResp.Usage.InputTokens)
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

		anthropicResp := HandleGoogleToAnthropic(resp, "gemini-pro")

		if len(anthropicResp.Content) != 1 {
			t.Errorf("expected 1 content block, got %d", len(anthropicResp.Content))
		}
		if anthropicResp.Content[0].Type != "tool_use" {
			t.Errorf("expected type 'tool_use', got '%s'", anthropicResp.Content[0].Type)
		}
		if anthropicResp.Content[0].Name != "get_weather" {
			t.Errorf("expected name 'get_weather', got '%s'", anthropicResp.Content[0].Name)
		}
	})
}

// TestConvertGoogleToolsToAnthropic tests converting Google tools to Anthropic format
func TestConvertGoogleToolsToAnthropic(t *testing.T) {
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

		tools := request.ConvertGoogleToolsToAnthropic(funcs)

		if len(tools) != 1 {
			t.Errorf("expected 1 tool, got %d", len(tools))
		}
	})

	t.Run("nil tools", func(t *testing.T) {
		tools := request.ConvertGoogleToolsToAnthropic(nil)
		if tools != nil {
			t.Errorf("expected nil, got %v", tools)
		}
	})
}
