package infer

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/townsendmerino/goinfer/decoder"
)

func TestResolvePolicy(t *testing.T) {
	for _, o := range []CPUOptions{
		{SessionTTL: time.Second}, {Sessions: 1, SessionTTL: -1},
		{Policy: Policy{MaxOutputTokens: 512}},
		{Policy: Policy{MaxOutputTokens: -1}},
		{Backend: "llama", Sessions: 1},
	} {
		if _, err := o.resolve(InklingID); err == nil {
			t.Fatal(o)
		}
	}
	if _, err := (CPUOptions{Backend: "llama", Sessions: 1}).resolve(QwenID); !errors.Is(err, ErrUnsupported) {
		t.Fatal(err)
	}
	o, err := (CPUOptions{Policy: Policy{MaxOutputTokens: 511}}).resolve(InklingID)
	if err != nil || o.Context != 512 {
		t.Fatal(o, err)
	}
}

func TestPolicyBeforeAdmission(t *testing.T) {
	ep := &endpoint{backend: "llama", caps: Capabilities{Tools: true, Streaming: true}, slots: make(chan struct{}, 1), policy: Policy{MaxOutputTokens: 16, DisableTools: true}}
	ep.slots <- struct{}{}
	r := &Runtime{id: "m", ep: ep}
	for _, opt := range []ChatOptions{{MaxTokens: 17}, {MaxTokens: 1, Tools: []Tool{{}}}} {
		if _, err := r.Chat(t.Context(), nil, opt, nil); !errors.Is(err, ErrPolicy) {
			t.Fatal(err)
		}
	}
	if _, err := r.Chat(t.Context(), []Message{{Role: "tool"}}, ChatOptions{MaxTokens: 1}, nil); !errors.Is(err, ErrPolicy) {
		t.Fatal(err)
	}
	if _, err := r.Chat(t.Context(), nil, ChatOptions{EnableThinking: true}, nil); !errors.Is(err, ErrUnsupported) {
		t.Fatal(err)
	}
	if _, _, err := r.ChatSession(t.Context(), "alice", "", nil, ChatOptions{}, nil); !errors.Is(err, ErrUnsupported) {
		t.Fatal(err)
	}
	if _, err := r.Chat(t.Context(), nil, ChatOptions{MaxTokens: 16}, nil); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
	h := r.Handler()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"m","max_tokens":17,"stream":true}`)))
	if w.Code != 400 || w.Flushed || !strings.Contains(w.Body.String(), "exceeds 16") {
		t.Fatal(w.Code, w.Body)
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/healthz", nil))
	var out struct{ Models map[string]Status }
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || out.Models["m"] != r.Status() || !r.Capabilities().Tools || r.Status().Active != 1 {
		t.Fatal(w.Body, err)
	}
}

func TestManagedSessions(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pool := &sessionPool{limit: 1, ttl: time.Second, entries: map[string]*cacheEntry{}, create: func() *decoder.Session { return nil }}
		defer pool.close()
		ep := &endpoint{caps: Capabilities{SessionCache: true}, slots: make(chan struct{}, 1), sessions: pool,
			generate: func(context.Context, []Message, ChatOptions, func(string) error) (Result, error) {
				return Result{}, nil
			}}
		r := Runtime{ep: ep}
		call := func(owner, key string, want error) string {
			t.Helper()
			_, k, err := r.ChatSession(t.Context(), owner, key, nil, ChatOptions{}, nil)
			if !errors.Is(err, want) || (err == nil) == (k == "") {
				t.Fatal(k, err)
			}
			return k
		}
		k := call("alice", "", nil)
		if r.Status().Sessions != 1 || r.Status().IdleTTL != "1s" {
			t.Fatal(r.Status())
		}
		call("bob", k, ErrStale)
		if err := r.ForgetSession("bob", k); !errors.Is(err, ErrStale) {
			t.Fatal(err)
		}
		if _, _, err := pool.take(k, "http:alice"); !errors.Is(err, ErrStale) {
			t.Fatal(err)
		}
		if call("alice", k, nil) != k {
			t.Fatal("changed key")
		}
		time.Sleep(2 * time.Second)
		synctest.Wait()
		call("alice", k, ErrStale)
		k = call("alice", "", nil)
		if err := r.ForgetSession("alice", k); err != nil {
			t.Fatal(err)
		}
		call("alice", k, ErrStale)
		k = call("alice", "", nil)
		ep.generate = func(context.Context, []Message, ChatOptions, func(string) error) (Result, error) {
			return Result{}, context.Canceled
		}
		call("alice", k, context.Canceled)
		if r.Status().Sessions != 0 {
			t.Fatal("failed session retained")
		}
	})
}

func TestNativeSessionCheckpoint(t *testing.T) {
	path := os.Getenv("TINGLY_QWEN")
	if path == "" {
		t.Skip("set TINGLY_QWEN")
	}
	r, err := Open(path, CPUOptions{Sessions: 1, Policy: Policy{MaxOutputTokens: 12}})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if !r.Capabilities().SessionCache || !r.Capabilities().Tools || r.Capabilities().Thinking {
		t.Fatal(r.Status())
	}
	msgs := []Message{{Role: "user", Content: "中国的首都是哪里？请简短回答。"}}
	opt := ChatOptions{MaxTokens: 12}
	a, k, err := r.ChatSession(t.Context(), "alice", "", msgs, opt, nil)
	if err != nil || k == "" || a.CachedTokens != 0 {
		t.Fatal(a, err)
	}
	b, j, err := r.ChatSession(t.Context(), "alice", k, msgs, opt, nil)
	if err != nil || k != j || a.Text != b.Text || b.CachedTokens < 1 {
		t.Fatal(b, err)
	}
	t.Logf("reused %d tokens", b.CachedTokens)
	if err := r.ForgetSession("alice", k); err != nil {
		t.Fatal(err)
	}
}
