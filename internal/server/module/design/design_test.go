package design

import (
	"encoding/json"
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
	h, err := New(root, func() string { return token }, nil, Render{})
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

// TB leaves the folder name of a copy and of an import to the server, so they follow tingly-design's
// own rules: a copy is `<name>-copy`, `-copy-2`…; an import takes the archive's project name, `-2`… when taken.
// Projects made under an older TB keep their UUID folders and open, copy and export as before.
func TestServerChosenNames(t *testing.T) {
	h, err := New(t.TempDir(), func() string { return "test-admin" }, nil, Render{})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	session := httptest.NewRequest("POST", Prefix+"/session", nil)
	session.Header.Set("Sec-Fetch-Site", "same-origin")
	session.Header.Set("Authorization", "Bearer test-admin")
	login := httptest.NewRecorder()
	h.ServeHTTP(login, session)
	cookie := login.Result().Cookies()[0]
	call := func(method, path, body string, want int) string {
		t.Helper()
		r := httptest.NewRequest(method, Prefix+"/api"+path, strings.NewReader(body))
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	name := func(body string) string {
		t.Helper()
		var out struct{ Name string }
		if err := json.Unmarshal([]byte(body), &out); err != nil {
			t.Fatal(err)
		}
		return out.Name
	}
	const legacy = "123e4567-e89b-42d3-a456-426614174000"
	call("POST", "/projects", `{"name":"my-launch-deck","kind":"slides","title":"My Launch Deck"}`, 200)
	call("POST", "/projects", `{"name":"`+legacy+`","kind":"design","title":"Old"}`, 200)
	call("GET", "/projects/"+legacy+"/files", "", 200)
	for _, want := range []string{"my-launch-deck-copy", "my-launch-deck-copy-2"} {
		if got := name(call("POST", "/projects/my-launch-deck/duplicate", `{}`, 200)); got != want {
			t.Fatalf("copy named %q, want %q", got, want)
		}
	}
	if got := name(call("POST", "/projects/"+legacy+"/duplicate", `{}`, 200)); got != legacy+"-copy" {
		t.Fatalf("legacy copy named %q", got)
	}
	zip := call("GET", "/projects/my-launch-deck/archive", "", 200)
	if got := name(call("POST", "/archive?file=my-launch-deck.zip", zip, 200)); got != "my-launch-deck-2" {
		t.Fatalf("import named %q, want my-launch-deck-2", got)
	}
	zip = call("GET", "/projects/"+legacy+"/archive", "", 200)
	if got := name(call("POST", "/archive?file=old.zip", zip, 200)); got != legacy+"-2" {
		t.Fatalf("legacy import named %q", got)
	}
}
