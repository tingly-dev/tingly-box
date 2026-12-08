package stream

import (
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"google.golang.org/genai"
)

// TestHandleGoogleToAnthropicStreamResponse tests Google to Anthropic streaming response conversion
func TestHandleGoogleToAnthropicStreamResponse(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("text streaming response", func(t *testing.T) {
		stream := func(yield func(*genai.GenerateContentResponse, error) bool) {
			// Initial text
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
			// More text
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
			// Final with finish reason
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

		usage, err := HandleGoogleToAnthropicStreamResponse(c, stream, "gemini-pro")

		assert.NoError(t, err)
		_ = usage // Ignore usage check for this test
		assert.Equal(t, "text/event-stream;charset=utf-8", w.Header().Get("Content-Type"))

		body := w.Body.String()
		// Should have Anthropic SSE format (Gin's c.SSEvent uses "event:name" without space after colon)
		assert.Contains(t, body, "event:message_start")
		assert.Contains(t, body, "event:content_block_start")
		assert.Contains(t, body, "event:content_block_delta")
		assert.Contains(t, body, "event:content_block_stop")
		assert.Contains(t, body, "event:message_delta")
		assert.Contains(t, body, "event:message_stop")
		assert.Contains(t, body, "Hello")
		assert.Contains(t, body, "world")
	})

	t.Run("streaming with tool use", func(t *testing.T) {
		stream := func(yield func(*genai.GenerateContentResponse, error) bool) {
			// Tool use
			yield(&genai.GenerateContentResponse{
				Candidates: []*genai.Candidate{
					{
						Content: &genai.Content{
							Role: "model",
							Parts: []*genai.Part{
								{
									FunctionCall: &genai.FunctionCall{
										ID:   "toolu_123",
										Name: "search",
										Args: map[string]interface{}{"query": "test"},
									},
								},
							},
						},
					},
				},
			}, nil)
			// Final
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

		usage, err := HandleGoogleToAnthropicStreamResponse(c, stream, "gemini-pro")

		assert.NoError(t, err)
		_ = usage // Ignore usage check for this test
		body := w.Body.String()
		assert.Contains(t, body, `"type":"tool_use"`)
		assert.Contains(t, body, "toolu_123")
		assert.Contains(t, body, "search")
		assert.Contains(t, body, "test")
	})

	t.Run("streaming error event", func(t *testing.T) {
		stream := func(yield func(*genai.GenerateContentResponse, error) bool) {
			yield(nil, assert.AnError)
		}

		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("GET", "/", nil)

		usage, err := HandleGoogleToAnthropicStreamResponse(c, stream, "gemini-pro")

		assert.Error(t, err)
		assert.Equal(t, 0, usage.InputTokens)
		assert.Equal(t, 0, usage.OutputTokens)
		body := w.Body.String()
		assert.Contains(t, body, "event:error")
		assert.Contains(t, body, "stream_error")
	})

	t.Run("max tokens stop reason", func(t *testing.T) {
		stream := func(yield func(*genai.GenerateContentResponse, error) bool) {
			yield(&genai.GenerateContentResponse{
				Candidates: []*genai.Candidate{
					{
						Content:      &genai.Content{},
						FinishReason: genai.FinishReasonMaxTokens,
					},
				},
			}, nil)
		}

		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("GET", "/", nil)

		usage, err := HandleGoogleToAnthropicStreamResponse(c, stream, "gemini-pro")

		assert.NoError(t, err)
		_ = usage // Ignore usage check for this test
		body := w.Body.String()
		assert.Contains(t, body, `"stop_reason":"max_tokens"`)
	})

	t.Run("text and tool use mixed response", func(t *testing.T) {
		stream := func(yield func(*genai.GenerateContentResponse, error) bool) {
			// First text
			yield(&genai.GenerateContentResponse{
				Candidates: []*genai.Candidate{
					{
						Content: &genai.Content{
							Role: "model",
							Parts: []*genai.Part{
								genai.NewPartFromText("I'll search"),
							},
						},
					},
				},
			}, nil)
			// Tool use
			yield(&genai.GenerateContentResponse{
				Candidates: []*genai.Candidate{
					{
						Content: &genai.Content{
							Role: "model",
							Parts: []*genai.Part{
								{
									FunctionCall: &genai.FunctionCall{
										ID:   "toolu_456",
										Name: "search",
										Args: map[string]interface{}{"q": "test"},
									},
								},
							},
						},
					},
				},
			}, nil)
			// Final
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

		usage, err := HandleGoogleToAnthropicStreamResponse(c, stream, "gemini-pro")

		assert.NoError(t, err)
		_ = usage // Ignore usage check for this test
		body := w.Body.String()
		assert.Contains(t, body, "I'll search")
		assert.Contains(t, body, "tool_use")
		assert.Contains(t, body, "search")
	})
}
