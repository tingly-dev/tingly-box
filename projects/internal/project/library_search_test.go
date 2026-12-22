package project

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func searchPaths(res LibrarySearchResult) []string {
	out := []string{}
	for _, e := range res.Entries {
		out = append(out, e.Path)
	}
	return out
}

func TestSearchLibraryFindsFilesInUnexpandedFolders(t *testing.T) {
	l, _ := seedLibrary(t)
	res, err := l.SearchLibrary(context.Background(), "p", "", "REPORT", 0, 0)
	require.NoError(t, err)
	// The folder outputs/run-1 is not "expanded" by anyone here; the walk still
	// reaches its report.md. Case-insensitive.
	assert.Contains(t, searchPaths(res), "outputs/run-1/report.md")
	assert.False(t, res.Truncated)

	// CJK matches as typed.
	res, err = l.SearchLibrary(context.Background(), "p", "", "run", 0, 0)
	require.NoError(t, err)
	assert.Contains(t, searchPaths(res), "outputs/run-1")
	assert.Contains(t, searchPaths(res), "outputs/run-2")
}

func TestSearchLibraryFindsDotEntriesAndLinks(t *testing.T) {
	l, lib := seedLibrary(t)
	outside := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(outside, "keep.txt"), []byte("x"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(outside, "deep.txt"), []byte("x"), 0o644))
	require.NoError(t, os.Symlink(filepath.Join(outside, "keep.txt"), filepath.Join(lib, "keep-link.txt")))
	require.NoError(t, os.Symlink(outside, filepath.Join(lib, "out-dir")))

	for q, want := range map[string]string{"cache.bin": ".cache/go-mod/cache.bin", "hidden": ".hidden", "scratch": ".tmp/t1/scratch"} {
		res, err := l.SearchLibrary(context.Background(), "p", "", q, 0, 0)
		require.NoError(t, err, q)
		assert.Contains(t, searchPaths(res), want, q)
	}
	// A link is a hit of its own, with its target, and is never descended.
	res, err := l.SearchLibrary(context.Background(), "p", "", "keep", 0, 0)
	require.NoError(t, err)
	require.Equal(t, []string{"keep-link.txt"}, searchPaths(res))
	assert.Equal(t, "link", res.Entries[0].Kind)
	assert.Equal(t, filepath.Join(outside, "keep.txt"), res.Entries[0].Target)
	res, err = l.SearchLibrary(context.Background(), "p", "", "deep", 0, 0)
	require.NoError(t, err)
	assert.Empty(t, searchPaths(res))
}

// Dot folders are walked after the rest of their folder, so a huge .cache
// cannot use up the walk's budget before the user's own files are seen.
func TestSearchLibraryWalksDotFoldersLast(t *testing.T) {
	l := Layout{Root: t.TempDir()}
	lib := l.LibraryDir("p")
	require.NoError(t, os.MkdirAll(filepath.Join(lib, ".cache"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(lib, "z"), 0o755))
	for i := 0; i < MaxSearchCollected+5; i++ {
		require.NoError(t, os.WriteFile(filepath.Join(lib, ".cache", fmt.Sprintf("hit%05d", i)), nil, 0o644))
	}
	require.NoError(t, os.WriteFile(filepath.Join(lib, "z", "hit-mine"), nil, 0o644))
	res, err := l.SearchLibrary(context.Background(), "p", "", "hit", MaxSearchResultsLimit, 0)
	require.NoError(t, err)
	assert.True(t, res.Truncated)
	assert.Contains(t, searchPaths(res), "z/hit-mine")
}

func TestSearchLibraryOrdersExactThenPrefixThenSubstringByPath(t *testing.T) {
	l := Layout{Root: t.TempDir()}
	lib := l.LibraryDir("p")
	for _, rel := range []string{"a/docx/report.md", "b/myreport.txt", "c/report", "d/report-final.txt"} {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(lib, rel)), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(lib, rel), []byte("x"), 0o644))
	}
	res, err := l.SearchLibrary(context.Background(), "p", "", "report", 0, 0)
	require.NoError(t, err)
	// exact name "report" first, then prefix matches by path, then the
	// substring ("myreport.txt") last.
	assert.Equal(t, []string{"c/report", "a/docx/report.md", "d/report-final.txt", "b/myreport.txt"}, searchPaths(res))
}

func TestSearchLibraryEmptyQueryFindsNothing(t *testing.T) {
	l, _ := seedLibrary(t)
	for _, q := range []string{"", "   "} {
		res, err := l.SearchLibrary(context.Background(), "p", "", q, 0, 0)
		require.NoError(t, err)
		assert.Empty(t, res.Entries)
		assert.False(t, res.Truncated)
	}
}

func TestSearchLibraryScopeRestrictsToAFolder(t *testing.T) {
	l, _ := seedLibrary(t)
	res, err := l.SearchLibrary(context.Background(), "p", "outputs", "a", 0, 0)
	require.NoError(t, err)
	for _, p := range searchPaths(res) {
		assert.True(t, strings.HasPrefix(p, "outputs/"), p)
	}
	assert.Contains(t, searchPaths(res), "outputs/run-2/a.txt")
	// notes.md is at the root, outside the scope.
	assert.NotContains(t, searchPaths(res), "notes.md")

	_, err = l.SearchLibrary(context.Background(), "p", "nope", "a", 0, 0)
	assert.ErrorIs(t, err, os.ErrNotExist)
	_, err = l.SearchLibrary(context.Background(), "p", "notes.md", "a", 0, 0)
	assert.ErrorIs(t, err, ErrNotDirectory)
	_, err = l.SearchLibrary(context.Background(), "p", "..", "a", 0, 0)
	assert.ErrorIs(t, err, ErrInvalidLibraryPath)
}

func TestSearchLibraryPagesWithLimitAndCursor(t *testing.T) {
	l := Layout{Root: t.TempDir()}
	lib := l.LibraryDir("p")
	require.NoError(t, os.MkdirAll(lib, 0o755))
	for i := 0; i < 10; i++ {
		require.NoError(t, os.WriteFile(filepath.Join(lib, fmt.Sprintf("hit-%02d.txt", i)), []byte("x"), 0o644))
	}
	first, err := l.SearchLibrary(context.Background(), "p", "", "hit", 4, 0)
	require.NoError(t, err)
	require.Len(t, first.Entries, 4)
	assert.True(t, first.Truncated, "there are more than one page")
	assert.Equal(t, "hit-00.txt", first.Entries[0].Name)

	second, err := l.SearchLibrary(context.Background(), "p", "", "hit", 4, 4)
	require.NoError(t, err)
	require.Len(t, second.Entries, 4)
	assert.Equal(t, "hit-04.txt", second.Entries[0].Name)

	// Asking for more than the cap clamps to it.
	many, err := l.SearchLibrary(context.Background(), "p", "", "hit", 10_000, 0)
	require.NoError(t, err)
	assert.LessOrEqual(t, len(many.Entries), MaxSearchResultsLimit)
	assert.False(t, many.Truncated)
}

func TestSearchLibraryStopsAtDepthLimit(t *testing.T) {
	l := Layout{Root: t.TempDir()}
	lib := l.LibraryDir("p")
	deep := lib
	for i := 0; i <= MaxSearchDepth+2; i++ {
		deep = filepath.Join(deep, fmt.Sprintf("d%d", i))
	}
	require.NoError(t, os.MkdirAll(deep, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(deep, "buried.md"), []byte("x"), 0o644))

	res, err := l.SearchLibrary(context.Background(), "p", "", "buried", 0, 0)
	require.NoError(t, err)
	assert.Empty(t, res.Entries, "a file past the depth limit is not reached")
	assert.True(t, res.Truncated, "cutting at the depth limit is reported")
}

func TestSearchLibrarySkipsUnreadableFoldersButKeepsGoing(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads past mode 0000")
	}
	l, lib := seedLibrary(t)
	locked := filepath.Join(lib, "locked")
	require.NoError(t, os.MkdirAll(locked, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(locked, "secret-in-locked.md"), []byte("x"), 0o644))
	require.NoError(t, os.Chmod(locked, 0o000))
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	res, err := l.SearchLibrary(context.Background(), "p", "", "md", 0, 0)
	require.NoError(t, err)
	assert.NotContains(t, searchPaths(res), "locked/secret-in-locked.md")
	// The rest of the library is still searched.
	assert.Contains(t, searchPaths(res), "notes.md")
}
