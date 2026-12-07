package duckduckgo

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParseResults(t *testing.T) {
	page, err := Parse(fixture(t, "results_wrapped.html"))
	if err != nil {
		t.Fatal(err)
	}
	if page.Blocked || page.NoResults {
		t.Fatalf("unexpected flags: %+v", page)
	}
	want := []Result{
		{
			Title:   "context package - context - Go Packages",
			URL:     "https://pkg.go.dev/context",
			Snippet: "Package context defines the Context type, which carries deadlines, cancellation signals, and other request-scoped values across API boundaries & between processes.",
		},
		{
			// uddg is decoded once: the target's own %20 survives.
			Title:   "Go Concurrency Patterns: Context - The Go Programming Language",
			URL:     "https://go.dev/blog/context?q=a%20b#top",
			Snippet: "In Go servers, each incoming request is handled in its own goroutine.",
		},
		{
			// A direct (unwrapped) link and no snippet.
			Title: "How To Use Contexts in Go | DigitalOcean",
			URL:   "https://www.digitalocean.com/community/tutorials/how-to-use-contexts-in-go",
		},
	}
	if len(page.Results) != len(want) {
		t.Fatalf("expected %d results (ad and javascript: link skipped), got %+v", len(want), page.Results)
	}
	for i := range want {
		if page.Results[i] != want[i] {
			t.Fatalf("result %d:\n got %+v\nwant %+v", i, page.Results[i], want[i])
		}
	}
}

// results_live.html is a real response (2026-12-07): DuckDuckGo currently
// links results directly, without the uddg wrapper.
func TestParseLiveResults(t *testing.T) {
	page, err := Parse(fixture(t, "results_live.html"))
	if err != nil {
		t.Fatal(err)
	}
	if page.Blocked || page.NoResults || len(page.Results) != 10 {
		t.Fatalf("expected 10 results, got %+v", page)
	}
	first := Result{
		Title:   "context package - context - Go Packages",
		URL:     "https://pkg.go.dev/context",
		Snippet: "Package context defines the Context type, which carries deadlines, cancellation signals, and other request-scoped values across API boundaries and between processes.",
	}
	if page.Results[0] != first {
		t.Fatalf("first result:\n got %+v\nwant %+v", page.Results[0], first)
	}
	for _, r := range page.Results {
		if r.Title == "" || r.Snippet == "" || !strings.HasPrefix(r.URL, "https://") {
			t.Fatalf("incomplete result: %+v", r)
		}
	}
}

// no_results.html is a real response (2026-12-07).
func TestParseNoResults(t *testing.T) {
	page, err := Parse(fixture(t, "no_results.html"))
	if err != nil {
		t.Fatal(err)
	}
	if !page.NoResults || page.Blocked || len(page.Results) != 0 {
		t.Fatalf("expected the no-results notice, got %+v", page)
	}
}

// anti_bot.html is the page html.duckduckgo.com actually served (HTTP 202).
func TestParseAntiBot(t *testing.T) {
	page, err := Parse(fixture(t, "anti_bot.html"))
	if err != nil {
		t.Fatal(err)
	}
	if !page.Blocked || len(page.Results) != 0 {
		t.Fatalf("expected the bot check, got %+v", page)
	}
}

func TestResolveURL(t *testing.T) {
	cases := map[string]string{
		"//duckduckgo.com/l/?uddg=https%3A%2F%2Fexample.com%2Fa&rut=x": "https://example.com/a",
		"/l/?uddg=http%3A%2F%2Fexample.com%2F":                         "http://example.com/",
		"https://example.com/b":                                        "https://example.com/b",
		"https://duckduckgo.com/y.js?ad_domain=x":                      "",
		"//duckduckgo.com/l/?rut=x":                                    "",
		"//duckduckgo.com/l/?uddg=ftp%3A%2F%2Fexample.com":             "",
		"javascript:alert(1)":                                          "",
	}
	for in, want := range cases {
		got, ok := resolveURL(in)
		if got != want || ok != (want != "") {
			t.Errorf("resolveURL(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
}

func startStub(t *testing.T, handler http.HandlerFunc) *int32 {
	t.Helper()
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	origEndpoint, origWait := searchEndpoint, retryBaseWait
	searchEndpoint, retryBaseWait = srv.URL, time.Millisecond
	t.Cleanup(func() { searchEndpoint, retryBaseWait = origEndpoint, origWait })
	return &calls
}

func TestSearchPostsQueryAndRendersResults(t *testing.T) {
	results := fixture(t, "results_wrapped.html")
	var form url.Values
	var method, ua string
	startStub(t, func(w http.ResponseWriter, r *http.Request) {
		method, ua = r.Method, r.UserAgent()
		_ = r.ParseForm()
		form = r.PostForm
		_, _ = w.Write(results)
	})

	out, err := New().Search(context.Background(), map[string]any{
		"query":           "golang context",
		"count":           float64(2),
		"allowed_domains": []interface{}{"go.dev", "pkg.go.dev"},
		"blocked_domains": []interface{}{"example.com"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if method != "POST" || !strings.Contains(ua, "Mozilla") {
		t.Fatalf("unexpected request: %s %q", method, ua)
	}
	if q := form.Get("q"); q != "golang context (site:go.dev OR site:pkg.go.dev) -site:example.com" {
		t.Fatalf("unexpected query: %q", q)
	}
	if form.Get("kl") != "wt-wt" {
		t.Fatalf("unexpected region: %q", form.Get("kl"))
	}
	if !strings.Contains(out, "1. **[context package - context - Go Packages](https://pkg.go.dev/context)**") {
		t.Fatalf("expected first result, got %q", out)
	}
	if !strings.Contains(out, "2. **[Go Concurrency Patterns") || strings.Contains(out, "DigitalOcean") {
		t.Fatalf("expected count to cap the results at 2, got %q", out)
	}
	if strings.Contains(out, "Sponsored") {
		t.Fatalf("ad leaked into output: %q", out)
	}
}

func TestSearchNoResults(t *testing.T) {
	body := fixture(t, "no_results.html")
	startStub(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) })
	out, err := New().Search(context.Background(), map[string]any{"query": "qzxjvkwqplmnb"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(out, "No results found") {
		t.Fatalf("expected no-results text, got %q", out)
	}
}

func TestSearchAntiBotFailsFast(t *testing.T) {
	body := fixture(t, "anti_bot.html")
	for _, status := range []int{http.StatusAccepted, http.StatusOK, http.StatusForbidden, http.StatusTooManyRequests} {
		calls := startStub(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			_, _ = w.Write(body)
		})
		_, err := New().Search(context.Background(), map[string]any{"query": "golang"})
		if !errors.Is(err, errBlocked) {
			t.Fatalf("status %d: expected the bot-check error, got %v", status, err)
		}
		if n := atomic.LoadInt32(calls); n != 1 {
			t.Fatalf("status %d: a bot check must not be retried, got %d calls", status, n)
		}
	}
}

func TestSearchUnreadablePageIsAnError(t *testing.T) {
	startStub(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`<html><body><div class="serp"><a href="https://x.dev">x</a></div></body></html>`))
	})
	_, err := New().Search(context.Background(), map[string]any{"query": "golang"})
	if err == nil || !strings.Contains(err.Error(), "markup") {
		t.Fatalf("expected a markup-changed error, got %v", err)
	}
}

func TestSearchRetriesServerErrorsOnce(t *testing.T) {
	results := fixture(t, "results_wrapped.html")
	var n int32
	calls := startStub(t, func(w http.ResponseWriter, _ *http.Request) {
		if atomic.AddInt32(&n, 1) == 1 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = w.Write(results)
	})
	if _, err := New().Search(context.Background(), map[string]any{"query": "golang"}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := atomic.LoadInt32(calls); got != 2 {
		t.Fatalf("expected 2 calls, got %d", got)
	}
}

func TestSearchHonoursContextDeadline(t *testing.T) {
	release := make(chan struct{})
	startStub(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	// Registered after the stub, so it runs before the server's Close.
	t.Cleanup(func() { close(release) })
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := New().Search(ctx, map[string]any{"query": "golang"}); err == nil {
		t.Fatal("expected a deadline error")
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("search hung for %s past its deadline", d)
	}
}

func TestSearchRejectsBadQueries(t *testing.T) {
	calls := startStub(t, func(http.ResponseWriter, *http.Request) {})
	if _, err := New().Search(context.Background(), map[string]any{"query": " "}); err == nil {
		t.Fatal("expected missing-query error")
	}
	if _, err := New().Search(context.Background(), map[string]any{"query": strings.Repeat("a", 500)}); err == nil {
		t.Fatal("expected too-long error")
	}
	if got := atomic.LoadInt32(calls); got != 0 {
		t.Fatalf("expected no calls, got %d", got)
	}
}

// TestLiveSearch hits the real DuckDuckGo. Skipped unless TB_LIVE_DUCKDUCKGO=1.
// A bot-check answer is reported as a skip: it says nothing about the parser.
func TestLiveSearch(t *testing.T) {
	if os.Getenv("TB_LIVE_DUCKDUCKGO") != "1" {
		t.Skip("set TB_LIVE_DUCKDUCKGO=1 to run against the real DuckDuckGo")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := New().Search(ctx, map[string]any{"query": "golang context package"})
	if errors.Is(err, errBlocked) {
		t.Skipf("DuckDuckGo served its bot check from this address: %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "1. **[") {
		t.Fatalf("expected at least one result, got %q", out)
	}
	t.Log(out)
}
