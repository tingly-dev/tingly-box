package jina

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFetchPreservesRequestAndFormatting(t *testing.T) {
	type request struct{ method, uri, agent, authorization string }
	requests := make(chan request, 2)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests <- request{r.Method, r.RequestURI, r.Header.Get("User-Agent"), r.Header.Get("Authorization")}
		fmt.Fprint(w, "# Reader markdown\n\nPage body")
	}))
	defer upstream.Close()
	old := readerEndpoint
	readerEndpoint = upstream.URL + "/"
	t.Cleanup(func() { readerEndpoint = old })
	target := "https://example.com/docs?lang=en"
	for _, prompt := range []string{"", " only prices & fees "} {
		out, err := New("").Fetch(context.Background(), map[string]interface{}{"url": target, "prompt": prompt})
		require.NoError(t, err)
		got := <-requests
		wantURI := "/" + target
		if strings.TrimSpace(prompt) != "" {
			wantURI += "/" + url.QueryEscape(strings.TrimSpace(prompt))
		}
		require.Equal(t, wantURI, got.uri)
		require.Equal(t, "GET", got.method)
		require.Equal(t, "Tingly-Box/1.0", got.agent)
		require.Empty(t, got.authorization, "without a key Reader is used anonymously")
		require.Contains(t, out, "# Fetched Content from: "+target)
		require.Contains(t, out, "---\n\n# Reader markdown\n\nPage body")
		if prompt != "" {
			require.Contains(t, out, "**Extraction Prompt:** only prices & fees")
		} else {
			require.NotContains(t, out, "Extraction Prompt")
		}
	}
}

func TestFetchValidationErrorsAndCancellation(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		fmt.Fprint(w, "reader unavailable")
	}))
	defer upstream.Close()
	old := readerEndpoint
	readerEndpoint = upstream.URL + "/"
	t.Cleanup(func() { readerEndpoint = old })
	for _, value := range []interface{}{nil, "", " ", 123, "file:///tmp/private"} {
		_, err := New("").Fetch(context.Background(), map[string]interface{}{"url": value})
		require.Error(t, err)
	}
	_, err := New("").Fetch(context.Background(), map[string]interface{}{"url": "https://example.com"})
	require.ErrorContains(t, err, "fetch failed with status 429: reader unavailable")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = New("").Fetch(ctx, map[string]interface{}{"url": "https://example.com"})
	require.ErrorIs(t, err, context.Canceled)
}

func TestFetchSendsOptionalKey(t *testing.T) {
	var auth string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		fmt.Fprint(w, "ok")
	}))
	defer upstream.Close()
	old := readerEndpoint
	readerEndpoint = upstream.URL + "/"
	t.Cleanup(func() { readerEndpoint = old })
	_, err := New(" jina-key ").Fetch(context.Background(), map[string]interface{}{"url": "https://example.com"})
	require.NoError(t, err)
	require.Equal(t, "Bearer jina-key", auth)
}

func TestFetchRateLimitSuggestsKeyOnlyWhenAnonymous(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer upstream.Close()
	old := readerEndpoint
	readerEndpoint = upstream.URL + "/"
	t.Cleanup(func() { readerEndpoint = old })
	args := map[string]interface{}{"url": "https://example.com"}
	_, err := New("").Fetch(context.Background(), args)
	require.ErrorContains(t, err, "add a Jina API key")
	_, err = New("k").Fetch(context.Background(), args)
	require.Error(t, err)
	require.NotContains(t, err.Error(), "add a Jina API key")
}

func TestSearchNotServed(t *testing.T) {
	_, err := New("").Search(context.Background(), map[string]interface{}{"query": "x"})
	require.Error(t, err)
}
