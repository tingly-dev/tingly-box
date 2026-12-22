package design

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The workspace serves the editor's Commit and Stages only when it is given a
// git runner.
func TestWorkspaceGit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_AUTHOR_NAME", "Test")
	t.Setenv("GIT_AUTHOR_EMAIL", "test@example.invalid")
	t.Setenv("GIT_COMMITTER_NAME", "Test")
	t.Setenv("GIT_COMMITTER_EMAIL", "test@example.invalid")
	for _, tc := range []struct {
		name string
		git  bool
	}{{"off", false}, {"on", true}} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			var h *Workspace
			var err error
			if tc.git {
				h, err = New(root, func() string { return "admin" }, nil, Render{}, Git())
			} else {
				h, err = New(root, func() string { return "admin" }, nil, Render{}, nil)
			}
			if err != nil {
				t.Fatal(err)
			}
			defer h.Close()
			var cookie *http.Cookie
			do := func(method, path, body string, want int) string {
				t.Helper()
				r := httptest.NewRequest(method, Prefix+path, strings.NewReader(body))
				r.Header.Set("Sec-Fetch-Site", "same-origin")
				if cookie == nil {
					r.Header.Set("Authorization", "Bearer admin")
				} else {
					r.AddCookie(cookie)
				}
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				if w.Code != want {
					t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
				}
				if cookie == nil && len(w.Result().Cookies()) > 0 {
					cookie = w.Result().Cookies()[0]
				}
				return w.Body.String()
			}
			do("POST", "/session", "", 200)
			health := do("GET", "/api/health", "", 200)
			do("POST", "/api/projects", `{"name":"demo","kind":"design","title":"Demo"}`, 200)
			if !tc.git {
				if !strings.Contains(health, `"git":false`) {
					t.Fatalf("health: %s", health)
				}
				do("GET", "/api/projects/demo/git", "", 404)
				do("POST", "/api/projects/demo/commit", `{"init":true}`, 404)
				return
			}
			if !strings.Contains(health, `"git":true`) {
				t.Fatalf("health: %s", health)
			}
			// the projects folder is itself a repository: it is never used
			git := func(args ...string) string {
				out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput()
				if err != nil {
					t.Fatalf("git %v: %v %s", args, err, out)
				}
				return strings.TrimSpace(string(out))
			}
			git("init", "-q")
			git("add", "-A")
			git("commit", "-q", "-m", "outer")
			outer := git("log", "--format=%H")
			if st := do("GET", "/api/projects/demo/git", "", 200); !strings.Contains(st, `"repo":null`) || !strings.Contains(st, `"outer":"`) {
				t.Fatalf("state: %s", st)
			}
			if out := do("POST", "/api/projects/demo/commit", `{"message":"first","init":true}`, 200); !strings.Contains(out, `"ok":true`) {
				t.Fatalf("commit: %s", out)
			}
			if _, err := os.Stat(filepath.Join(root, "demo", ".git")); err != nil {
				t.Fatal("no repository in the project folder")
			}
			if st := do("GET", "/api/projects/demo/git/stages", "", 200); !strings.Contains(st, `"message":"first"`) {
				t.Fatalf("stages: %s", st)
			}
			if git("log", "--format=%H") != outer {
				t.Fatal("the outer repository got a commit")
			}
		})
	}
}

// A status probe leaves the index alone, so it takes no index.lock.
func TestGitStatusDoesNotRefreshTheIndex(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if _, err := Git().Git(context.Background(), dir, args...); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	file := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(file, []byte("a\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run("init", "-q")
	run("add", "a.txt")
	// stale stat data, which a plain `git status` writes back to the index
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(file, later, later); err != nil {
		t.Fatal(err)
	}
	index := filepath.Join(dir, ".git", "index")
	before, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	run("status", "--porcelain")
	after, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("git status rewrote the index")
	}
}
