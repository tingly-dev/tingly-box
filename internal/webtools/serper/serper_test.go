package serper

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// startStub points apiEndpoint at a stub server for the test and shrinks the
// retry backoff so retry paths run fast.
func startStub(t *testing.T, handler http.HandlerFunc) *int32 {
	t.Helper()

	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		handler(w, r)
	}))
	t.Cleanup(srv.Close)

	origEndpoint := apiEndpoint
	origWait := retryBaseWait
	apiEndpoint = srv.URL
	retryBaseWait = time.Millisecond
	t.Cleanup(func() {
		apiEndpoint = origEndpoint
		retryBaseWait = origWait
	})

	return &calls
}

func testBackend() *Backend { return New("test-key") }

func searchArgs(query string) map[string]interface{} {
	return map[string]interface{}{"query": query}
}

const validEmptyBody = `{"searchParameters":{"q":"test"},"organic":[]}`
const validResultBody = `{"searchParameters":{"q":"test"},"organic":[{"title":"Go","link":"https://go.dev","snippet":"The Go programming language"}]}`

func TestSearchSuccess(t *testing.T) {
	calls := startStub(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(validResultBody))
	})

	out, err := testBackend().Search(context.Background(), searchArgs("golang"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(out, "go.dev") {
		t.Fatalf("expected result link in output, got: %q", out)
	}
	if got := atomic.LoadInt32(calls); got != 1 {
		t.Fatalf("expected 1 call, got %d", got)
	}
}

func TestSearchRetriesEmptyThenSucceeds(t *testing.T) {
	var n int32
	calls := startStub(t, func(w http.ResponseWriter, _ *http.Request) {
		if atomic.AddInt32(&n, 1) < 3 {
			_, _ = w.Write([]byte(validEmptyBody))
			return
		}
		_, _ = w.Write([]byte(validResultBody))
	})

	out, err := testBackend().Search(context.Background(), searchArgs("golang"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(out, "go.dev") {
		t.Fatalf("expected result link in output, got: %q", out)
	}
	if got := atomic.LoadInt32(calls); got != 3 {
		t.Fatalf("expected 3 calls, got %d", got)
	}
}

func TestSearchEmptyAfterAllRetries(t *testing.T) {
	calls := startStub(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(validEmptyBody))
	})

	out, err := testBackend().Search(context.Background(), searchArgs("golang"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(out, "No results found") {
		t.Fatalf("expected explicit no-results marker, got: %q", out)
	}
	if got := atomic.LoadInt32(calls); got != int32(maxAttempts) {
		t.Fatalf("expected %d calls, got %d", maxAttempts, got)
	}
}

func TestSearchMalformed200IsError(t *testing.T) {
	calls := startStub(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"message":"rate limited"}`))
	})

	_, err := testBackend().Search(context.Background(), searchArgs("golang"))
	if err == nil {
		t.Fatal("expected error for 200 body without results, got nil")
	}
	if !strings.Contains(err.Error(), "rate limited") {
		t.Fatalf("expected backend message in error, got: %v", err)
	}
	if got := atomic.LoadInt32(calls); got != int32(maxAttempts) {
		t.Fatalf("expected %d calls, got %d", maxAttempts, got)
	}
}

func TestSearchMissingSearchParametersIsError(t *testing.T) {
	startStub(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{}`))
	})

	_, err := testBackend().Search(context.Background(), searchArgs("golang"))
	if err == nil {
		t.Fatal("expected error for 200 body missing searchParameters, got nil")
	}
	if !strings.Contains(err.Error(), "malformed") {
		t.Fatalf("expected malformed-response error, got: %v", err)
	}
}

func TestSearchRetriesServerError(t *testing.T) {
	var n int32
	calls := startStub(t, func(w http.ResponseWriter, _ *http.Request) {
		if atomic.AddInt32(&n, 1) == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(validResultBody))
	})

	out, err := testBackend().Search(context.Background(), searchArgs("golang"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(out, "go.dev") {
		t.Fatalf("expected result link in output, got: %q", out)
	}
	if got := atomic.LoadInt32(calls); got != 2 {
		t.Fatalf("expected 2 calls, got %d", got)
	}
}

func TestSearchDoesNotRetryClientError(t *testing.T) {
	calls := startStub(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"invalid api key"}`))
	})

	_, err := testBackend().Search(context.Background(), searchArgs("golang"))
	if err == nil {
		t.Fatal("expected error for 403, got nil")
	}
	if got := atomic.LoadInt32(calls); got != 1 {
		t.Fatalf("expected 1 call (no retry on 4xx), got %d", got)
	}
}

func TestSearchMissingKeyIsError(t *testing.T) {
	_, err := New("").Search(context.Background(), searchArgs("golang"))
	if err == nil || !strings.Contains(err.Error(), "SERPER_API_KEY") {
		t.Fatalf("expected missing-key error, got: %v", err)
	}
}

func TestFetchNotServed(t *testing.T) {
	_, err := New("key").Fetch(context.Background(), map[string]any{"url": "https://x"})
	if err == nil {
		t.Fatal("expected serper fetch to be unsupported")
	}
}
