package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/internal/webtools"
	"github.com/tingly-dev/tingly-box/internal/webtools/webproxy"
)

func TestWebToolProxySetupStoresAndRedacts(t *testing.T) {
	r, cfg := webToolSetupFixture(t, map[string]string{"DEEPSEEK_API_KEY": testDeepSeekKey})
	cfg.HTTPTransport.GlobalProxyURL = "http://g:gpass@global.corp:3128"

	setup := decodeSetup(t, managementRequest(t, r, "GET", "/setup", "", 200).Body.Bytes())
	require.Equal(t, WebToolProxy{Mode: "none", GlobalURL: "http://g:***@global.corp:3128"}, setup.Proxy)

	w := managementRequest(t, r, "PUT", "/setup", `{"proxy":{"mode":"custom","url":" socks5://alice:s3cret@proxy.lan:1080 ","no_proxy":"internal.lan, .corp"}}`, 200)
	require.NotContains(t, w.Body.String(), "s3cret")
	require.NotContains(t, w.Body.String(), "gpass")
	setup = decodeSetup(t, w.Body.Bytes())
	require.Equal(t, "custom", setup.Proxy.Mode)
	require.Equal(t, "socks5://alice:***@proxy.lan:1080", setup.Proxy.URL)
	require.Equal(t, "internal.lan,.corp", setup.Proxy.NoProxy)
	env := storedWebtoolsEnv(t, cfg)
	require.Equal(t, "socks5://alice:s3cret@proxy.lan:1080", env[webproxy.EnvURL])
	require.Equal(t, "custom", env[webproxy.EnvMode])

	// The redacted URL sent back (here with a new port) keeps the stored password.
	managementRequest(t, r, "PUT", "/setup", `{"proxy":{"url":"socks5://alice:***@proxy.lan:1081"}}`, 200)
	require.Equal(t, "socks5://alice:s3cret@proxy.lan:1081", storedWebtoolsEnv(t, cfg)[webproxy.EnvURL])

	// Global mode keeps the custom URL for later; none clears only the mode.
	managementRequest(t, r, "PUT", "/setup", `{"proxy":{"mode":"global"}}`, 200)
	require.Equal(t, "global", storedWebtoolsEnv(t, cfg)[webproxy.EnvMode])
	require.NotContains(t, storedWebtoolsEnv(t, cfg), webproxy.EnvGlobalURL, "the System proxy is never copied into the source")
	managementRequest(t, r, "PUT", "/setup", `{"proxy":{"mode":"none","no_proxy":""}}`, 200)
	env = storedWebtoolsEnv(t, cfg)
	require.NotContains(t, env, webproxy.EnvMode)
	require.NotContains(t, env, webproxy.EnvNoProxy)
	require.Contains(t, env, webproxy.EnvURL)

	for _, bad := range []string{
		`{"proxy":{"mode":"sometimes"}}`,
		`{"proxy":{"mode":"custom","url":"ftp://proxy:21"}}`,
		`{"proxy":{"mode":"custom","url":""}}`,
		`{"proxy":{"no_proxy":"bad;host"}}`,
	} {
		managementRequest(t, r, "PUT", "/setup", bad, 400)
	}
	require.Equal(t, "socks5://alice:s3cret@proxy.lan:1081", storedWebtoolsEnv(t, cfg)[webproxy.EnvURL], "a rejected save changes nothing")
}

func TestMCPConfigMasksProxyPasswordAndKeepsItOnEcho(t *testing.T) {
	r, cfg := webToolSetupFixture(t, map[string]string{webproxy.EnvMode: "custom", webproxy.EnvURL: "http://alice:s3cret@proxy:8080"})
	got := managementRequest(t, r, "GET", "/config", "", 200).Body.String()
	require.NotContains(t, got, "s3cret")
	managementRequest(t, r, "PATCH", "/sources/server-webtools", `{"env":{"WEB_PROXY_URL":"__set__","WEB_PROXY_MODE":"custom"}}`, 200)
	require.Equal(t, "http://alice:s3cret@proxy:8080", storedWebtoolsEnv(t, cfg)[webproxy.EnvURL])
}

// recordingProxy is a local HTTP forward proxy that answers every request
// itself and records the requested host.
func recordingProxy(t *testing.T) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var hosts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hosts = append(hosts, r.URL.Host+" "+r.Header.Get("Proxy-Authorization"))
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(srv.Close)
	return srv, func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), hosts...) }
}

func TestWebToolProxyTestFetchesThroughCandidate(t *testing.T) {
	r, cfg := webToolSetupFixture(t, map[string]string{"DEEPSEEK_API_KEY": testDeepSeekKey})
	r.POST("/proxy/test", (&Handler{cfg: cfg}).TestWebToolProxy)
	webProxyProbeURL = "http://probe.invalid/"
	t.Cleanup(func() { webProxyProbeURL = "https://example.com/" })
	proxy, seen := recordingProxy(t)
	addr := proxy.Listener.Addr().String()

	decode := func(body []byte) WebToolProxyTestResponse {
		var resp WebToolProxyTestResponse
		require.NoError(t, json.Unmarshal(body, &resp))
		return resp
	}

	// A typed (unsaved) custom proxy with credentials carries the probe.
	w := managementRequest(t, r, "POST", "/proxy/test", fmt.Sprintf(`{"proxy":{"mode":"custom","url":"http://alice:s3cret@%s"}}`, addr), 200)
	require.NotContains(t, w.Body.String(), "s3cret")
	resp := decode(w.Body.Bytes())
	require.True(t, resp.Success, resp.Error)
	require.Equal(t, http.StatusNoContent, resp.StatusCode)
	require.Equal(t, "http://alice:***@"+addr, resp.Via)
	require.Equal(t, []string{"probe.invalid Basic YWxpY2U6czNjcmV0"}, seen())
	require.NotContains(t, storedWebtoolsEnv(t, cfg), webproxy.EnvURL, "a test never saves")

	// Global mode uses the System proxy; without one it says so instead of going direct.
	resp = decode(managementRequest(t, r, "POST", "/proxy/test", `{"proxy":{"mode":"global"}}`, 200).Body.Bytes())
	require.False(t, resp.Success)
	require.Contains(t, resp.Error, "no global proxy is set")
	cfg.HTTPTransport.GlobalProxyURL = "http://" + addr
	resp = decode(managementRequest(t, r, "POST", "/proxy/test", `{"proxy":{"mode":"global"}}`, 200).Body.Bytes())
	require.True(t, resp.Success, resp.Error)
	require.Len(t, seen(), 2)

	// An unreachable proxy fails without echoing its password.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	dead := ln.Addr().String()
	ln.Close()
	w = managementRequest(t, r, "POST", "/proxy/test", fmt.Sprintf(`{"proxy":{"mode":"custom","url":"http://alice:s3cret@%s"}}`, dead), 200)
	require.NotContains(t, w.Body.String(), "s3cret")
	require.False(t, decode(w.Body.Bytes()).Success)

	managementRequest(t, r, "POST", "/proxy/test", `{"proxy":{"mode":"custom","url":"nope"}}`, 400)
}

func TestWebToolTestUsesCandidateProxy(t *testing.T) {
	r, cfg := webToolSetupFixture(t, map[string]string{"DEEPSEEK_API_KEY": testDeepSeekKey})
	cfg.HTTPTransport.GlobalProxyURL = "http://global:3128"
	var seen map[string]string
	webToolTestCall = func(_ context.Context, env map[string]string, _ string, _ map[string]any) (string, error) {
		seen = env
		return "ok", nil
	}
	t.Cleanup(func() { webToolTestCall = webtools.Call })

	managementRequest(t, r, "POST", "/test", `{"tool":"mcp_web_fetch","proxy":{"mode":"global"}}`, 200)
	require.Equal(t, "global", seen[webproxy.EnvMode])
	require.Equal(t, "http://global:3128", seen[webproxy.EnvGlobalURL])
	managementRequest(t, r, "POST", "/test", `{"tool":"mcp_web_fetch","proxy":{"mode":"custom","url":"http://c:1"}}`, 200)
	require.Equal(t, "http://c:1", seen[webproxy.EnvURL])
	require.NotContains(t, seen, webproxy.EnvGlobalURL)
	require.NotContains(t, storedWebtoolsEnv(t, cfg), webproxy.EnvMode)
}
