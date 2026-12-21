package server

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/project"
)

func TestLibraryFolderSummaryAndDelete(t *testing.T) {
	root := t.TempDir()
	_, c := newServerAt(t, nil, root)
	var p, q db.Project
	require.Equal(t, http.StatusCreated, c.do("POST", "/projects", map[string]any{"name": "a"}, &p))
	require.Equal(t, http.StatusCreated, c.do("POST", "/projects", map[string]any{"name": "b"}, &q))
	lib := project.Layout{Root: root}.LibraryDir(p.ID)
	other := project.Layout{Root: root}.LibraryDir(q.ID)
	outside := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(outside, "secret"), []byte("s"), 0o644))
	for _, f := range []string{"outputs/run/report.md", "outputs/run/data/rows.csv", "notes.md", ".tmp/t/x"} {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(lib, f)), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(lib, f), []byte("abc"), 0o644))
	}
	require.NoError(t, os.MkdirAll(filepath.Join(other, "outputs/run"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(other, "outputs/run/keep"), []byte("k"), 0o644))
	require.NoError(t, os.Symlink(outside, filepath.Join(lib, "linkdir")))
	require.NoError(t, os.Symlink(outside, filepath.Join(lib, "outputs/run/out")))

	folder := func(id, rel string) string {
		return "/projects/" + id + "/library/folder?path=" + url.QueryEscape(rel)
	}
	confirm := func(name string) map[string]any { return map[string]any{"confirm_name": name} }

	var sum project.LibraryFolderSummary
	require.Equal(t, 200, c.do("GET", folder(p.ID, "outputs/run"), nil, &sum))
	assert.Equal(t, project.LibraryFolderSummary{Path: "outputs/run", Files: 3, Folders: 1, Bytes: 6}, sum)

	for _, bad := range []string{"", "/", "/outputs", "..", "../x", "outputs/../..", "linkdir", "linkdir/x", ".tmp", outside} {
		assert.Equal(t, 400, c.do("GET", folder(p.ID, bad), nil, nil), "GET %q", bad)
		assert.Equal(t, 400, c.do("DELETE", folder(p.ID, bad), confirm(filepath.Base(bad)), nil), "DELETE %q", bad)
	}
	// The other project's library is not reachable by path...
	assert.Equal(t, 400, c.do("DELETE", folder(p.ID, "../"+q.ID+"/library/outputs"), confirm("outputs"), nil))
	// ...and an unknown project is 404, like every library route.
	assert.Equal(t, 404, c.do("DELETE", folder("nope", "outputs"), confirm("outputs"), nil))
	assert.Equal(t, 404, c.do("GET", folder("nope", "outputs"), nil, nil))
	assert.Equal(t, 400, c.do("DELETE", folder(p.ID, "notes.md"), confirm("notes.md"), nil))
	assert.Equal(t, 404, c.do("DELETE", folder(p.ID, "missing"), confirm("missing"), nil))
	// The name has to be typed back.
	assert.Equal(t, 400, c.do("DELETE", folder(p.ID, "outputs/run"), confirm("outputs"), nil))
	assert.Equal(t, 400, c.do("DELETE", folder(p.ID, "outputs/run"), nil, nil))
	assert.DirExists(t, filepath.Join(lib, "outputs/run"))

	// Several deletes at once: one or more succeed, the rest find it gone.
	codes := make(chan int, 4)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() { codes <- c.do("DELETE", folder(p.ID, "outputs/run"), confirm("run"), nil) })
	}
	wg.Wait()
	close(codes)
	ok := 0
	for code := range codes {
		if code == 200 {
			ok++
		} else {
			assert.Equal(t, 404, code)
		}
	}
	assert.GreaterOrEqual(t, ok, 1)
	assert.NoDirExists(t, filepath.Join(lib, "outputs/run"))
	assert.DirExists(t, filepath.Join(lib, "outputs"))
	// The link inside went, its target stayed; the other project is untouched.
	assert.FileExists(t, filepath.Join(outside, "secret"))
	assert.FileExists(t, filepath.Join(other, "outputs/run/keep"))
	assert.DirExists(t, filepath.Join(lib, ".tmp/t"))
}
