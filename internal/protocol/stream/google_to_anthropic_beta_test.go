package stream

import (
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"google.golang.org/genai"
)

// TestHandleGoogleToAnthropicBetaStreamResponse tests Google to Anthropic beta streaming response conversion
func TestHandleGoogleToAnthropicBetaStreamResponse(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("basic streaming with text", func(t *testing.T) {
		stream := func(yield func(*genai.GenerateContentResponse, error) bool) {
			yield(&genai.GenerateContentResponse{
				Candidates: []*genai.Candidate{
					{
						Content: &genai.Content{
							Role: "model",
							Parts: []*genai.Part{
								genai.NewPartFromText("Test"),
							},
						},
					},
				},
			}, nil)
			yield(&genai.GenerateContentResponse{
				Candidates: []*genai.Candidate{
					{
						Content:      &genai.Content{},
						FinishReason: genai.FinishReasonStop,
					},
				},
				UsageMetadata: &genai.GenerateContentResponseUsageMetadata{
					PromptTokenCount:     5,
					CandidatesTokenCount: 3,
				},
			}, nil)
		}

		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("GET", "/", nil)

		usage, err := HandleGoogleToAnthropicBetaStreamResponse(c, stream, "gemini-pro")

		assert.NoError(t, err)
		_ = usage // Ignore usage check for this test
		body := w.Body.String()
		// Beta format uses different event types
		assert.Contains(t, body, "message_start")
		assert.Contains(t, body, "content_block_start")
		assert.Contains(t, body, "content_block_delta")
		assert.Contains(t, body, "message_stop")
		assert.Contains(t, body, "Test")
	})

	t.Run("finish reason mapping for beta", func(t *testing.T) {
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
				stream := func(yield func(*genai.GenerateContentResponse, error) bool) {
					yield(&genai.GenerateContentResponse{
						Candidates: []*genai.Candidate{
							{
								Content:      &genai.Content{},
								FinishReason: tt.finishReason,
							},
						},
					}, nil)
				}

				w := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(w)
				c.Request = httptest.NewRequest("GET", "/", nil)

				_, err := HandleGoogleToAnthropicBetaStreamResponse(c, stream, "gemini-pro")

				assert.NoError(t, err)
				body := w.Body.String()
				assert.Contains(t, body, tt.expected)
			})
		}
	})

	t.Run("multiple tool uses", func(t *testing.T) {
		stream := func(yield func(*genai.GenerateContentResponse, error) bool) {
			yield(&genai.GenerateContentResponse{
				Candidates: []*genai.Candidate{
					{
						Content: &genai.Content{
							Role: "model",
							Parts: []*genai.Part{
								{
									FunctionCall: &genai.FunctionCall{
										ID:   "toolu_1",
										Name: "func1",
										Args: map[string]interface{}{"arg": "1"},
									},
								},
								{
									FunctionCall: &genai.FunctionCall{
										ID:   "toolu_2",
										Name: "func2",
										Args: map[string]interface{}{"arg": "2"},
									},
								},
							},
						},
					},
				},
			}, nil)
			yield(&genai.GenerateContentResponse{
				Candidates: []*genai.Candidate{
					{
						Content:      &genai.Content{},
						FinishReason: genai.FinishReasonStop,
					},
				},
			}, nil)
		}

		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("GET", "/", nil)

		usage, err := HandleGoogleToAnthropicBetaStreamResponse(c, stream, "gemini-pro")

		assert.NoError(t, err)
		_ = usage // Ignore usage check for this test
		body := w.Body.String()
		assert.Contains(t, body, "func1")
		assert.Contains(t, body, "func2")
		assert.Contains(t, body, "toolu_1")
		assert.Contains(t, body, "toolu_2")
	})
}
