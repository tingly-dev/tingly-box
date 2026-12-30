package server

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDesignRuntimeSwitch(t *testing.T) {
	t.Setenv("DC_PROJECTS", filepath.Join(t.TempDir(), "ignored"))
	h := newApplyHarness(t, harnessOptions{})
	const prefix = "/api/v1/design"
	check := func(method, path string, cookie *http.Cookie, want int) *http.Cookie {
		t.Helper()
		req, err := http.NewRequest(method, h.server.URL+prefix+path, nil)
		require.NoError(t, err)
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		req.Header.Set("Authorization", "Bearer "+h.token)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		resp, err := h.server.Client().Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		require.Equal(t, want, resp.StatusCode)
		if len(resp.Cookies()) > 0 {
			return resp.Cookies()[0]
		}
		return nil
	}
	toggle := func(value bool) {
		t.Helper()
		code, _ := h.request("PUT", "/api/v1/scenario/_global/flag/design", map[string]bool{"value": value}, "")
		require.Equal(t, 200, code)
	}
	// On by default, yet the user's home is left alone until Design is used.
	code, body := h.request("GET", "/api/v1/scenario/_global/flag/design", nil, "")
	require.Equal(t, 200, code)
	require.Contains(t, string(body), `"value":true`)
	require.NoDirExists(t, filepath.Join(h.home, ".tingly-design"))
	cookie := check("POST", "/session", nil, 200)
	require.NotNil(t, cookie)
	root := filepath.Join(h.home, ".tingly-design", "projects")
	require.DirExists(t, root)
	require.NoDirExists(t, filepath.Join(h.cfg.ConfigDir, "design-projects"))
	require.NoDirExists(t, os.Getenv("DC_PROJECTS"))
	require.NoError(t, os.Mkdir(filepath.Join(root, "shared"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(root, "shared", "canvas.json"), []byte(`{"title":"Standalone"}`), 0600))
	check("GET", "/api/projects/shared/files", cookie, 200)
	check("GET", "/api/projects", cookie, 200)
	toggle(false)
	for _, path := range []string{"/api/projects", "/api/projects/demo/events", "/api/projects/demo/raw/a.png"} {
		check("GET", path, cookie, 403)
	}
	check("POST", "/session", nil, 403)
	toggle(true)
	check("POST", "/session", nil, 200)
}
