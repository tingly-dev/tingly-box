package nonstream

import (
	"google.golang.org/genai"
	"testing"
)

func TestGoogleChatThoughtExcludedFromAnswer(t *testing.T) {
	response := &genai.GenerateContentResponse{Candidates: []*genai.Candidate{{Content: &genai.Content{Parts: []*genai.Part{{Text: "private", Thought: true}, {Text: "answer"}}}, FinishReason: genai.FinishReasonStop}}}
	result := HandleGoogleToOpenAI(response, "model")
	choices := result["choices"].([]map[string]interface{})
	message := choices[0]["message"].(map[string]interface{})
	if message["content"] != "answer" {
		t.Fatalf("content = %v", message["content"])
	}
}
