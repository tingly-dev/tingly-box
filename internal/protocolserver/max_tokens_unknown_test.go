package protocolserver

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/internal/catalog"
	"github.com/tingly-dev/tingly-box/internal/client"
	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/loadbalance"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/routing"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// maxTokensRouterOpts configures newMaxTokensRouter. Zero values are the
// "unknown model, no fallback cap" case: no catalog template matches the
// provider and the server settings leave the fallback cap off.
type maxTokensRouterOpts struct {
	// catalogJSON, when non-empty, is written to a file:// registry and loaded
	// into the handler's TemplateManager. Its template must declare the
	// provider's canonical_domain (127.0.0.1 for an httptest upstream).
	catalogJSON string
	// fallbackCap is the unknown_model_max_tokens setting (0 = disabled).
	fallbackCap int
}

// newMaxTokensRouter builds a real gateway stack around one OpenAI-style
// provider whose APIBase is upstreamURL, routing requestModel to
// upstreamModel under the openai scenario. It returns the gin engine the
// client posts to.
func newMaxTokensRouter(t *testing.T, upstreamURL, requestModel, upstreamModel string, opts maxTokensRouterOpts) *gin.Engine {
	t.Helper()
	loadbalance.DefaultBreakerStore().Reset()
	// The catalog manager's cache path is <home>/.tingly-box; keep the test off
	// the real home directory.
	t.Setenv("HOME", t.TempDir())

	cfg, err := config.NewConfig(
		config.WithConfigDir(t.TempDir()),
		config.WithDisableMigration(),
		config.WithDisableBuiltIn(),
	)
	require.NoError(t, err)
	if opts.fallbackCap > 0 {
		require.NoError(t, cfg.SetUnknownModelMaxTokens(opts.fallbackCap))
	}

	providerID := "prov-max-tokens"
	require.NoError(t, cfg.AddProvider(&typ.Provider{
		UUID: providerID, Name: "prov-max-tokens", Enabled: true,
		AuthType: typ.AuthTypeAPIKey, Token: "test-key",
		APIStyle: protocol.APIStyleOpenAI,
		APIBase:  upstreamURL + "/v1",
	}))
	require.NoError(t, cfg.AddRule(typ.Rule{
		Scenario: typ.ScenarioOpenAI, RequestModel: requestModel, Active: true,
		Services: []*loadbalance.Service{{Provider: providerID, Model: upstreamModel, Active: true}},
	}))

	var tm *catalog.ProviderCatalogManager
	if opts.catalogJSON != "" {
		catalogPath := filepath.Join(t.TempDir(), "catalog.json")
		require.NoError(t, os.WriteFile(catalogPath, []byte(opts.catalogJSON), 0o644))
		tm = catalog.NewProviderCatalogManager(catalog.WithGitHubURL("file://" + catalogPath))
		require.NoError(t, tm.Initialize(context.Background()))
	}

	hm := loadbalance.NewHealthMonitor(loadbalance.HealthMonitorConfig{ProbeEnabled: false})
	lb := NewLoadBalancer(cfg, routing.NewHealthFilter(hm))
	ph := NewHandler(ProtocolHandlerDeps{
		Config:          cfg,
		ClientPool:      client.NewClientPool(),
		RoutingSelector: routing.NewSimpleSelector(routing.NewServiceSelector(cfg, NewAffinityStore(0), lb)),
		LoadBalancer:    lb,
		HealthMonitor:   hm,
		TemplateManager: tm,
	})

	engine := gin.New()
	ph.RegisterRoutes(engine, func(c *gin.Context) { c.Set(constant.CtxKeyAuthKind, constant.AuthKindGlobalModelToken); c.Next() })
	return engine
}

// newChatBodyRecordingUpstream serves a minimal Chat Completions response and
// records the JSON body of the last request it received.
func newChatBodyRecordingUpstream(t *testing.T) (*httptest.Server, func() map[string]any) {
	t.Helper()
	var mu sync.Mutex
	var lastBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		var decoded map[string]any
		require.NoError(t, json.Unmarshal(body, &decoded))
		mu.Lock()
		lastBody = decoded
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":      "chatcmpl-max-tokens",
			"object":  "chat.completion",
			"created": 1,
			"model":   decoded["model"],
			"choices": []map[string]any{{
				"index": 0,
				"message": map[string]any{
					"role":    "assistant",
					"content": "ok",
				},
				"finish_reason": "stop",
			}},
			"usage": map[string]any{"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2},
		})
	}))
	t.Cleanup(srv.Close)
	return srv, func() map[string]any {
		mu.Lock()
		defer mu.Unlock()
		return lastBody
	}
}

// TestChatMaxTokensUnknownModelPassesThrough is the #2842 regression: a model
// the provider catalog does not know must not be silently capped at 8192. The
// client's max_tokens reaches the upstream untouched.
func TestChatMaxTokensUnknownModelPassesThrough(t *testing.T) {
	gin.SetMode(gin.TestMode)
	upstream, lastBody := newChatBodyRecordingUpstream(t)
	// No catalog template matches this provider: the model's limit is unknown.
	router := newMaxTokensRouter(t, upstream.URL, "client-model", "custom-model", maxTokensRouterOpts{})

	body := `{"model":"client-model","messages":[{"role":"user","content":"hi"}],"max_tokens":128000}`
	req := httptest.NewRequest(http.MethodPost, "/tingly/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	require.Equal(t, http.StatusOK, w.Code, "body: %s", w.Body.String())
	require.EqualValues(t, 128000, lastBody()["max_tokens"],
		"upstream must receive the client's max_tokens when the catalog does not know the model")
}

// TestChatMaxTokensKnownModelIsCapped is the control: when the catalog does
// know the model's MaxOutput, the upstream-bound request is still capped.
func TestChatMaxTokensKnownModelIsCapped(t *testing.T) {
	gin.SetMode(gin.TestMode)
	upstream, lastBody := newChatBodyRecordingUpstream(t)
	const registry = `{
		"version": "test",
		"providers": {
			"test-upstream": {
				"id": "test-upstream",
				"name": "Test Upstream",
				"canonical_domain": "127.0.0.1",
				"api_style": "openai",
				"models": [{"id": "known-model", "max_output": 4096}]
			}
		}
	}`
	router := newMaxTokensRouter(t, upstream.URL, "client-model", "known-model", maxTokensRouterOpts{catalogJSON: registry})

	body := `{"model":"client-model","messages":[{"role":"user","content":"hi"}],"max_tokens":128000}`
	req := httptest.NewRequest(http.MethodPost, "/tingly/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	require.Equal(t, http.StatusOK, w.Code, "body: %s", w.Body.String())
	require.EqualValues(t, 4096, lastBody()["max_tokens"],
		"a catalog-known MaxOutput must still cap the upstream request")
}

// TestChatMaxTokensUnknownModelFallbackCap pins the opt-in conservative
// policy: with unknown_model_max_tokens set, an unknown model is capped at
// that value instead of passing the client's value through.
func TestChatMaxTokensUnknownModelFallbackCap(t *testing.T) {
	gin.SetMode(gin.TestMode)
	upstream, lastBody := newChatBodyRecordingUpstream(t)
	router := newMaxTokensRouter(t, upstream.URL, "client-model", "custom-model", maxTokensRouterOpts{fallbackCap: 20000})

	body := `{"model":"client-model","messages":[{"role":"user","content":"hi"}],"max_tokens":128000}`
	req := httptest.NewRequest(http.MethodPost, "/tingly/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	require.Equal(t, http.StatusOK, w.Code, "body: %s", w.Body.String())
	require.EqualValues(t, 20000, lastBody()["max_tokens"],
		"the configured fallback cap applies only when the catalog does not know the model")
}
