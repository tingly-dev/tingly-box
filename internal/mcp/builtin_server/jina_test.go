package builtinserver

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

func TestJinaFetchPreservesRequestAndFormatting(t *testing.T) {
	type request struct{ method, uri, agent, authorization string }
	requests := make(chan request, 2)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests <- request{r.Method, r.RequestURI, r.Header.Get("User-Agent"), r.Header.Get("Authorization")}
		fmt.Fprint(w, "# Reader markdown\n\nPage body")
	}))
	defer upstream.Close()
	old := jinaReaderEndpoint
	jinaReaderEndpoint = upstream.URL + "/"
	t.Cleanup(func() { jinaReaderEndpoint = old })
	target := "https://example.com/docs?lang=en"
	for _, prompt := range []string{"", " only prices & fees "} {
		out, err := jinaFetch(context.Background(), map[string]interface{}{"url": target, "prompt": prompt})
		require.NoError(t, err)
		got := <-requests
		wantURI := "/" + target
		if strings.TrimSpace(prompt) != "" {
			wantURI += "/" + url.QueryEscape(strings.TrimSpace(prompt))
		}
		require.Equal(t, wantURI, got.uri)
		require.Equal(t, "GET", got.method)
		require.Equal(t, "Tingly-Box/1.0", got.agent)
		require.Empty(t, got.authorization, "Jina Reader stays anonymous")
		require.Contains(t, out, "# Fetched Content from: "+target)
		require.Contains(t, out, "---\n\n# Reader markdown\n\nPage body")
		if prompt != "" {
			require.Contains(t, out, "**Extraction Prompt:** only prices & fees")
		} else {
			require.NotContains(t, out, "Extraction Prompt")
		}
	}
}

func TestJinaFetchValidationErrorsAndCancellation(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		fmt.Fprint(w, "reader unavailable")
	}))
	defer upstream.Close()
	old := jinaReaderEndpoint
	jinaReaderEndpoint = upstream.URL + "/"
	t.Cleanup(func() { jinaReaderEndpoint = old })
	for _, value := range []interface{}{nil, "", " ", 123, "file:///tmp/private"} {
		_, err := jinaFetch(context.Background(), map[string]interface{}{"url": value})
		require.Error(t, err)
	}
	_, err := jinaFetch(context.Background(), map[string]interface{}{"url": "https://example.com"})
	require.ErrorContains(t, err, "fetch failed with status 429: reader unavailable")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = jinaFetch(ctx, map[string]interface{}{"url": "https://example.com"})
	require.ErrorIs(t, err, context.Canceled)
}

func TestWebFetchDispatchesToExplicitJina(t *testing.T) {
	t.Setenv("WEB_FETCH_BACKEND", "jina")
	t.Setenv("DEEPSEEK_API_KEY", "must-not-be-used")
	t.Setenv("DEEPSEEK_BASE_URL", "http://invalid.invalid")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "Jina selected")
	}))
	defer upstream.Close()
	old := jinaReaderEndpoint
	jinaReaderEndpoint = upstream.URL + "/"
	t.Cleanup(func() { jinaReaderEndpoint = old })
	out, err := webFetchImpl(context.Background(), map[string]interface{}{"url": "https://example.com"})
	require.NoError(t, err)
	require.Contains(t, out, "Jina selected")
}
