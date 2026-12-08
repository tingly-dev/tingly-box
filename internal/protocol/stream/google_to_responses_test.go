package stream

import (
	"encoding/json"
	"errors"
	"iter"
	"testing"

	"github.com/tingly-dev/tingly-box/internal/protocol/wire"
	"google.golang.org/genai"
)

func googleFrames(frames ...string) iter.Seq2[*genai.GenerateContentResponse, error] {
	return func(yield func(*genai.GenerateContentResponse, error) bool) {
		for _, raw := range frames {
			var response genai.GenerateContentResponse
			if err := json.Unmarshal([]byte(raw), &response); err != nil {
				yield(nil, err)
				return
			}
			if !yield(&response, nil) {
				return
			}
		}
	}
}

func TestGoogleResponsesStreamParallelToolsAndTrailingUsage(t *testing.T) {
	upstream := googleFrames(
		`{"candidates":[{"content":{"parts":[{"text":"private thought","thought":true},{"text":"Checking"}]}}]}`,
		`{"candidates":[{"content":{"parts":[{"functionCall":{"id":"call_a","name":"lookup","args":{"x":1}}},{"functionCall":{"name":"lookup","args":{"x":2}}}]}}]}`,
		`{"candidates":[{"finishReason":"STOP"}]}`,
		`{"usageMetadata":{"promptTokenCount":10,"cachedContentTokenCount":2,"candidatesTokenCount":3,"thoughtsTokenCount":4}}`,
	)
	next, stop := iter.Pull2(upstream)
	defer stop()
	conv := NewChatToResponsesConverter(&googleResponsesIterator{next: next, seen: map[string]bool{}}, "alias", nil)
	var completed *wire.ResponsesWireResponse
	var calls int
	for {
		event, done, err := conv.Next()
		if err != nil {
			t.Fatal(err)
		}
		if done {
			break
		}
		switch e := event.(type) {
		case wire.ResponsesFunctionCallArgumentsDoneEvent:
			calls++
		case wire.ResponsesCompletedEvent:
			completed = &e.Response
		}
	}
	if completed == nil || calls != 2 || len(completed.Output) != 3 {
		t.Fatalf("calls=%d completed=%#v", calls, completed)
	}
	if completed.Output[0].Content[0].Text != "Checking" || completed.Output[1].CallID != "call_a" || completed.Output[2].CallID == "" || completed.Output[2].CallID == "call_a" {
		t.Fatalf("output=%#v", completed.Output)
	}
	if completed.Usage.InputTokens != 10 || completed.Usage.OutputTokens != 7 || completed.Usage.OutputTokensDetails.ReasoningTokens != 4 || completed.Usage.InputTokensDetails.CachedTokens != 2 {
		t.Fatalf("usage=%#v", completed.Usage)
	}
}

func TestGoogleResponsesStreamDoesNotCompleteTruncated(t *testing.T) {
	for _, upstream := range []iter.Seq2[*genai.GenerateContentResponse, error]{
		googleFrames(`{"candidates":[{"content":{"parts":[{"text":"partial"}]}}]}`),
		func(yield func(*genai.GenerateContentResponse, error) bool) { yield(nil, errors.New("broken")) },
	} {
		next, stop := iter.Pull2(upstream)
		conv := NewChatToResponsesConverter(&googleResponsesIterator{next: next, seen: map[string]bool{}}, "alias", nil)
		for {
			event, done, err := conv.Next()
			if err != nil {
				break
			}
			if done {
				t.Fatal("truncated response completed")
			}
			if _, ok := event.(wire.ResponsesCompletedEvent); ok {
				t.Fatal("false completed event")
			}
		}
		stop()
	}
}
