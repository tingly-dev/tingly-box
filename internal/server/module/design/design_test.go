package design

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkspace(t *testing.T) {
	root := t.TempDir()
	token := "test-admin"
	h, err := New(root, func() string { return token }, nil, Render{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	var cookie *http.Cookie
	request := func(method, path, body, auth, site string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, Prefix+path, strings.NewReader(body))
		r.Header.Set("Sec-Fetch-Site", site)
		if auth != "" {
			r.Header.Set("Authorization", "Bearer "+auth)
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
		}
		return w
	}
	const projects = "/api/projects"
	const p = projects + "/demo/"
	for _, path := range []string{projects, p + "events?token=test-admin", p + "raw/assets/a.png"} {
		request("GET", path, "", "", "", 401)
	}
	request("POST", "/session", "", "wrong", "same-origin", 401)
	w := request("POST", "/session", "", token, "same-origin", 200)
	cookie = w.Result().Cookies()[0]
	if !cookie.HttpOnly || strings.Contains(cookie.Value, token) || cookie.Path != Prefix+"/api/" {
		t.Fatal("unsafe session")
	}
	request("POST", projects, "", "", "same-site", 403)
	request("POST", projects, `{"name":"demo","kind":"design","title":"Demo"}`, "", "same-origin", 200)
	request("PUT", p+"file?path=edited.dc.html", `{"content":"saved","baseVersion":null}`, "", "same-origin", 200)
	if !strings.Contains(request("GET", p+"files", "", "", "same-origin", 200).Body.String(), "saved") {
		t.Fatal("reload lost edit")
	}
	request("GET", p+"raw/assets/a.png", "", "", "cross-site", 403)
	assets := filepath.Join(root, "demo", "assets")
	if err := os.MkdirAll(assets, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assets, "a.png"), []byte("asset"), 0600); err != nil {
		t.Fatal(err)
	}
	request("GET", p+"raw/assets/a.png", "", "", "same-origin", 200)
	request("GET", p+"raw/assets/a.png", "", "", "", 403)
	logout := request("DELETE", "/api/session", "", "", "same-origin", 204)
	if logout.Result().Cookies()[0].MaxAge >= 0 {
		t.Fatal("session not cleared")
	}
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "canvas.json"), []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	// A link in the projects folder opens as a project, one hop only: a link
	// to a link is not followed (tingly-design #928, #929).
	if err := os.Symlink(outside, filepath.Join(root, "linked")); err == nil {
		request("GET", projects+"/linked/files", "", "", "same-origin", 200)
		if err := os.Symlink(filepath.Join(root, "linked"), filepath.Join(root, "chain")); err != nil {
			t.Fatal(err)
		}
		request("GET", projects+"/chain/files", "", "", "same-origin", 404)
	}
	token = "rotated"
	request("GET", projects, "", "", "same-origin", 401)
}
