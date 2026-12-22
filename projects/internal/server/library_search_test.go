package server

import (
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/project"
)

type searchResponse struct {
	Query      string                 `json:"query"`
	Path       string                 `json:"path"`
	Entries    []project.LibraryEntry `json:"entries"`
	Truncated  bool                   `json:"truncated"`
	NextCursor string                 `json:"next_cursor"`
}

func searchPathsOf(r searchResponse) []string {
	out := []string{}
	for _, e := range r.Entries {
		out = append(out, e.Path)
	}
	return out
}

func TestLibrarySearchFindsFilesBelowUnexpandedFolders(t *testing.T) {
	root := t.TempDir()
	_, c := newServerAt(t, nil, root)
	var p db.Project
	require.Equal(t, 201, c.do("POST", "/projects", map[string]any{"name": "search"}, &p))
	lib := project.Layout{Root: root}.LibraryDir(p.ID)
	for _, f := range []string{"notes.md", "outputs/run/report.md", "outputs/run/data/rows.csv", "uploads/report-final.txt"} {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(lib, f)), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(lib, f), []byte("x"), 0o644))
	}
	// The tree endpoint shows only the root; search reaches inside regardless.
	search := func(rawQuery string) searchResponse {
		var got searchResponse
		require.Equal(t, 200, c.do("GET", "/projects/"+p.ID+"/library/search?"+rawQuery, nil, &got), rawQuery)
		return got
	}

	got := search("q=" + url.QueryEscape("report"))
	assert.Contains(t, searchPathsOf(got), "outputs/run/report.md", "a folder nobody expanded is still searched")
	assert.Contains(t, searchPathsOf(got), "uploads/report-final.txt")
	assert.NotContains(t, searchPathsOf(got), "notes.md")
	assert.False(t, got.Truncated)

	// Case-insensitive; CJK as typed.
	assert.NotEmpty(t, search("q=REPORT").Entries)
	// Empty query finds nothing rather than listing the tree.
	assert.Empty(t, search("q=").Entries)
	assert.Empty(t, search("q=%20%20").Entries)

	// Scope below a folder.
	scoped := search("q=" + url.QueryEscape("report") + "&path=" + url.QueryEscape("outputs"))
	assert.Equal(t, []string{"outputs/run/report.md"}, searchPathsOf(scoped))

	// Bad scope mirrors the tree: escaping/hidden is 400, missing is 404.
	assert.Equal(t, 400, c.do("GET", "/projects/"+p.ID+"/library/search?q=x&path="+url.QueryEscape(".."), nil, nil))
	assert.Equal(t, 404, c.do("GET", "/projects/"+p.ID+"/library/search?q=x&path=nope", nil, nil))
	assert.Equal(t, 404, c.do("GET", "/projects/missing/library/search?q=x", nil, nil))
}

func TestLibrarySearchPaginatesAndReportsTruncation(t *testing.T) {
	root := t.TempDir()
	_, c := newServerAt(t, nil, root)
	var p db.Project
	require.Equal(t, 201, c.do("POST", "/projects", map[string]any{"name": "many"}, &p))
	lib := project.Layout{Root: root}.LibraryDir(p.ID)
	require.NoError(t, os.MkdirAll(lib, 0o755))
	for i := 0; i < 7; i++ {
		require.NoError(t, os.WriteFile(filepath.Join(lib, "hit-"+strconv.Itoa(i)+".txt"), []byte("x"), 0o644))
	}
	var first searchResponse
	require.Equal(t, 200, c.do("GET", "/projects/"+p.ID+"/library/search?q=hit&limit=3", nil, &first))
	assert.Len(t, first.Entries, 3)
	assert.True(t, first.Truncated)
	require.NotEmpty(t, first.NextCursor)

	var second searchResponse
	require.Equal(t, 200, c.do("GET", "/projects/"+p.ID+"/library/search?q=hit&limit=3&cursor="+first.NextCursor, nil, &second))
	assert.Len(t, second.Entries, 3)
	assert.NotEqual(t, first.Entries[0].Path, second.Entries[0].Path)
}

// A scratch folder (.tmp/<thread>) is named after the thread, like in the tree.
func TestLibrarySearchNamesScratchFoldersAfterTheThread(t *testing.T) {
	root := t.TempDir()
	store, c := newServerAt(t, nil, root)
	var p db.Project
	require.Equal(t, 201, c.do("POST", "/projects", map[string]any{"name": "scratch"}, &p))
	th := &db.Thread{ProjectID: p.ID, Title: "Fix the thing", Status: db.ThreadIdle, Agent: db.AgentLLM}
	require.NoError(t, store.CreateThread(th))
	lib := project.Layout{Root: root}.LibraryDir(p.ID)
	require.NoError(t, os.MkdirAll(filepath.Join(lib, project.ScratchDir, th.ID), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(lib, project.ScratchDir, th.ID, "fix-the-thing.log"), []byte("l"), 0o644))

	// A file inside the thread's scratch is found by its name.
	var byFile searchResponse
	require.Equal(t, 200, c.do("GET", "/projects/"+p.ID+"/library/search?q=fix", nil, &byFile))
	require.Len(t, byFile.Entries, 1)
	assert.Equal(t, project.ScratchDir+"/"+th.ID+"/fix-the-thing.log", byFile.Entries[0].Path)

	// The thread's scratch folder, when it is a hit, is shown by its title
	// (the on-disk name is the thread id).
	var byID searchResponse
	require.Equal(t, 200, c.do("GET", "/projects/"+p.ID+"/library/search?q="+th.ID, nil, &byID))
	require.Len(t, byID.Entries, 1)
	assert.Equal(t, "Fix the thing", byID.Entries[0].Name, "the title is shown")
	assert.Equal(t, project.ScratchDir+"/"+th.ID, byID.Entries[0].Path, "the real path is kept")
}
