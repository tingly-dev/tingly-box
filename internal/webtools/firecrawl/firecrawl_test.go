package firecrawl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func setEndpoints(t *testing.T, baseURL string) {
	t.Helper()
	oldSearch, oldScrape, oldWait := searchEndpoint, scrapeEndpoint, retryBaseWait
	searchEndpoint = baseURL + "/v2/search"
	scrapeEndpoint = baseURL + "/v2/scrape"
	retryBaseWait = time.Millisecond
	t.Cleanup(func() {
		searchEndpoint = oldSearch
		scrapeEndpoint = oldScrape
		retryBaseWait = oldWait
	})
}

func TestSearchKeylessAndDomainFilters(t *testing.T) {
	var gotAuth string
	var gotBody map[string]any
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)
		require.Equal(t, "/v2/search", r.URL.Path)
		gotAuth = r.Header.Get("Authorization")
		require.NoError(t, json.NewDecoder(r.Body).Decode(&gotBody))
		fmt.Fprint(w, `{"success":true,"data":{"web":[{"title":"Firecrawl Docs","url":"https://docs.firecrawl.dev","description":"Search and scrape docs"}]}}`)
	}))
	defer upstream.Close()
	setEndpoints(t, upstream.URL)

	out, err := New("").Search(context.Background(), map[string]any{
		"query":           "firecrawl search",
		"count":           5,
		"allowed_domains": []any{"docs.firecrawl.dev"},
		"blocked_domains": []any{"spam.example"},
	})
	require.NoError(t, err)
	require.Empty(t, gotAuth, "without a key Firecrawl runs keyless")
	require.Equal(t, "firecrawl search", gotBody["query"])
	require.Equal(t, float64(5), gotBody["limit"])
	require.Equal(t, originName, gotBody["origin"])
	require.Equal(t, []any{"docs.firecrawl.dev"}, gotBody["includeDomains"])
	require.Equal(t, []any{"spam.example"}, gotBody["excludeDomains"])
	require.Contains(t, out, "# Web Search Results for: firecrawl search")
	require.Contains(t, out, "1. **[Firecrawl Docs](https://docs.firecrawl.dev)**")
	require.Contains(t, out, "Search and scrape docs")
}

func TestSearchSendsOptionalKeyAndNeedContent(t *testing.T) {
	var gotAuth string
	var gotBody map[string]any
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		require.NoError(t, json.NewDecoder(r.Body).Decode(&gotBody))
		fmt.Fprint(w, `{"success":true,"data":{"web":[{"title":"Go","url":"https://go.dev","description":"Go language","markdown":"# Go\n\nFull markdown"}]}}`)
	}))
	defer upstream.Close()
	setEndpoints(t, upstream.URL)

	out, err := New(" fc-key-123 ").Search(context.Background(), map[string]any{
		"query":        "golang",
		"need_content": true,
	})
	require.NoError(t, err)
	require.Equal(t, "Bearer fc-key-123", gotAuth)
	require.Equal(t, map[string]any{"formats": []any{"markdown"}}, gotBody["scrapeOptions"])
	require.Contains(t, out, "# Go\n\nFull markdown")
}

func TestSearchRetriesTransientErrorsAndFailsFastOnAuthError(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			fmt.Fprint(w, "busy")
			return
		}
		fmt.Fprint(w, `{"success":true,"data":{"web":[]}}`)
	}))
	defer upstream.Close()
	setEndpoints(t, upstream.URL)

	out, err := New("fc-key").Search(context.Background(), map[string]any{"query": "empty"})
	require.NoError(t, err)
	require.Equal(t, int32(3), calls.Load())
	require.Contains(t, out, "No results found")

	calls.Store(0)
	authFail := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, `{"error":"invalid api key"}`)
	}))
	defer authFail.Close()
	setEndpoints(t, authFail.URL)

	_, err = New("bad-key").Search(context.Background(), map[string]any{"query": "x"})
	require.ErrorContains(t, err, "status 401")
	require.Equal(t, int32(1), calls.Load())
}

func TestSearchRateLimitSuggestsKeyOnlyWhenAnonymous(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer upstream.Close()
	setEndpoints(t, upstream.URL)

	_, err := New("").Search(context.Background(), map[string]any{"query": "x"})
	require.ErrorContains(t, err, "add a Firecrawl API key")
	_, err = New("fc-k").Search(context.Background(), map[string]any{"query": "x"})
	require.Error(t, err)
	require.NotContains(t, err.Error(), "add a Firecrawl API key")
}

func TestSearchValidationErrors(t *testing.T) {
	for _, value := range []any{nil, "", "   ", 123} {
		_, err := New("").Search(context.Background(), map[string]any{"query": value})
		require.Error(t, err)
	}
}

func TestFetchKeylessAndKeyedFormatting(t *testing.T) {
	type reqInfo struct {
		auth string
		body map[string]any
	}
	requests := make(chan reqInfo, 2)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)
		require.Equal(t, "/v2/scrape", r.URL.Path)
		var body map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		requests <- reqInfo{auth: r.Header.Get("Authorization"), body: body}
		fmt.Fprint(w, `{"success":true,"data":{"markdown":"# Page Heading\n\nClean body"}}`)
	}))
	defer upstream.Close()
	setEndpoints(t, upstream.URL)

	out, err := New("").Fetch(context.Background(), map[string]any{
		"url":    "https://example.com/docs",
		"prompt": " extract endpoints ",
	})
	require.NoError(t, err)
	got := <-requests
	require.Empty(t, got.auth)
	require.Equal(t, "https://example.com/docs", got.body["url"])
	require.Equal(t, []any{"markdown"}, got.body["formats"])
	require.Equal(t, originName, got.body["origin"])
	require.Contains(t, out, "# Fetched Content from: https://example.com/docs")
	require.Contains(t, out, "**Extraction Prompt:** extract endpoints")
	require.Contains(t, out, "---\n\n# Page Heading\n\nClean body")

	out, err = New(" fc-token ").Fetch(context.Background(), map[string]any{"url": "https://example.com"})
	require.NoError(t, err)
	got = <-requests
	require.Equal(t, "Bearer fc-token", got.auth)
	require.NotContains(t, out, "Extraction Prompt")
}

func TestFetchValidationRateLimitAndCancellation(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		fmt.Fprint(w, "rate limited")
	}))
	defer upstream.Close()
	setEndpoints(t, upstream.URL)

	for _, value := range []any{nil, "", " ", 42, "file:///etc/passwd"} {
		_, err := New("").Fetch(context.Background(), map[string]any{"url": value})
		require.Error(t, err)
	}

	_, err := New("").Fetch(context.Background(), map[string]any{"url": "https://example.com"})
	require.ErrorContains(t, err, "add a Firecrawl API key")
	_, err = New("fc-k").Fetch(context.Background(), map[string]any{"url": "https://example.com"})
	require.Error(t, err)
	require.False(t, strings.Contains(err.Error(), "add a Firecrawl API key"))

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = New("").Fetch(ctx, map[string]any{"url": "https://example.com"})
	require.ErrorIs(t, err, context.Canceled)
}
