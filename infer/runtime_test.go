package infer

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRuntimeSharesAdmission(t *testing.T) {
	closed := 0
	ep := &endpoint{caps: Capabilities{Streaming: true}, slots: make(chan struct{}, 1), close: func() error { closed++; return nil }}
	r := &Runtime{id: "local", ep: ep}
	ep.generate = func(ctx context.Context, _ []Message, _ ChatOptions, emit func(string) error) (Result, error) {
		return Result{}, emit("text")
	}
	h := r.Handler()
	sentinel := errors.New("disconnect")
	_, err := r.Chat(t.Context(), nil, ChatOptions{}, func(string) error {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"local"}`)))
		if w.Code != 429 {
			t.Fatal(w.Code)
		}
		return sentinel
	})
	if !errors.Is(err, sentinel) || len(ep.slots) != 0 {
		t.Fatal(err)
	}
	r.Close()
	r.Close()
	if _, err = r.Chat(t.Context(), nil, ChatOptions{}, nil); !errors.Is(err, ErrClosed) || closed != 1 {
		t.Fatal(err, closed)
	}
}
