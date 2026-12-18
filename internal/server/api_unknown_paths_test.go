package server

import (
	"net/http"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/internal/config"
)

// Unknown /api paths used to fall through to the web UI, which answered
// index.html with a 200: a client that parses JSON got HTML and no error.
// The Amp CLI hit exactly that once it moved to Amp's thread-actor API (see
// .design/amp.md); its old /api/provider paths are gone too. Every unknown
// /api path must be a JSON 404 from the full router. (The repo build embeds
// only a placeholder UI, so here the fallback would be a 500;
// webui_static_test.go covers the release-build case.)
func TestUnknownAPIPathsAre404NotIndex(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	cfg, err := config.NewConfig(config.WithConfigDir(filepath.Join(home, ".tingly-box")))
	require.NoError(t, err)
	t.Cleanup(func() { _ = cfg.CloseStores() })
	gateway := NewServer(cfg, WithOpenBrowser(false))
	t.Cleanup(gateway.Cancel())
	t.Cleanup(gateway.CloseVirtualModelServer)
	t.Cleanup(gateway.CloseMCPRuntime)

	for _, tc := range []struct{ method, path string }{
		{"GET", "/api/thread-actors"},
		{"POST", "/api/thread-actors/T-1/connect"},
		{"POST", "/api/thread-imports"},
		{"POST", "/api/attachments"},
		{"GET", "/api/orbs"},
		{"GET", "/api/profiles"},
		{"GET", "/api/user-actor-credentials"},
		{"POST", "/api/provider/anthropic/v1/messages"},
		{"GET", "/api/internal"},
		{"GET", "/api"},
		{"GET", "/api/"},
	} {
		w := get(gateway.GetRouter(), tc.method, tc.path)
		assert.Equal(t, http.StatusNotFound, w.Code, "%s %s", tc.method, tc.path)
		assert.Contains(t, w.Header().Get("Content-Type"), "application/json", "%s %s", tc.method, tc.path)
		assert.NotContains(t, w.Body.String(), "<!doctype html>", "%s %s", tc.method, tc.path)
	}
}
