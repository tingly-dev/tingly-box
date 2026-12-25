package projects

import (
	"context"
	"encoding/base64"
	"github.com/coder/websocket"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	tbagent "github.com/tingly-dev/tingly-box/internal/agent"
	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/server/module"
	"github.com/tingly-dev/tingly-box/internal/typ"
	projectsapp "github.com/tingly-dev/tingly-box/projects"
	"github.com/tingly-dev/tingly-box/swagger"
)

func newConfig(t *testing.T) *config.Config {
	t.Helper()
	cfg, err := config.NewConfig(config.WithConfigDir(t.TempDir()))
	require.NoError(t, err)
	return cfg
}

// A project or thread with no named profile runs on the connection default.
// It must still honour the user's main Claude Code settings, or a preference
// set there (output tokens above all) never reaches the running process —
// a sandboxed thread cannot read ~/.claude/settings.json itself (#2841).
func TestThreadEnvHonorsMainClaudeSettings(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".claude"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(home, ".claude", "settings.json"),
		[]byte(`{"env":{"CLAUDE_CODE_MAX_OUTPUT_TOKENS":"64000","SOME_USER_KEY":"kept"}}`), 0o644))

	h := NewHost(newConfig(t))
	env, _ := h.ThreadEnv(context.Background())
	got := map[string]string{}
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok {
			got[k] = v
		}
	}
	assert.Equal(t, "64000", got["CLAUDE_CODE_MAX_OUTPUT_TOKENS"])
	assert.Equal(t, "kept", got["SOME_USER_KEY"])
}

// realTempDir is t.TempDir with its symlinks resolved, the way Projects
// stores a folder (on macOS /var is a link to /private/var).
func realTempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	return dir
}

// Models offers the default tier first, then every other request model the
// claude_code scenario routes, once each.
func TestHostModels(t *testing.T) {
	cfg := newConfig(t)
	require.NoError(t, cfg.AddRule(typ.Rule{UUID: "p-test", Scenario: typ.ScenarioClaudeCode, RequestModel: "team-fast", Description: "Team fast", Active: true}))
	require.NoError(t, cfg.AddRule(typ.Rule{UUID: "p-off", Scenario: typ.ScenarioClaudeCode, RequestModel: "switched-off", Active: false}))
	h := NewHost(cfg)

	models, err := h.Models(context.Background())
	require.NoError(t, err)
	require.NotEmpty(t, models)
	assert.Equal(t, tbagent.ClaudeCodeDefaultModel(cfg), models[0].ID)
	ids := map[string]int{}
	for _, m := range models {
		ids[m.ID]++
	}
	assert.Equal(t, 1, ids["team-fast"])
	assert.Zero(t, ids["switched-off"])
	for id, n := range ids {
		assert.Equal(t, 1, n, id)
	}
}

func TestHostThreadEnvPointsAtTheGateway(t *testing.T) {
	cfg := newConfig(t)
	h := NewHost(cfg)
	env, model := h.ThreadEnv(context.Background())
	assert.Equal(t, tbagent.ClaudeCodeDefaultModel(cfg), model)
	joined := strings.Join(env, "\n")
	assert.Contains(t, joined, "/tingly/claude_code")
	assert.Contains(t, joined, cfg.GetModelToken())
}

type nopHost struct{}

func (nopHost) Models(context.Context) ([]projectsapp.Model, error) { return nil, nil }
func (nopHost) ThreadEnv(context.Context) ([]string, string)        { return nil, "" }

// While the flag is off every Projects route is a 404 and nothing starts;
// once it is on, requests go through and start the runtime.
func TestGate(t *testing.T) {
	gin.SetMode(gin.TestMode)
	app, err := projectsapp.New(projectsapp.Options{Host: nopHost{}})
	require.NoError(t, err)
	t.Cleanup(func() { _ = app.Close() })

	on, starts := false, 0
	engine := gin.New()
	mgr := swagger.NewRouteManager(engine)
	module.Mount(&module.Routes{Manager: mgr}, NewHandler(app, func() bool { return on }, func() { starts++ }))

	get := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/projects", nil))
		return w
	}
	w := get()
	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.JSONEq(t, `{"error":"projects is disabled"}`, w.Body.String())
	assert.Zero(t, starts)

	on = true
	assert.Equal(t, http.StatusOK, get().Code)
	assert.Equal(t, 1, starts)
}

// A folder session continues in a terminal through tingly-box itself, so
// the terminal routes the way the web turns did.
func TestHostHandoffGoesThroughTinglyBox(t *testing.T) {
	h := NewHost(newConfig(t))
	assert.Equal(t, []string{selfExecutable(), "profile", "default"}, h.HandoffLaunch(""))
	assert.Equal(t, []string{selfExecutable(), "profile", "p1"}, h.HandoffLaunch("p1"))
}

func TestHostChecksModelTiers(t *testing.T) {
	h := NewHost(newConfig(t))
	ctx := context.Background()
	require.NoError(t, h.CheckLaunch(ctx, "", ""))
	assert.Error(t, h.CheckLaunch(ctx, "", "gpt-5"))
	assert.Error(t, h.CheckLaunch(ctx, "no-such-profile", ""))
}

// The embedded browser can have a different origin (for example behind a
// proxy or in the desktop shell), but must pass host authentication first.
func TestDirectoryBrowserRequiresAuthenticationBehindProxy(t *testing.T) {
	gin.SetMode(gin.TestMode)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	app, err := projectsapp.New(projectsapp.Options{Host: nopHost{}})
	require.NoError(t, err)
	t.Cleanup(func() { _ = app.Close() })
	engine := gin.New()
	mgr := swagger.NewRouteManager(engine)
	auth := func(c *gin.Context) {
		if c.GetHeader("Authorization") != "Bearer valid" {
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		c.Next()
	}
	module.Mount(&module.Routes{Manager: mgr, UserAuth: auth}, NewHandler(app, func() bool { return true }, nil))
	srv := httptest.NewServer(engine)
	defer srv.Close()
	for _, tc := range []struct {
		token, origin string
		status        int
	}{
		{"Bearer wrong", srv.URL, 401},
		{"Bearer valid", "https://unrelated.example", 403},
		{"Bearer valid", srv.URL, 101},
		{"Bearer valid", "wails://localhost", 101},
	} {
		conn, resp, err := websocket.Dial(t.Context(), srv.URL+"/api/v1/projects/events", &websocket.DialOptions{
			HTTPHeader:   http.Header{"Origin": {tc.origin}},
			Subprotocols: []string{"projects.v1", base64.RawURLEncoding.EncodeToString([]byte(tc.token))},
		})
		require.NotNil(t, resp)
		require.Equal(t, tc.status, resp.StatusCode)
		if tc.status == 101 {
			require.NoError(t, err)
			require.Equal(t, "projects.v1", conn.Subprotocol())
			conn.CloseNow()
		}
	}

	for _, tc := range []struct {
		token  string
		status int
	}{{"", 401}, {"Bearer valid", 200}} {
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:12580/api/v1/projects/directories", strings.NewReader(`{"path":"."}`))
		req.Header.Set("Authorization", tc.token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "https://app.example")
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		require.Equal(t, tc.status, w.Code)
		if tc.status == 200 {
			require.Contains(t, w.Body.String(), `"home"`)
		}
	}
}
