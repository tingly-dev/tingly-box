package protocolserver

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/internal/config"
)

func seedAmpLocalKey(t *testing.T, url, key string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	path := filepath.Join(home, ".local", "share", "amp", "secrets.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
	require.NoError(t, os.WriteFile(path, []byte(`{"apiKey@`+url+`":"`+key+`"}`), 0600))
}

func ampTestConfig() *config.Config {
	cfg := &config.Config{}
	cfg.ServerListenHost = "127.0.0.1"
	cfg.ServerPort = 12580
	return cfg
}

func TestAmpProviderRoutesRegistered(t *testing.T) {
	gin.SetMode(gin.TestMode)
	seedAmpLocalKey(t, "http://127.0.0.1:12580", "sgamp_expected")
	engine := gin.New()
	ph := NewHandler(ProtocolHandlerDeps{Config: ampTestConfig()})
	ph.RegisterRoutes(engine, func(c *gin.Context) { c.Next() })

	want := []string{
		"POST /api/provider/:provider/v1/messages",
		"POST /api/provider/:provider/v1/messages/count_tokens",
		"POST /api/provider/:provider/v1/chat/completions",
		"POST /api/provider/:provider/v1/responses",
		"GET /api/provider/:provider/v1/models",
		"POST /api/provider/:provider/v1beta/models/*rest",
		"GET /api/user",
		"GET /api/user/*rest",
		"GET /api/threads",
		"GET /api/threads/*rest",
	}
	registered := map[string]bool{}
	for _, r := range engine.Routes() {
		registered[r.Method+" "+r.Path] = true
	}
	for _, route := range want {
		assert.True(t, registered[route], "missing route %s; got %v", route, registered)
	}
}

func TestAmpLocalAuth(t *testing.T) {
	gin.SetMode(gin.TestMode)
	seedAmpLocalKey(t, "http://127.0.0.1:12580", "sgamp_expected")
	ph := NewHandler(ProtocolHandlerDeps{Config: ampTestConfig()})
	engine := gin.New()
	engine.GET("/probe", ph.ampLocalAuth, func(c *gin.Context) { c.Status(http.StatusOK) })

	probe := func(auth string) int {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/probe", nil)
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		engine.ServeHTTP(w, req)
		return w.Code
	}

	assert.Equal(t, http.StatusUnauthorized, probe("Bearer wrong"))
	assert.Equal(t, http.StatusUnauthorized, probe("wrong"))
	assert.Equal(t, http.StatusOK, probe("Bearer sgamp_expected"))
	// Auth schemes are case-insensitive.
	assert.Equal(t, http.StatusOK, probe("bearer sgamp_expected"))
}

func TestAmpLocalAuth_AcceptsRequestOriginKey(t *testing.T) {
	gin.SetMode(gin.TestMode)
	// Only the address the request reached us at has a key (a manual amp.url).
	seedAmpLocalKey(t, "http://example.com", "sgamp_origin")
	ph := NewHandler(ProtocolHandlerDeps{Config: ampTestConfig()})
	engine := gin.New()
	engine.GET("/probe", ph.ampLocalAuth, func(c *gin.Context) { c.Status(http.StatusOK) })

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/probe", nil) // Host: example.com
	req.Header.Set("Authorization", "Bearer sgamp_origin")
	engine.ServeHTTP(w, req)
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestAmpLocalAuth_Unconfigured(t *testing.T) {
	gin.SetMode(gin.TestMode)
	seedAmpLocalKey(t, "http://127.0.0.1:12580", "") // no local entry for this URL
	ph := NewHandler(ProtocolHandlerDeps{Config: ampTestConfig()})
	engine := gin.New()
	engine.GET("/probe", ph.ampLocalAuth, func(c *gin.Context) { c.Status(http.StatusOK) })

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/probe", nil)
	req.Header.Set("Authorization", "Bearer sgamp_expected")
	engine.ServeHTTP(w, req)
	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
}

func TestAmpManagementProxy(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var gotPath, gotQuery, gotAuth, gotHost string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery, gotAuth, gotHost = r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization"), r.Host
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer upstream.Close()

	engine := gin.New()
	ph := NewHandler(ProtocolHandlerDeps{AmpUpstreamURL: upstream.URL})
	ph.RegisterRoutes(engine, func(c *gin.Context) { c.Next() })

	srv := httptest.NewServer(engine)
	defer srv.Close()
	// The account passthrough is not an open relay: only the Amp key stored
	// for this gateway (here, the address the request reached) is accepted.
	seedAmpLocalKey(t, srv.URL, "sgamp_client")
	req, err := http.NewRequest(http.MethodGet, srv.URL+"/api/user?getUserInfo=1", nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer sgamp_client")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	require.Equal(t, http.StatusOK, resp.StatusCode, string(body))
	assert.Equal(t, "/api/user", gotPath)
	assert.Equal(t, "getUserInfo=1", gotQuery)
	assert.Equal(t, "Bearer sgamp_client", gotAuth)
	assert.Equal(t, strings.TrimPrefix(upstream.URL, "http://"), gotHost, "Host must be the upstream host")
}

func TestAmpPassthrough_RequiresLocalKey(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var forwarded bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		forwarded = true
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()

	engine := gin.New()
	ph := NewHandler(ProtocolHandlerDeps{AmpUpstreamURL: upstream.URL})
	ph.RegisterRoutes(engine, func(c *gin.Context) { c.Next() })
	srv := httptest.NewServer(engine)
	defer srv.Close()
	seedAmpLocalKey(t, srv.URL, "sgamp_client")

	// No credential: refused, nothing reaches ampcode.com.
	resp, err := http.Get(srv.URL + "/api/user")
	require.NoError(t, err)
	resp.Body.Close()
	assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
	assert.False(t, forwarded)

	// amp login must work before a key exists for this gateway, so /api/auth
	// stays open.
	resp, err = http.Get(srv.URL + "/api/auth/status")
	require.NoError(t, err)
	resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.True(t, forwarded)
}

func TestAmpGoogleProviderProxied(t *testing.T) {
	gin.SetMode(gin.TestMode)
	seedAmpLocalKey(t, "http://127.0.0.1:12580", "sgamp_expected")
	var gotPath string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()

	engine := gin.New()
	ph := NewHandler(ProtocolHandlerDeps{Config: ampTestConfig(), AmpUpstreamURL: upstream.URL})
	ph.RegisterRoutes(engine, func(c *gin.Context) { c.Next() })

	srv := httptest.NewServer(engine)
	defer srv.Close()
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/provider/google/v1beta/models/gemini-4-argon:streamGenerateContent?alt=sse", nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer sgamp_expected")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, "/api/provider/google/v1beta/models/gemini-4-argon:streamGenerateContent", gotPath)
}
