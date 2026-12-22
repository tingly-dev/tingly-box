package nonstream

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/genai"
)

// TestConvertGoogleToAnthropicBetaResponseComplex tests complex Google to Anthropic beta response conversions
func TestConvertGoogleToAnthropicBetaResponseComplex(t *testing.T) {
	t.Run("complex tool use with text", func(t *testing.T) {
		resp := &genai.GenerateContentResponse{
			Candidates: []*genai.Candidate{
				{
					Content: &genai.Content{
						Role: "model",
						Parts: []*genai.Part{
							genai.NewPartFromText("Processing your request..."),
							{
								FunctionCall: &genai.FunctionCall{
									ID:   "toolu_beta_1",
									Name: "process",
									Args: map[string]interface{}{
										"data": []interface{}{"a", "b", "c"},
										"mode": "batch",
									},
								},
							},
						},
					},
					FinishReason: genai.FinishReasonStop,
				},
			},
			UsageMetadata: &genai.GenerateContentResponseUsageMetadata{
				PromptTokenCount:     10,
				CandidatesTokenCount: 20,
				TotalTokenCount:      30,
			},
		}

		result := HandleGoogleToAnthropicBeta(resp, "gemini-pro")

		// Check basic structure - convert typed fields to strings for comparison
		assert.Equal(t, "assistant", string(result.Role))
		assert.Equal(t, "message", string(result.Type))

		// Should have 2 content blocks
		assert.Len(t, result.Content, 2)

		// First block: text
		assert.Equal(t, "text", result.Content[0].Type)
		assert.Contains(t, result.Content[0].Text, "Processing")

		// Second block: tool_use
		assert.Equal(t, "tool_use", result.Content[1].Type)
		assert.Equal(t, "toolu_beta_1", result.Content[1].ID)
		assert.Equal(t, "process", result.Content[1].Name)

		// Verify arguments
		var args map[string]interface{}
		err := json.Unmarshal([]byte(result.Content[1].Input), &args)
		require.NoError(t, err)
		assert.Equal(t, "batch", args["mode"])
	})

	t.Run("finish reason mapping to beta format", func(t *testing.T) {
		tests := []struct {
			name         string
			finishReason genai.FinishReason
			expected     string
		}{
			{"stop", genai.FinishReasonStop, "end_turn"},
			{"max_tokens", genai.FinishReasonMaxTokens, "max_tokens"},
			{"safety", genai.FinishReasonSafety, "refusal"},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				resp := &genai.GenerateContentResponse{
					Candidates: []*genai.Candidate{
						{
							Content:      &genai.Content{Role: "model", Parts: []*genai.Part{}},
							FinishReason: tt.finishReason,
						},
					},
				}

				result := HandleGoogleToAnthropicBeta(resp, "gemini-pro")
				assert.Equal(t, tt.expected, string(result.StopReason))
			})
		}
	})
}
