package webtools

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/internal/webtools/deepseek"
	"github.com/tingly-dev/tingly-box/internal/webtools/duckduckgo"
	"github.com/tingly-dev/tingly-box/internal/webtools/jina"
	"github.com/tingly-dev/tingly-box/internal/webtools/keenable"
	"github.com/tingly-dev/tingly-box/internal/webtools/serper"
	"maps"
)

func TestBackendNameSelection(t *testing.T) {
	cases := []struct {
		name    string
		tool    string
		env     map[string]string
		want    string
		wantErr bool
	}{
		{"search default", ToolWebSearch, nil, BackendDeepSeek, false},
		{"fetch default", ToolWebFetch, nil, BackendDeepSeek, false},
		{"search auto", ToolWebSearch, map[string]string{"WEB_SEARCH_BACKEND": "auto"}, BackendDeepSeek, false},
		{"fetch auto", ToolWebFetch, map[string]string{"WEB_FETCH_BACKEND": "auto"}, BackendDeepSeek, false},
		{"search explicit deepseek with token", ToolWebSearch, map[string]string{"WEB_SEARCH_BACKEND": "deepseek", "DEEPSEEK_API_KEY": "k"}, BackendDeepSeek, false},
		// A missing DeepSeek token is not a selection error: the tool stays
		// selectable and fails on use. This is what keeps it injectable.
		{"search explicit deepseek no token", ToolWebSearch, map[string]string{"WEB_SEARCH_BACKEND": "deepseek"}, BackendDeepSeek, false},
		{"search serper", ToolWebSearch, map[string]string{"WEB_SEARCH_BACKEND": "serper"}, BackendSerper, false},
		{"search keenable", ToolWebSearch, map[string]string{"WEB_SEARCH_BACKEND": "Keenable"}, BackendKeenable, false},
		{"search duckduckgo", ToolWebSearch, map[string]string{"WEB_SEARCH_BACKEND": " DuckDuckGo "}, BackendDuckDuckGo, false},
		{"fetch duckduckgo invalid", ToolWebFetch, map[string]string{"WEB_FETCH_BACKEND": "duckduckgo"}, "", true},
		{"fetch keenable invalid", ToolWebFetch, map[string]string{"WEB_FETCH_BACKEND": "keenable"}, "", true},
		// A Keenable key alone never changes the default.
		{"search keenable key only", ToolWebSearch, map[string]string{"KEENABLE_API_KEY": "k"}, BackendDeepSeek, false},
		{"fetch jina", ToolWebFetch, map[string]string{"WEB_FETCH_BACKEND": "jina"}, BackendJina, false},
		{"fetch serper invalid", ToolWebFetch, map[string]string{"WEB_FETCH_BACKEND": "serper"}, "", true},
		{"search invalid", ToolWebSearch, map[string]string{"WEB_SEARCH_BACKEND": "bogus"}, "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := BackendName(tc.env, tc.tool)
			if tc.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, tc.want, got)
		})
	}
}

func TestReady(t *testing.T) {
	cases := []struct {
		name string
		tool string
		env  map[string]string
		want bool
	}{
		// DeepSeek is the default and never a hard readiness gate.
		{"search default not gated", ToolWebSearch, nil, true},
		{"fetch default not gated", ToolWebFetch, nil, true},
		{"search serper no key", ToolWebSearch, map[string]string{"WEB_SEARCH_BACKEND": "serper"}, false},
		{"search serper with key", ToolWebSearch, map[string]string{"WEB_SEARCH_BACKEND": "serper", "SERPER_API_KEY": "k"}, true},
		{"search keenable no key", ToolWebSearch, map[string]string{"WEB_SEARCH_BACKEND": "keenable"}, false},
		{"search keenable with key", ToolWebSearch, map[string]string{"WEB_SEARCH_BACKEND": "keenable", "KEENABLE_API_KEY": "k"}, true},
		{"search duckduckgo needs no key", ToolWebSearch, map[string]string{"WEB_SEARCH_BACKEND": "duckduckgo"}, true},
		{"fetch jina always ready", ToolWebFetch, map[string]string{"WEB_FETCH_BACKEND": "jina"}, true},
		// Explicit DeepSeek without a token is still ready (not gated); it errors
		// on use rather than disappearing from injection.
		{"search explicit deepseek no token", ToolWebSearch, map[string]string{"WEB_SEARCH_BACKEND": "deepseek"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, Ready(tc.env, tc.tool))
		})
	}
}

func TestKeyState(t *testing.T) {
	cases := []struct {
		name string
		tool string
		env  map[string]string
		want string
	}{
		// Unlike Ready, a DeepSeek backend without a token reports the missing key.
		{"search default no token", ToolWebSearch, nil, StateNeedsKey},
		{"fetch default no token", ToolWebFetch, map[string]string{"DEEPSEEK_API_KEY": "  "}, StateNeedsKey},
		{"deepseek with token", ToolWebFetch, map[string]string{"DEEPSEEK_API_KEY": "k"}, StateReady},
		{"serper no key", ToolWebSearch, map[string]string{"WEB_SEARCH_BACKEND": "serper", "DEEPSEEK_API_KEY": "k"}, StateNeedsKey},
		{"serper with key", ToolWebSearch, map[string]string{"WEB_SEARCH_BACKEND": "serper", "SERPER_API_KEY": "k"}, StateReady},
		{"keenable no key", ToolWebSearch, map[string]string{"WEB_SEARCH_BACKEND": "keenable", "SERPER_API_KEY": "k"}, StateNeedsKey},
		{"keenable with key", ToolWebSearch, map[string]string{"WEB_SEARCH_BACKEND": "keenable", "KEENABLE_API_KEY": "k"}, StateReady},
		{"duckduckgo needs nothing", ToolWebSearch, map[string]string{"WEB_SEARCH_BACKEND": "duckduckgo"}, StateReady},
		{"jina key is optional", ToolWebFetch, map[string]string{"WEB_FETCH_BACKEND": "jina"}, StateReady},
		{"jina with key", ToolWebFetch, map[string]string{"WEB_FETCH_BACKEND": "jina", "JINA_API_KEY": "k"}, StateReady},
		{"invalid backend", ToolWebFetch, map[string]string{"WEB_FETCH_BACKEND": "serper"}, StateInvalidBackend},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, KeyState(tc.env, tc.tool))
		})
	}
	require.Equal(t, []string{BackendDeepSeek, BackendSerper, BackendKeenable, BackendDuckDuckGo}, Backends(ToolWebSearch))
	require.Equal(t, "", KeyEnv(BackendDuckDuckGo))
	require.Equal(t, []string{BackendDeepSeek, BackendJina}, Backends(ToolWebFetch))
	require.Equal(t, "JINA_API_KEY", KeyEnv(BackendJina))
	require.True(t, KeyOptional(BackendJina))
	require.False(t, KeyOptional(BackendSerper))
	require.Equal(t, "KEENABLE_API_KEY", KeyEnv(BackendKeenable))
}

func TestResolveReturnsSelectedBackendName(t *testing.T) {
	cases := []struct {
		tool string
		env  map[string]string
		want string
	}{
		{ToolWebSearch, nil, BackendDeepSeek},
		{ToolWebSearch, map[string]string{"WEB_SEARCH_BACKEND": "serper"}, BackendSerper},
		{ToolWebSearch, map[string]string{"WEB_SEARCH_BACKEND": "keenable"}, BackendKeenable},
		{ToolWebSearch, map[string]string{"WEB_SEARCH_BACKEND": "duckduckgo"}, BackendDuckDuckGo},
		{ToolWebFetch, map[string]string{"WEB_FETCH_BACKEND": "jina"}, BackendJina},
	}
	for _, tc := range cases {
		backend, err := Resolve(tc.env, tc.tool)
		require.NoError(t, err)
		require.Equal(t, tc.want, backend.Name())
	}
}

func TestDefinitions(t *testing.T) {
	defs := Definitions()
	require.Len(t, defs, 2)
	byName := map[string]ToolDefinition{}
	for _, d := range defs {
		byName[d.Name] = d
	}
	search, ok := byName[ToolWebSearch]
	require.True(t, ok)
	require.Equal(t, []string{"query"}, search.InputSchema["required"])
	props := search.InputSchema["properties"].(map[string]any)
	for _, field := range []string{"count", "need_content", "ori_question", "query", "allowed_domains", "blocked_domains"} {
		require.Contains(t, props, field, "search schema missing %s", field)
	}

	fetch, ok := byName[ToolWebFetch]
	require.True(t, ok)
	require.Equal(t, []string{"url"}, fetch.InputSchema["required"])
}

// TestCallDeepSeekDispatch exercises the default-backend execution path: env
// carries a direct token and a loopback base, and Call routes search/fetch to
// the DeepSeek backend with the shared token.
func TestCallDeepSeekDispatch(t *testing.T) {
	var auths []string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auths = append(auths, r.Header.Get("Authorization"))
		if r.URL.Path == "/v1/tools/search" {
			fmt.Fprint(w, `{"results":[{"title":"Go","url":"https://go.dev","summary":"DeepSeek summary"}]}`)
			return
		}
		fmt.Fprint(w, `{"title":"Go","content":"Markdown page"}`)
	}))
	defer upstream.Close()
	env := map[string]string{
		"DEEPSEEK_API_KEY": "deepseek-key", "DEEPSEEK_BASE_URL": upstream.URL,
		"WEB_SEARCH_BACKEND": "deepseek", "WEB_FETCH_BACKEND": "deepseek",
	}
	out, err := Call(context.Background(), env, ToolWebSearch, map[string]any{"query": "golang"})
	require.NoError(t, err)
	require.Contains(t, out, "DeepSeek summary")
	out, err = Call(context.Background(), env, ToolWebFetch, map[string]any{"url": "https://go.dev"})
	require.NoError(t, err)
	require.Contains(t, out, "Markdown page")
	require.Equal(t, []string{"Bearer deepseek-key", "Bearer deepseek-key"}, auths)
}

func TestCallMissingTokenFailsWithoutRequest(t *testing.T) {
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		fmt.Fprint(w, `{"results":[]}`)
	}))
	defer upstream.Close()
	// Whether the backend is unset (default DeepSeek) or explicitly DeepSeek, a
	// missing token is not a readiness gate: the call fails with an actionable
	// error and never reaches the upstream.
	for _, env := range []map[string]string{
		{"DEEPSEEK_BASE_URL": upstream.URL},
		{"DEEPSEEK_BASE_URL": upstream.URL, "WEB_SEARCH_BACKEND": "deepseek"},
	} {
		_, err := Call(context.Background(), env, ToolWebSearch, map[string]any{"query": "x"})
		require.Error(t, err)
		require.Contains(t, err.Error(), "token")
	}
	require.Zero(t, calls)
}

// TestResolveAppliesProxyToEveryBackend: each backend gets the proxy transport
// env selects, none keeps the default client, and an unusable choice fails.
func TestResolveAppliesProxyToEveryBackend(t *testing.T) {
	proxied := map[string]string{
		"WEB_PROXY_MODE": "custom", "WEB_PROXY_URL": "http://proxy.test:3128",
		"SERPER_API_KEY": "k", "KEENABLE_API_KEY": "k", "DEEPSEEK_API_KEY": "k",
	}
	transportOf := func(b Backend) http.RoundTripper {
		switch v := b.(type) {
		case *deepseek.Service:
			return v.Transport
		case *serper.Backend:
			return v.Transport
		case *keenable.Backend:
			return v.Transport
		case *jina.Backend:
			return v.Transport
		case *duckduckgo.Backend:
			return v.Transport
		}
		t.Fatalf("unknown backend %T", b)
		return nil
	}
	for _, c := range []struct{ tool, key, backend string }{
		{ToolWebSearch, "WEB_SEARCH_BACKEND", BackendDeepSeek},
		{ToolWebSearch, "WEB_SEARCH_BACKEND", BackendSerper},
		{ToolWebSearch, "WEB_SEARCH_BACKEND", BackendKeenable},
		{ToolWebSearch, "WEB_SEARCH_BACKEND", BackendDuckDuckGo},
		{ToolWebFetch, "WEB_FETCH_BACKEND", BackendJina},
	} {
		env := maps.Clone(proxied)
		env[c.key] = c.backend
		b, err := Resolve(env, c.tool)
		require.NoError(t, err)
		require.NotNil(t, transportOf(b), c.backend)
		env["WEB_PROXY_MODE"] = "none"
		b, err = Resolve(env, c.tool)
		require.NoError(t, err)
		require.Nil(t, transportOf(b), c.backend)
	}
	_, err := Call(context.Background(), map[string]string{"WEB_PROXY_MODE": "global", "DEEPSEEK_API_KEY": "k"}, ToolWebFetch, map[string]any{"url": "https://go.dev"})
	require.ErrorContains(t, err, "no global proxy")
}
