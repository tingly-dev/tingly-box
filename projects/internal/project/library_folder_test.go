package project

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSummarizeLibraryFolderCountsWithoutFollowingLinks(t *testing.T) {
	l, lib := seedLibrary(t)
	outside := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(outside, "big"), make([]byte, 4096), 0o644))
	require.NoError(t, os.Symlink(outside, filepath.Join(lib, "outputs/run-1/linkdir")))
	require.NoError(t, os.Symlink(filepath.Join(outside, "big"), filepath.Join(lib, "outputs/run-1/big")))

	sum, err := l.SummarizeLibraryFolder(context.Background(), "p", "outputs")
	require.NoError(t, err)
	// Files: report.md, rows.csv, a.txt and the two links themselves; the
	// links' targets (4 KB outside) are neither entered nor counted.
	assert.Equal(t, LibraryFolderSummary{Path: "outputs", Files: 5, Folders: 3, Bytes: 3}, sum)

	sum, err = l.SummarizeLibraryFolder(context.Background(), "p", "outputs/run-2/")
	require.NoError(t, err)
	assert.Equal(t, LibraryFolderSummary{Path: "outputs/run-2", Files: 1, Bytes: 1}, sum)

	// A cancelled count says it is incomplete rather than pretending.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	sum, err = l.SummarizeLibraryFolder(ctx, "p", "outputs")
	require.NoError(t, err)
	assert.True(t, sum.Truncated)
}

func TestRemoveLibraryFolderRefusesTraversalRootAndLinks(t *testing.T) {
	l, lib := seedLibrary(t)
	outside := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(outside, "keep"), []byte("k"), 0o644))
	require.NoError(t, os.Symlink(outside, filepath.Join(lib, "escape")))
	require.NoError(t, os.Symlink(filepath.Join(lib, "outputs"), filepath.Join(lib, "alias")))

	for _, c := range []struct{ rel, confirm string }{
		{"", "library"}, {"/", "library"}, {"/outputs", "outputs"}, {".", "."}, {"..", ".."}, {"../p", "p"},
		{"outputs/../..", ".."}, {"outputs/../../p", "p"},
		{outside, filepath.Base(outside)},
		{"escape", "escape"}, // a link to outside the library
		{"alias", "alias"},   // a link back inside: still never followed
		{"escape/x", "x"}, {"alias/run-1", "run-1"},
		{ScratchDir, ScratchDir}, // every thread's TMPDIR lives below it
		{"a\x00b", "a\x00b"},
	} {
		err := l.RemoveLibraryFolder("p", c.rel, c.confirm)
		assert.ErrorIs(t, err, ErrInvalidLibraryPath, "%q", c.rel)
		_, err = l.SummarizeLibraryFolder(context.Background(), "p", c.rel)
		assert.ErrorIs(t, err, ErrInvalidLibraryPath, "summary %q", c.rel)
	}
	// A file is not a folder; a missing folder is missing.
	assert.ErrorIs(t, l.RemoveLibraryFolder("p", "notes.md", "notes.md"), ErrNotDirectory)
	assert.ErrorIs(t, l.RemoveLibraryFolder("p", "nope", "nope"), fs.ErrNotExist)
	// The name must be confirmed.
	assert.ErrorIs(t, l.RemoveLibraryFolder("p", "outputs/run-1", "outputs"), ErrConfirmFolderName)
	assert.ErrorIs(t, l.RemoveLibraryFolder("p", "outputs/run-1", ""), ErrConfirmFolderName)

	// Nothing refused was touched.
	assert.FileExists(t, filepath.Join(outside, "keep"))
	assert.DirExists(t, filepath.Join(lib, "outputs/run-1"))
	assert.DirExists(t, filepath.Join(lib, ScratchDir, "t1"))
	assert.FileExists(t, filepath.Join(lib, "notes.md"))
}

func TestRemoveLibraryFolderRemovesLinksNotTheirTargets(t *testing.T) {
	l, lib := seedLibrary(t)
	outside := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(outside, "keep"), []byte("k"), 0o644))
	require.NoError(t, os.Symlink(outside, filepath.Join(lib, "outputs/run-1/linkdir")))
	require.NoError(t, os.Symlink(filepath.Join(outside, "keep"), filepath.Join(lib, "outputs/run-1/linkfile")))
	require.NoError(t, os.Symlink(filepath.Join(lib, "uploads"), filepath.Join(lib, "outputs/run-1/inside")))

	require.NoError(t, l.RemoveLibraryFolder("p", "outputs/run-1", "run-1"))
	assert.NoDirExists(t, filepath.Join(lib, "outputs/run-1"))
	// The links went; what they point at stayed.
	assert.FileExists(t, filepath.Join(outside, "keep"))
	assert.FileExists(t, filepath.Join(lib, "uploads/z.png"))
	assert.FileExists(t, filepath.Join(lib, "outputs/run-2/a.txt"))

	// A scratch thread folder and a dot folder can go, the root and .tmp cannot.
	require.NoError(t, l.RemoveLibraryFolder("p", ".tmp/t1", "t1"))
	assert.DirExists(t, filepath.Join(lib, ScratchDir))
	require.NoError(t, l.RemoveLibraryFolder("p", ".cache", ".cache"))
	assert.DirExists(t, lib)
}

func TestRemoveLibraryFolderStaysInItsProject(t *testing.T) {
	l, lib := seedLibrary(t)
	other := l.LibraryDir("q")
	require.NoError(t, os.MkdirAll(filepath.Join(other, "outputs/run-1"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(other, "outputs/run-1/x"), []byte("x"), 0o644))

	// The other project's folder is not reachable by path from this one...
	rel, err := filepath.Rel(lib, filepath.Join(other, "outputs"))
	require.NoError(t, err)
	assert.ErrorIs(t, l.RemoveLibraryFolder("p", filepath.ToSlash(rel), "outputs"), ErrInvalidLibraryPath)
	// ...and the same path in this project removes only this project's copy.
	require.NoError(t, l.RemoveLibraryFolder("p", "outputs/run-1", "run-1"))
	assert.FileExists(t, filepath.Join(other, "outputs/run-1/x"))
	// A project without a library has nothing to delete.
	assert.ErrorIs(t, l.RemoveLibraryFolder("none", "outputs", "outputs"), fs.ErrNotExist)
}

func TestRemoveLibraryFolderConcurrently(t *testing.T) {
	l, lib := seedLibrary(t)
	for i := range 50 {
		p := filepath.Join(lib, "outputs/many", string(rune('a'+i%26)), "f")
		require.NoError(t, os.MkdirAll(p, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(p, "x"), []byte("x"), 0o644))
	}
	// Many deletes of the same folder at once: each succeeds or finds it
	// gone, none fails otherwise, and nothing beside it is touched.
	var wg sync.WaitGroup
	errs := make(chan error, 16)
	for range 16 {
		wg.Go(func() { errs <- l.RemoveLibraryFolder("p", "outputs/many", "many") })
	}
	wg.Wait()
	close(errs)
	ok := 0
	for err := range errs {
		if err == nil {
			ok++
			continue
		}
		assert.True(t, errors.Is(err, fs.ErrNotExist), "unexpected error: %v", err)
	}
	assert.GreaterOrEqual(t, ok, 1)
	assert.NoDirExists(t, filepath.Join(lib, "outputs/many"))
	assert.FileExists(t, filepath.Join(lib, "outputs/run-2/a.txt"))
}

func TestRemoveLibraryFolderSurvivesFoldersBeingSwappedForLinks(t *testing.T) {
	outside := t.TempDir()
	for i := range 20 {
		require.NoError(t, os.WriteFile(filepath.Join(outside, "keep"+string(rune('a'+i))), []byte("k"), 0o644))
	}
	for round := range 30 {
		l, lib := seedLibrary(t)
		target := filepath.Join(lib, "outputs/run-1")
		sub := filepath.Join(target, "data")
		stop := make(chan struct{})
		var wg sync.WaitGroup
		// A writer keeps swapping a folder inside (and the folder itself) for
		// a link to outside while the delete runs.
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				_ = os.RemoveAll(sub)
				_ = os.Symlink(outside, sub)
				_ = os.Remove(sub)
				_ = os.MkdirAll(sub, 0o755)
				if round%2 == 0 {
					_ = os.Rename(target, target+".old")
					_ = os.Symlink(outside, target)
					_ = os.Remove(target)
					_ = os.Rename(target+".old", target)
				}
			}
		})
		err := l.RemoveLibraryFolder("p", "outputs/run-1", "run-1")
		close(stop)
		wg.Wait()
		// The delete may lose the race (the writer recreates what it removes,
		// or swaps the folder out first) and fail; what matters is that it
		// never reaches past the links.
		_ = err
		entries, rerr := os.ReadDir(outside)
		require.NoError(t, rerr)
		require.Len(t, entries, 20, "round %d: a file outside the library was removed", round)
	}
}
