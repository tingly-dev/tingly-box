package stream

import (
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"google.golang.org/genai"
)

// TestHandleGoogleToOpenAIStreamResponse tests Google to OpenAI streaming response conversion
func TestHandleGoogleToOpenAIStreamResponse(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("text streaming response", func(t *testing.T) {
		// Create mock Google stream
		stream := func(yield func(*genai.GenerateContentResponse, error) bool) {
			// Initial response with text
			yield(&genai.GenerateContentResponse{
				Candidates: []*genai.Candidate{
					{
						Content: &genai.Content{
							Role: "model",
							Parts: []*genai.Part{
								genai.NewPartFromText("Hello"),
							},
						},
					},
				},
			}, nil)
			// Second chunk
			yield(&genai.GenerateContentResponse{
				Candidates: []*genai.Candidate{
					{
						Content: &genai.Content{
							Role: "model",
							Parts: []*genai.Part{
								genai.NewPartFromText(" world"),
							},
						},
					},
				},
			}, nil)
			// Final chunk with finish reason
			yield(&genai.GenerateContentResponse{
				Candidates: []*genai.Candidate{
					{
						Content: &genai.Content{
							Role: "model",
							Parts: []*genai.Part{
								genai.NewPartFromText("!"),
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
			}, nil)
		}

		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("GET", "/", nil)

		_, err := HandleGoogleToOpenAIStreamResponse(c, stream, "gemini-pro")

		assert.NoError(t, err)
		assert.Equal(t, "text/event-stream", w.Header().Get("Content-Type"))

		// Verify SSE format
		body := w.Body.String()
		assert.Contains(t, body, "data: ")
		assert.Contains(t, body, "Hello")
		assert.Contains(t, body, "world")
		assert.Contains(t, body, "finish_reason")
		assert.Contains(t, body, "[DONE]")
	})

	t.Run("streaming with tool calls", func(t *testing.T) {
		stream := func(yield func(*genai.GenerateContentResponse, error) bool) {
			// Response with function call
			yield(&genai.GenerateContentResponse{
				Candidates: []*genai.Candidate{
					{
						Content: &genai.Content{
							Role: "model",
							Parts: []*genai.Part{
								{
									FunctionCall: &genai.FunctionCall{
										ID:   "call_123",
										Name: "get_weather",
										Args: map[string]interface{}{"city": "NYC"},
									},
								},
							},
						},
					},
				},
			}, nil)
			// Final chunk
			yield(&genai.GenerateContentResponse{
				Candidates: []*genai.Candidate{
					{
						Content: &genai.Content{
							Role:  "model",
							Parts: []*genai.Part{},
						},
						FinishReason: genai.FinishReasonStop,
					},
				},
			}, nil)
		}

		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("GET", "/", nil)

		_, err := HandleGoogleToOpenAIStreamResponse(c, stream, "gemini-pro")

		assert.NoError(t, err)
		body := w.Body.String()
		assert.Contains(t, body, "tool_calls")
		assert.Contains(t, body, "get_weather")
		assert.Contains(t, body, "call_123")
		assert.Contains(t, body, "NYC")
	})

	t.Run("streaming error handling", func(t *testing.T) {
		stream := func(yield func(*genai.GenerateContentResponse, error) bool) {
			yield(&genai.GenerateContentResponse{
				Candidates: []*genai.Candidate{
					{
						Content: &genai.Content{
							Role:  "model",
							Parts: []*genai.Part{},
						},
					},
				},
			}, nil)
			// Simulate error
			yield(nil, assert.AnError)
		}

		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("GET", "/", nil)

		_, err := HandleGoogleToOpenAIStreamResponse(c, stream, "gemini-pro")

		assert.NoError(t, err) // Error is handled internally
	})

	t.Run("max tokens finish reason", func(t *testing.T) {
		stream := func(yield func(*genai.GenerateContentResponse, error) bool) {
			yield(&genai.GenerateContentResponse{
				Candidates: []*genai.Candidate{
					{
						Content: &genai.Content{
							Role:  "model",
							Parts: []*genai.Part{},
						},
						FinishReason: genai.FinishReasonMaxTokens,
					},
				},
			}, nil)
		}

		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("GET", "/", nil)

		_, err := HandleGoogleToOpenAIStreamResponse(c, stream, "gemini-pro")

		assert.NoError(t, err)
		body := w.Body.String()
		assert.Contains(t, body, `"finish_reason":"length"`)
	})

	t.Run("multiple tool calls in single response", func(t *testing.T) {
		stream := func(yield func(*genai.GenerateContentResponse, error) bool) {
			yield(&genai.GenerateContentResponse{
				Candidates: []*genai.Candidate{
					{
						Content: &genai.Content{
							Role: "model",
							Parts: []*genai.Part{
								{
									FunctionCall: &genai.FunctionCall{
										ID:   "call_1",
										Name: "get_weather",
										Args: map[string]interface{}{"city": "NYC"},
									},
								},
								{
									FunctionCall: &genai.FunctionCall{
										ID:   "call_2",
										Name: "get_weather",
										Args: map[string]interface{}{"city": "Tokyo"},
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

		_, err := HandleGoogleToOpenAIStreamResponse(c, stream, "gemini-pro")

		assert.NoError(t, err)
		body := w.Body.String()
		assert.Contains(t, body, "call_1")
		assert.Contains(t, body, "call_2")
		// Should have "tool_calls" as finish reason when there are tool calls
		assert.Contains(t, body, `"finish_reason":"tool_calls"`)
	})
}
