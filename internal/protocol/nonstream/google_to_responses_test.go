package nonstream

import (
	"encoding/json"
	"testing"

	"google.golang.org/genai"
)

func TestGoogleResponsesNonstreamContract(t *testing.T) {
	var resp genai.GenerateContentResponse
	if err := json.Unmarshal([]byte(`{"candidates":[{"content":{"parts":[{"text":"thought","thought":true},{"text":"visible"},{"functionCall":{"name":"lookup"}},{"functionCall":{"id":"call_b","name":"lookup","args":{"x":2}}}]},"finishReason":"MAX_TOKENS"}],"usageMetadata":{"promptTokenCount":12,"cachedContentTokenCount":3,"candidatesTokenCount":4,"thoughtsTokenCount":2}}`), &resp); err != nil {
		t.Fatal(err)
	}
	result, err := BuildGoogleResponses(&resp, "alias", nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "incomplete" || result.IncompleteDetails.Reason != "max_output_tokens" || len(result.Output) != 3 {
		t.Fatalf("response=%#v", result)
	}
	if result.Output[0].Content[0].Text != "visible" || result.Output[1].CallID == "" || *result.Output[1].Arguments != "{}" || result.Output[2].CallID != "call_b" {
		t.Fatalf("output=%#v", result.Output)
	}
	if result.Usage.InputTokens != 12 || result.Usage.OutputTokens != 6 || result.Usage.OutputTokensDetails.ReasoningTokens != 2 {
		t.Fatalf("usage=%#v", result.Usage)
	}
}

func TestGoogleResponsesRejectIncompleteCall(t *testing.T) {
	var resp genai.GenerateContentResponse
	if err := json.Unmarshal([]byte(`{"candidates":[{"content":{"parts":[{"functionCall":{"name":"lookup","willContinue":true}}]},"finishReason":"STOP"}]}`), &resp); err != nil {
		t.Fatal(err)
	}
	if _, err := BuildGoogleResponses(&resp, "alias", nil); err == nil {
		t.Fatal("partial function call converted as complete")
	}
}
