package stream

import (
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"google.golang.org/genai"
)

// TestStreamChunkFormatValidation validates SSE chunk format
func TestStreamChunkFormatValidation(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("OpenAI SSE format validation", func(t *testing.T) {
		stream := func(yield func(*genai.GenerateContentResponse, error) bool) {
			yield(&genai.GenerateContentResponse{
				Candidates: []*genai.Candidate{
					{
						Content: &genai.Content{
							Role: "model",
							Parts: []*genai.Part{
								genai.NewPartFromText("Hi"),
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

		_, _ = HandleGoogleToOpenAIStreamResponse(c, stream, "gemini-pro")

		body := w.Body.String()
		// Check SSE format
		assert.Contains(t, body, "data: {")
		assert.Contains(t, body, "\n\n")
		// Check required fields
		assert.Contains(t, body, `"id"`)
		assert.Contains(t, body, `"object":"chat.completion.chunk"`)
		assert.Contains(t, body, `"model":"gemini-pro"`)
		assert.Contains(t, body, `"created"`)
	})

	t.Run("Anthropic SSE format validation", func(t *testing.T) {
		stream := func(yield func(*genai.GenerateContentResponse, error) bool) {
			yield(&genai.GenerateContentResponse{
				Candidates: []*genai.Candidate{
					{
						Content: &genai.Content{
							Role: "model",
							Parts: []*genai.Part{
								genai.NewPartFromText("Hi"),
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

		HandleGoogleToAnthropicStreamResponse(c, stream, "gemini-pro")

		body := w.Body.String()
		// Check Anthropic SSE format (Gin's c.SSEvent uses "event:" and "data:" without space after colon)
		assert.Contains(t, body, "event:")
		assert.Contains(t, body, "data:")
		assert.Contains(t, body, "\n\n")
		// Check message structure
		assert.Contains(t, body, `"type":"message"`)
		assert.Contains(t, body, `"role":"assistant"`)
		assert.Contains(t, body, `"stop_reason"`)
	})
}

// TestStreamIterHelper is a helper to create iter.Seq2 from a slice
func TestStreamIterHelper(t *testing.T) {
	// This test creates a proper iter.Seq2 for testing
	responses := []*genai.GenerateContentResponse{
		{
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
		},
		{
			Candidates: []*genai.Candidate{
				{
					Content:      &genai.Content{},
					FinishReason: genai.FinishReasonStop,
				},
			},
		},
	}

	stream := func(yield func(*genai.GenerateContentResponse, error) bool) {
		for _, resp := range responses {
			if !yield(resp, nil) {
				return
			}
		}
	}

	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/", nil)

	_, err := HandleGoogleToOpenAIStreamResponse(c, stream, "gemini-pro")

	assert.NoError(t, err)
	assert.Contains(t, w.Body.String(), "Test")
}
