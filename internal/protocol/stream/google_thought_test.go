package stream

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"google.golang.org/genai"
)

func TestGoogleChatStreamThoughtExcludedFromAnswer(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/", nil)
	events := func(yield func(*genai.GenerateContentResponse, error) bool) {
		yield(&genai.GenerateContentResponse{Candidates: []*genai.Candidate{{Content: &genai.Content{Parts: []*genai.Part{{Text: "private", Thought: true}, {Text: "answer"}}}, FinishReason: genai.FinishReasonStop}}}, nil)
	}
	if _, err := HandleGoogleToOpenAIStreamResponse(c, events, "model"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(w.Body.String(), "private") || !strings.Contains(w.Body.String(), "answer") {
		t.Fatalf("stream = %s", w.Body.String())
	}
}

func TestGoogleChatStreamRejectsTruncation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/", nil)
	events := func(yield func(*genai.GenerateContentResponse, error) bool) {
		yield(&genai.GenerateContentResponse{Candidates: []*genai.Candidate{{Content: &genai.Content{Parts: []*genai.Part{{Text: "partial"}}}}}}, nil)
	}
	if _, err := HandleGoogleToOpenAIStreamResponse(c, events, "model"); err == nil {
		t.Fatal("expected truncation error")
	}
	if !strings.Contains(w.Body.String(), `"error"`) || strings.Contains(w.Body.String(), "[DONE]") {
		t.Fatalf("stream = %s", w.Body.String())
	}
}
