package infer

import (
	"context"
	"errors"
	"os"
	"testing"
)

func llamaFixture(t *testing.T, o CPUOptions) *Runtime {
	t.Helper()
	o.Backend = "llama"
	o.Library = os.Getenv("YZMA_LIB")
	path := os.Getenv("TINGLY_QWEN")
	if o.Library == "" || path == "" {
		t.Skip("set YZMA_LIB and TINGLY_QWEN")
	}
	r, err := Open(path, o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	return r
}

func TestLlamaReuse(t *testing.T) {
	r := llamaFixture(t, CPUOptions{Sessions: 1})
	var key string
	opt := ChatOptions{MaxTokens: 8}
	for i, text := range []string{"Count to five", "Count to five", "Count to five in Spanish", "Count", "Where is Paris?"} {
		msgs := []Message{{Role: "user", Content: text}}
		cold, err := r.Chat(t.Context(), msgs, opt, nil)
		if err != nil {
			t.Fatal(err)
		}
		warm, next, err := r.ChatSession(t.Context(), "a", key, msgs, opt, nil)
		if err != nil || warm.Text != cold.Text || cold.CachedTokens != 0 || (i == 0) != (warm.CachedTokens == 0) || i == 1 && warm.CachedTokens != cold.PromptTokens-1 {
			t.Fatalf("%d cold=%+v warm=%+v err=%v", i, cold, warm, err)
		}
		key = next
	}
	if err := r.ForgetSession("b", key); !errors.Is(err, ErrStale) {
		t.Fatal(err)
	}
	if err := r.ForgetSession("a", key); err != nil {
		t.Fatal(err)
	}
}

func TestLlamaSessionContinuation(t *testing.T) {
	r := llamaFixture(t, CPUOptions{Sessions: 1})
	opt := ChatOptions{MaxTokens: 8}
	messages := []Message{{Role: "user", Content: "Count to ten."}}
	first, key, err := r.ChatSession(t.Context(), "a", "", messages, opt, nil)
	if err != nil {
		t.Fatal(err)
	}
	messages = append(messages, Message{Role: "assistant", Content: first.Text}, Message{Role: "user", Content: "Continue."})
	ref, err := r.Chat(t.Context(), messages, opt, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, _, err := r.ChatSession(t.Context(), "a", key, messages, opt, nil)
	if err != nil || res.Text != ref.Text || res.CachedTokens < first.PromptTokens {
		t.Fatal(first, res, ref, err)
	}
	opt.onFirstToken = func() error { return context.Canceled }
	if _, _, err := r.ChatSession(t.Context(), "a", key, messages, opt, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := r.ForgetSession("a", key); !errors.Is(err, ErrStale) {
		t.Fatal(err)
	}
}
