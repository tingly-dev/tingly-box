package server

import (
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/project"
)

// writeTree writes files (path → content) under dir.
func writeTree(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(body), 0o644))
	}
}

// The project files tree lists the covered directories, then one level of a
// folder inside one; nothing outside them is reachable by "..", an absolute
// path, a symlink or another project's index, and secrets stay closed.
func TestProjectDirsTreeStaysInsideTheCoveredDirectories(t *testing.T) {
	root := t.TempDir()
	_, c := newServerAt(t, nil, root)
	work := t.TempDir()
	other := t.TempDir()
	outside := t.TempDir()
	writeTree(t, work, map[string]string{
		"README.md": "# hi", "src/main.go": "package main", ".env": "TOKEN=x", ".env.example": "TOKEN=",
		"keys/server.pem": "-----BEGIN", ".git/config": "url = https://tok@github.com/x", "page.html": "<script>alert(1)</script>",
	})
	writeTree(t, other, map[string]string{"secret.txt": "other project"})
	writeTree(t, outside, map[string]string{"passwd": "root:x"})
	require.NoError(t, os.Symlink(outside, filepath.Join(work, "out")))
	require.NoError(t, os.Symlink(filepath.Join(outside, "passwd"), filepath.Join(work, "src", "passwd")))

	var p, q db.Project
	require.Equal(t, http.StatusOK, c.do("POST", "/projects", map[string]any{"type": "folder", "path": work}, &p))
	require.Equal(t, http.StatusOK, c.do("POST", "/projects", map[string]any{"type": "folder", "path": other}, &q))
	// Off by default: nothing is read until the project turns it on.
	var off map[string]any
	require.Equal(t, http.StatusForbidden, c.do("GET", "/projects/"+p.ID+"/dirs/tree?path=", nil, &off))
	require.Equal(t, http.StatusForbidden, c.do("GET", "/projects/"+p.ID+"/dirs/file?path=0%2FREADME.md", nil, &off))
	for _, id := range []string{p.ID, q.ID} {
		var got db.Project
		require.Equal(t, http.StatusOK, c.do("PATCH", "/projects/"+id, map[string]any{"config": map[string]any{"project_files": true}}, &got))
		require.NotNil(t, got.Config)
		require.True(t, got.Config.ProjectFiles)
	}
	tree := func(id, path string, out any) int {
		return c.do("GET", "/projects/"+id+"/dirs/tree?path="+url.QueryEscape(path), nil, out)
	}
	file := func(id, path string) (int, string, http.Header) {
		resp, err := http.Get(c.base + "/projects/" + id + "/dirs/file?path=" + url.QueryEscape(path))
		require.NoError(t, err)
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b), resp.Header
	}

	var top treeResponse
	require.Equal(t, 200, tree(p.ID, "", &top))
	require.Len(t, top.Entries, 1)
	realWork, _ := filepath.EvalSymlinks(work)
	assert.Equal(t, "0", top.Entries[0].Path)
	assert.Contains(t, []string{work, realWork}, top.Entries[0].Dir)

	var lvl treeResponse
	require.Equal(t, 200, tree(p.ID, "0", &lvl))
	byName := map[string]string{}
	blocked := map[string]string{}
	for _, e := range lvl.Entries {
		byName[e.Name] = e.Kind
		blocked[e.Name] = e.Blocked
		assert.True(t, strings.HasPrefix(e.Path, "0/"), e.Path)
	}
	assert.Equal(t, "link", byName["out"])
	assert.Equal(t, "sensitive", blocked[".env"])
	assert.Equal(t, "sensitive", blocked[".git"])
	assert.Equal(t, "", blocked["keys"], "a folder of keys is not sensitive by name, only its files")
	assert.Equal(t, "", blocked[".env.example"])
	assert.Equal(t, "", blocked["README.md"])

	// Served as an attachment, never rendered by the browser.
	code, body, hdr := file(p.ID, "0/page.html")
	assert.Equal(t, 200, code)
	assert.Equal(t, "<script>alert(1)</script>", body)
	assert.True(t, strings.HasPrefix(hdr.Get("Content-Disposition"), "attachment;"))
	assert.Equal(t, "nosniff", hdr.Get("X-Content-Type-Options"))
	code, body, _ = file(p.ID, "0/src/main.go")
	assert.Equal(t, 200, code)
	assert.Equal(t, "package main", body)

	// Traversal, absolute paths, symlinks and other indexes.
	for _, bad := range []string{"0/..", "0/../" + filepath.Base(outside) + "/passwd", "0/src/../../x", "-1/x", "1/secret.txt", "00/README.md", "x/README.md", "0/\x00"} {
		code, _, _ := file(p.ID, bad)
		assert.Contains(t, []int{400, 404}, code, bad)
		assert.Contains(t, []int{400, 404}, tree(p.ID, bad, nil), bad)
	}
	// A leading slash is not absolute: "/0/..." is the same as "0/...".
	code, _, _ = file(p.ID, outside+"/passwd")
	assert.Contains(t, []int{400, 404}, code)
	for _, link := range []string{"0/out/passwd", "0/src/passwd", "0/out"} {
		code, _, _ := file(p.ID, link)
		assert.Contains(t, []int{400, 404}, code, link)
	}
	assert.Equal(t, 400, tree(p.ID, "0/out", nil))

	// Secrets and git internals: listed, never opened.
	for _, s := range []string{"0/.env", "0/keys/server.pem", "0/.git/config"} {
		code, body, _ := file(p.ID, s)
		assert.Equal(t, 403, code, s)
		assert.NotContains(t, body, "TOKEN=x")
		assert.NotContains(t, body, "tok@")
	}
	assert.Equal(t, 403, tree(p.ID, "0/.git", nil))

	// Another project's directories are not this project's: index 0 is its own.
	code, body, _ = file(q.ID, "0/README.md")
	assert.Equal(t, 404, code)
	assert.NotContains(t, body, "# hi")
	code, body, _ = file(q.ID, "0/secret.txt")
	assert.Equal(t, 200, code)
	assert.Equal(t, "other project", body)
	code, _, _ = file("missing", "0/README.md")
	assert.Equal(t, 404, code)
}

// The host's config and Projects' data folder stay closed even when a
// project's directory holds them (a project on the home folder), reached
// directly or through a symlinked covered directory.
func TestProjectDirsNeverOpenAppData(t *testing.T) {
	home := t.TempDir()
	writeTree(t, home, map[string]string{
		".tingly-box/config.json": "{\"token\":\"x\"}", ".tingly-box/tingly.db": "db",
		".tingly-box-project/projects/p/library/a.md": "lib", "notes.md": "ok",
	})
	alias := filepath.Join(t.TempDir(), "home-link")
	require.NoError(t, os.Symlink(home, alias))
	l := project.Layout{Root: filepath.Join(home, ".tingly-box-project", "projects"), Protected: []string{filepath.Join(home, ".tingly-box"), filepath.Join(home, ".tingly-box-project")}}
	for _, dirs := range [][]string{{home}, {alias}} {
		entries, err := l.ListWorkspaceDir(dirs, "0")
		require.NoError(t, err)
		got := map[string]string{}
		for _, e := range entries {
			got[e.Name] = e.Blocked
		}
		assert.Equal(t, "app-data", got[".tingly-box"])
		assert.Equal(t, "app-data", got[".tingly-box-project"])
		assert.Equal(t, "", got["notes.md"])
		for _, p := range []string{"0/.tingly-box/config.json", "0/.tingly-box/tingly.db", "0/.tingly-box-project/projects/p/library/a.md"} {
			_, _, err := l.OpenWorkspaceFile(dirs, p)
			assert.ErrorIs(t, err, project.ErrBlockedPath, p)
		}
		_, err = l.ListWorkspaceDir(dirs, "0/.tingly-box")
		assert.ErrorIs(t, err, project.ErrBlockedPath)
		f, _, err := l.OpenWorkspaceFile(dirs, "0/notes.md")
		require.NoError(t, err)
		f.Close()
	}
	// A covered directory inside the config folder is closed as a whole.
	inside := []string{filepath.Join(home, ".tingly-box")}
	top, err := l.ListWorkspaceDir(inside, "")
	require.NoError(t, err)
	assert.Equal(t, "app-data", top[0].Blocked)
	_, err = l.ListWorkspaceDir(inside, "0")
	assert.ErrorIs(t, err, project.ErrBlockedPath)
	_, _, err = l.OpenWorkspaceFile(inside, "0/config.json")
	assert.ErrorIs(t, err, project.ErrBlockedPath)
}
