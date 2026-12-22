package keenable

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func startStub(t *testing.T, handler http.HandlerFunc) *int32 {
	t.Helper()
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	origEndpoint, origWait := apiEndpoint, retryBaseWait
	apiEndpoint, retryBaseWait = srv.URL, time.Millisecond
	t.Cleanup(func() { apiEndpoint, retryBaseWait = origEndpoint, origWait })
	return &calls
}

const resultBody = `{"results":[{"title":"Go","url":"https://go.dev","snippet":"The Go programming language"}]}`

func TestSearchSendsKeyAndQuery(t *testing.T) {
	var got map[string]any
	var key string
	startStub(t, func(w http.ResponseWriter, r *http.Request) {
		key = r.Header.Get("X-API-Key")
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = w.Write([]byte(resultBody))
	})

	out, err := New("test-key").Search(context.Background(), map[string]any{
		"query":           "golang",
		"allowed_domains": []interface{}{"go.dev", "pkg.go.dev"},
		"blocked_domains": []interface{}{"example.com"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if key != "test-key" {
		t.Fatalf("expected X-API-Key header, got %q", key)
	}
	if q := got["query"]; q != "golang (site:go.dev OR site:pkg.go.dev) -site:example.com" {
		t.Fatalf("unexpected query: %v", q)
	}
	if got["max_results"] != float64(maxResults) {
		t.Fatalf("unexpected max_results: %v", got["max_results"])
	}
	if !strings.Contains(out, "[Go](https://go.dev)") {
		t.Fatalf("expected result in output, got %q", out)
	}
}

func TestSearchEmptyResultsIsNotRetried(t *testing.T) {
	calls := startStub(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"results":[]}`))
	})
	out, err := New("k").Search(context.Background(), map[string]any{"query": "nothing"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(out, "No results found") {
		t.Fatalf("expected no-results text, got %q", out)
	}
	if n := atomic.LoadInt32(calls); n != 1 {
		t.Fatalf("expected 1 call, got %d", n)
	}
}

func TestSearchRetriesServerErrors(t *testing.T) {
	var n int32
	calls := startStub(t, func(w http.ResponseWriter, _ *http.Request) {
		if atomic.AddInt32(&n, 1) < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(resultBody))
	})
	if _, err := New("k").Search(context.Background(), map[string]any{"query": "golang"}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := atomic.LoadInt32(calls); got != 3 {
		t.Fatalf("expected 3 calls, got %d", got)
	}
}

func TestSearchBadKeyFailsFast(t *testing.T) {
	calls := startStub(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"invalid key"}`))
	})
	_, err := New("bad").Search(context.Background(), map[string]any{"query": "golang"})
	if err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("expected 401 error, got %v", err)
	}
	if got := atomic.LoadInt32(calls); got != 1 {
		t.Fatalf("expected 1 call, got %d", got)
	}
}

func TestSearchMalformedBodyIsRetried(t *testing.T) {
	calls := startStub(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"message":"oops"}`))
	})
	if _, err := New("k").Search(context.Background(), map[string]any{"query": "golang"}); err == nil {
		t.Fatal("expected malformed-body error")
	}
	if got := atomic.LoadInt32(calls); got != maxAttempts {
		t.Fatalf("expected %d calls, got %d", maxAttempts, got)
	}
}

func TestSearchNeedsKeyAndQuery(t *testing.T) {
	calls := startStub(t, func(w http.ResponseWriter, _ *http.Request) {})
	if _, err := New("").Search(context.Background(), map[string]any{"query": "x"}); err == nil || !strings.Contains(err.Error(), "KEENABLE_API_KEY") {
		t.Fatalf("expected missing-key error, got %v", err)
	}
	if _, err := New("k").Search(context.Background(), map[string]any{"query": " "}); err == nil {
		t.Fatal("expected missing-query error")
	}
	if got := atomic.LoadInt32(calls); got != 0 {
		t.Fatalf("expected no calls, got %d", got)
	}
}
