package runtime

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	mcptools "github.com/tingly-dev/tingly-box/internal/mcp/tools"
	"github.com/tingly-dev/tingly-box/internal/typ"
	"github.com/tingly-dev/tingly-box/internal/webtools/webproxy"
)

// forwardProxy is a local HTTP forward proxy that answers DeepSeek calls for a
// host only it knows (deepseek.invalid), so a call only succeeds through it.
type forwardProxy struct {
	*httptest.Server
	mu    sync.Mutex
	hosts []string
	auths []string
}

func newForwardProxy(t *testing.T, name string) *forwardProxy {
	t.Helper()
	p := &forwardProxy{}
	p.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		p.hosts = append(p.hosts, r.URL.Host)
		p.auths = append(p.auths, r.Header.Get("Proxy-Authorization"))
		p.mu.Unlock()
		if r.URL.Path == "/v1/tools/fetch" {
			fmt.Fprintf(w, `{"title":"Page","content":"fetched via %s"}`, name)
			return
		}
		fmt.Fprintf(w, `{"results":[{"title":"R","url":"https://example.com","summary":"searched via %s"}]}`, name)
	}))
	t.Cleanup(p.Close)
	return p
}

func (p *forwardProxy) seen() ([]string, []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.hosts...), append([]string(nil), p.auths...)
}

// TestWebtoolsUseConfiguredProxy runs the real mcp-builtin subprocess and
// proves its requests leave through the configured proxy: global mode follows
// the System proxy (and a change of it restarts the process), custom mode uses
// its own URL with credentials, and the no-proxy list bypasses it.
func TestWebtoolsUseConfiguredProxy(t *testing.T) {
	for _, key := range []string{"HTTP_PROXY", "HTTPS_PROXY", "http_proxy", "https_proxy", "NO_PROXY", "no_proxy"} {
		t.Setenv(key, "")
	}
	bin := buildBuiltinWebtools(t)
	first := newForwardProxy(t, "first")
	second := newForwardProxy(t, "second")
	custom := newForwardProxy(t, "custom")

	cfg := deepseekWebtoolsConfig(bin, "http://deepseek.invalid", "direct-key")
	env := cfg.Sources[0].Env
	env[webproxy.EnvMode] = webproxy.ModeGlobal
	global := "http://g:gpass@" + first.Listener.Addr().String()
	var globalMu sync.Mutex
	r := NewRuntime(func() *typ.MCPRuntimeConfig { return cfg })
	r.SetWebToolGlobalProxy(func() string { globalMu.Lock(); defer globalMu.Unlock(); return global })
	defer r.Close()
	ctx := typ.WithRuleFlags(context.Background(), bothWebTools)
	search := NormalizeToolName(mcptools.ServerWebtoolsSourceID, mcptools.BuiltinWebSearchToolName)
	fetch := NormalizeToolName(mcptools.ServerWebtoolsSourceID, mcptools.BuiltinWebFetchToolName)

	// Global mode: search and fetch both go through the System proxy, with its credentials.
	out, err := r.CallTool(ctx, search, `{"query":"go"}`)
	require.NoError(t, err)
	require.False(t, out.IsError, out.FirstText())
	require.Contains(t, out.FirstText(), "searched via first")
	out, err = r.CallTool(ctx, fetch, `{"url":"https://go.dev"}`)
	require.NoError(t, err)
	require.Contains(t, out.FirstText(), "fetched via first")
	hosts, auths := first.seen()
	require.Equal(t, []string{"deepseek.invalid", "deepseek.invalid"}, hosts)
	require.Equal(t, "Basic "+base64.StdEncoding.EncodeToString([]byte("g:gpass")), auths[0])

	// Changing the System proxy restarts the process on the next call.
	globalMu.Lock()
	global = "http://" + second.Listener.Addr().String()
	globalMu.Unlock()
	out, err = r.CallTool(ctx, search, `{"query":"go"}`)
	require.NoError(t, err)
	require.Contains(t, out.FirstText(), "searched via second")

	// Global mode with no System proxy fails with an actionable error, never direct.
	globalMu.Lock()
	global = ""
	globalMu.Unlock()
	out, callErr := r.CallTool(ctx, search, `{"query":"go"}`)
	text := ""
	if callErr != nil {
		text = callErr.Error()
	} else {
		text = out.FirstText()
	}
	require.Contains(t, text, "no global proxy is set")

	// Custom mode: its own proxy and credentials; the password never shows in errors.
	env[webproxy.EnvMode] = webproxy.ModeCustom
	env[webproxy.EnvURL] = "http://alice:s3cret@" + custom.Listener.Addr().String()
	r.Reconcile(context.Background())
	out, err = r.CallTool(ctx, fetch, `{"url":"https://go.dev"}`)
	require.NoError(t, err)
	require.Contains(t, out.FirstText(), "fetched via custom")
	_, auths = custom.seen()
	require.Equal(t, "Basic "+base64.StdEncoding.EncodeToString([]byte("alice:s3cret")), auths[0])

	// The no-proxy list sends deepseek.invalid direct, where it does not resolve.
	env[webproxy.EnvNoProxy] = "deepseek.invalid"
	r.Reconcile(context.Background())
	out, callErr = r.CallTool(ctx, fetch, `{"url":"https://go.dev"}`)
	if callErr == nil {
		require.True(t, out.IsError, "a bypassed proxy must reach the unresolvable host directly and fail")
		require.NotContains(t, out.FirstText(), "s3cret")
	}
	hosts, _ = custom.seen()
	require.Len(t, hosts, 1, "no-proxy host must not reach the proxy")
}

func TestInjectWebGlobalProxyOnlyInGlobalMode(t *testing.T) {
	r := &Runtime{}
	r.SetWebToolGlobalProxy(func() string { return "http://global:1" })
	env := map[string]string{webproxy.EnvMode: webproxy.ModeCustom, webproxy.EnvGlobalURL: "stale"}
	r.injectWebGlobalProxy(env)
	require.Equal(t, "stale", env[webproxy.EnvGlobalURL], "other modes are untouched")
	env = map[string]string{webproxy.EnvMode: webproxy.ModeGlobal, webproxy.EnvGlobalURL: "stale"}
	r.injectWebGlobalProxy(env)
	require.Equal(t, "http://global:1", env[webproxy.EnvGlobalURL])
	r.SetWebToolGlobalProxy(func() string { return "" })
	r.injectWebGlobalProxy(env)
	_, has := env[webproxy.EnvGlobalURL]
	require.False(t, has, "a stored value never stands in for the System proxy")
}
