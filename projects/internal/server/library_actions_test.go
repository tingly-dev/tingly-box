package server

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/project"
)

type textResponse struct {
	Path      string `json:"path"`
	Content   string `json:"content"`
	Size      int64  `json:"size"`
	Truncated bool   `json:"truncated"`
	Binary    bool   `json:"binary"`
}

func q(base, path string) string {
	return base + "?path=" + url.QueryEscape(path)
}

func TestLibraryFileActionsOverHTTP(t *testing.T) {
	root := t.TempDir()
	_, c := newServerAt(t, nil, root)
	var p db.Project
	require.Equal(t, http.StatusCreated, c.do("POST", "/projects", map[string]any{"name": "actions"}, &p))
	lib := project.Layout{Root: root}.LibraryDir(p.ID)
	base := "/projects/" + p.ID + "/library"

	// New folder, then a file in it.
	assert.Equal(t, http.StatusCreated, c.do("POST", q(base+"/folder", "docs"), nil, nil))
	assert.DirExists(t, filepath.Join(lib, "docs"))
	assert.Equal(t, http.StatusConflict, c.do("POST", q(base+"/folder", "docs"), nil, nil))

	assert.Equal(t, http.StatusCreated, c.do("POST", q(base+"/file", "docs/a.md"), nil, nil))
	assert.FileExists(t, filepath.Join(lib, "docs/a.md"))
	assert.Equal(t, http.StatusConflict, c.do("POST", q(base+"/file", "docs/a.md"), nil, nil))

	// Save, then read back as text.
	var saved struct {
		OK   bool   `json:"ok"`
		Path string `json:"path"`
		Size int64  `json:"size"`
	}
	require.Equal(t, http.StatusOK, c.do("PUT", q(base+"/file", "docs/a.md"), map[string]any{"content": "# hi\n"}, &saved))
	assert.True(t, saved.OK)
	assert.Equal(t, int64(5), saved.Size)
	var txt textResponse
	require.Equal(t, http.StatusOK, c.do("GET", q(base+"/text", "docs/a.md"), nil, &txt))
	assert.Equal(t, "# hi\n", txt.Content)
	assert.False(t, txt.Binary)

	// A save from a stale version is a conflict; the up-to-date one goes through.
	info, err := os.Stat(filepath.Join(lib, "docs/a.md"))
	require.NoError(t, err)
	stamp := info.ModTime().UTC().Format(time.RFC3339Nano)
	require.Equal(t, http.StatusOK, c.do("PUT", q(base+"/file", "docs/a.md"), map[string]any{"content": "v2", "if_unmodified": stamp}, nil))
	var conflict map[string]any
	assert.Equal(t, http.StatusConflict, c.do("PUT", q(base+"/file", "docs/a.md"), map[string]any{"content": "v3", "if_unmodified": stamp}, &conflict))
	assert.Contains(t, conflict["error"], "changed")

	// Rename and move.
	assert.Equal(t, http.StatusOK, c.do("POST", base+"/move", map[string]any{"from": "docs/a.md", "to": "docs/b.md"}, nil))
	assert.FileExists(t, filepath.Join(lib, "docs/b.md"))
	assert.Equal(t, http.StatusConflict, c.do("POST", base+"/move", map[string]any{"from": "docs/b.md", "to": "docs"}, nil))
	assert.Equal(t, http.StatusNotFound, c.do("POST", base+"/move", map[string]any{"from": "docs/nope.md", "to": "docs/x.md"}, nil))

	// Paths the library refuses are 400; missing entries 404.
	assert.Equal(t, http.StatusBadRequest, c.do("GET", q(base+"/text", "../etc/passwd"), nil, nil))
	assert.Equal(t, http.StatusNotFound, c.do("GET", q(base+"/text", "docs/none.md"), nil, nil))
	assert.Equal(t, http.StatusBadRequest, c.do("POST", q(base+"/file", ".tmp/t/x"), nil, nil))

	// Delete: a non-empty folder without recursive is a conflict; with it the
	// folder goes to the trash, where it can be moved back from.
	assert.Equal(t, http.StatusConflict, c.do("DELETE", q(base+"/file", "docs"), nil, nil))
	var deleted struct {
		OK      bool   `json:"ok"`
		Trashed string `json:"trashed"`
	}
	require.Equal(t, http.StatusOK, c.do("DELETE", q(base+"/file", "docs")+"&recursive=true", nil, &deleted))
	assert.True(t, deleted.OK)
	assert.Contains(t, deleted.Trashed, ".trash/")
	assert.NoDirExists(t, filepath.Join(lib, "docs"))
	assert.FileExists(t, filepath.Join(lib, filepath.FromSlash(deleted.Trashed), "b.md"))

	// Permanent removes without a copy; the root is never deletable.
	require.NoError(t, os.WriteFile(filepath.Join(lib, "gone.txt"), []byte("x"), 0o644))
	assert.Equal(t, http.StatusOK, c.do("DELETE", q(base+"/file", "gone.txt")+"&permanent=true", nil, nil))
	assert.NoFileExists(t, filepath.Join(lib, "gone.txt"))
	assert.Equal(t, http.StatusBadRequest, c.do("DELETE", base+"/file?path=", nil, nil))
}
