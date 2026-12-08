package stream

import (
	"github.com/gin-gonic/gin"
	"google.golang.org/genai"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGoogleAnthropicMixedContentIndices(t *testing.T) {
	for _, handler := range []struct {
		name string
		fn   func(*gin.Context, func(func(*genai.GenerateContentResponse, error) bool))
	}{
		{"v1", func(c *gin.Context, s func(func(*genai.GenerateContentResponse, error) bool)) {
			_, _ = HandleGoogleToAnthropicStreamResponse(c, s, "model")
		}},
		{"beta", func(c *gin.Context, s func(func(*genai.GenerateContentResponse, error) bool)) {
			_, _ = HandleGoogleToAnthropicBetaStreamResponse(c, s, "model")
		}},
	} {
		t.Run(handler.name, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest("GET", "/", nil)
			handler.fn(c, func(yield func(*genai.GenerateContentResponse, error) bool) {
				yield(&genai.GenerateContentResponse{Candidates: []*genai.Candidate{{Content: &genai.Content{Parts: []*genai.Part{{Text: "one"}, {FunctionCall: &genai.FunctionCall{ID: "call", Name: "f"}}, {Text: "two"}}}, FinishReason: genai.FinishReasonStop}}}, nil)
			})
			body := w.Body.String()
			if !strings.Contains(body, `"stop_reason":"tool_use"`) {
				t.Fatalf("missing tool stop reason: %s", body)
			}
			for _, v := range []string{`"index":0`, `"index":1`, `"index":2`} {
				if !strings.Contains(body, v) {
					t.Fatalf("missing %s: %s", v, body)
				}
			}
		})
	}
}
