package project

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReadLibraryTextReadsUTF8FlagsBinaryAndCapsBigFiles(t *testing.T) {
	l := Layout{Root: t.TempDir()}
	lib := l.LibraryDir("p")
	require.NoError(t, os.MkdirAll(filepath.Join(lib, "docs"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(lib, "docs", "a.md"), []byte("# hello\n世界\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(lib, "bin.dat"), []byte{0x00, 0x01, 0xff}, 0o644))

	txt, err := l.ReadLibraryText("p", "docs/a.md")
	require.NoError(t, err)
	assert.Equal(t, "docs/a.md", txt.Path)
	assert.Equal(t, "# hello\n世界\n", txt.Content)
	assert.Equal(t, int64(len("# hello\n世界\n")), txt.Size)
	assert.False(t, txt.Truncated)
	assert.False(t, txt.Binary)

	bin, err := l.ReadLibraryText("p", "bin.dat")
	require.NoError(t, err)
	assert.True(t, bin.Binary)
	assert.Empty(t, bin.Content)

	// A file over the cap comes back as its beginning, marked truncated, not decoded as binary.
	big := bytes.Repeat([]byte("a"), int(MaxEditorBytes)+10)
	require.NoError(t, os.WriteFile(filepath.Join(lib, "big.txt"), big, 0o644))
	tr, err := l.ReadLibraryText("p", "big.txt")
	require.NoError(t, err)
	assert.True(t, tr.Truncated)
	assert.False(t, tr.Binary)
	assert.Equal(t, int(MaxEditorBytes), len(tr.Content))
	assert.Equal(t, int64(len(big)), tr.Size)

	_, err = l.ReadLibraryText("p", "nope.txt")
	require.ErrorIs(t, err, os.ErrNotExist)
	_, err = l.ReadLibraryText("p", "../secret")
	require.ErrorIs(t, err, ErrInvalidLibraryPath)
	// A link is never followed, not even one that stays inside.
	require.NoError(t, os.Symlink(filepath.Join(lib, "docs", "a.md"), filepath.Join(lib, "alias.md")))
	_, err = l.ReadLibraryText("p", "alias.md")
	require.ErrorIs(t, err, ErrInvalidLibraryPath)
}

func TestWriteLibraryTextSavesInPlaceAndRefusesWhatItShould(t *testing.T) {
	l := Layout{Root: t.TempDir()}
	lib := l.LibraryDir("p")
	require.NoError(t, os.MkdirAll(filepath.Join(lib, "docs"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(lib, "docs", "a.md"), []byte("old"), 0o644))

	n, mod, err := l.WriteLibraryText("p", "docs/a.md", []byte("new"), nil)
	require.NoError(t, err)
	assert.Equal(t, int64(3), n)
	assert.False(t, mod.IsZero(), "the new version is returned for the next save")
	b, _ := os.ReadFile(filepath.Join(lib, "docs/a.md"))
	assert.Equal(t, "new", string(b))

	// A save naming the version it started from succeeds while the file is unchanged...
	info, err := os.Stat(filepath.Join(lib, "docs", "a.md"))
	require.NoError(t, err)
	mtime := info.ModTime()
	_, _, err = l.WriteLibraryText("p", "docs/a.md", []byte("newer"), &mtime)
	require.NoError(t, err)

	// ...and is refused once someone else (a thread) wrote it.
	_, _, err = l.WriteLibraryText("p", "docs/a.md", []byte("clobber"), &mtime)
	assert.ErrorIs(t, err, ErrLibraryConflict)

	// The editor creates files and their folders.
	_, _, err = l.WriteLibraryText("p", "notes/2026/today.md", []byte("hi"), nil)
	require.NoError(t, err)
	assert.FileExists(t, filepath.Join(lib, "notes/2026/today.md"))

	// Dot names are names, outside the thread-owned folders.
	_, _, err = l.WriteLibraryText("p", ".env", []byte("A=1"), nil)
	require.NoError(t, err)
	assert.FileExists(t, filepath.Join(lib, ".env"))

	// The threads' scratch and tool cache stay read-only to the editor.
	for _, rel := range []string{".tmp/t1/x.txt", ".cache/go-mod/x.txt"} {
		_, _, err = l.WriteLibraryText("p", rel, []byte("x"), nil)
		assert.ErrorIs(t, err, ErrInvalidLibraryPath, rel)
	}
	// No escape, no NUL, no folder.
	for _, rel := range []string{"", "../x", "docs/../..", "docs\x00.md"} {
		_, _, err = l.WriteLibraryText("p", rel, []byte("x"), nil)
		assert.ErrorIs(t, err, ErrInvalidLibraryPath, rel)
	}
	_, _, err = l.WriteLibraryText("p", "docs", []byte("x"), nil)
	require.ErrorIs(t, err, os.ErrExist)

	// A bigger body than the editor's cap is refused rather than saved cut.
	_, _, err = l.WriteLibraryText("p", "huge.txt", bytes.Repeat([]byte("x"), int(MaxEditorBytes)+1), nil)
	require.ErrorIs(t, err, ErrInvalidLibraryPath)

	// A link a thread left is never written through.
	outside := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(outside, "target"), []byte("orig"), 0o644))
	require.NoError(t, os.Symlink(filepath.Join(outside, "target"), filepath.Join(lib, "report.md")))
	_, _, err = l.WriteLibraryText("p", "report.md", []byte("pwn"), nil)
	require.ErrorIs(t, err, ErrInvalidLibraryPath)
	b, _ = os.ReadFile(filepath.Join(outside, "target"))
	assert.Equal(t, "orig", string(b))
}

func TestCreateLibraryFileAndFolder(t *testing.T) {
	l := Layout{Root: t.TempDir()}
	lib := l.LibraryDir("p")

	require.NoError(t, l.CreateLibraryFile("p", "docs/new.md"))
	assert.FileExists(t, filepath.Join(lib, "docs/new.md"))
	assert.ErrorIs(t, l.CreateLibraryFile("p", "docs/new.md"), os.ErrExist)

	require.NoError(t, l.CreateLibraryDir("p", "a/b/c"))
	assert.DirExists(t, filepath.Join(lib, "a/b/c"))
	assert.ErrorIs(t, l.CreateLibraryDir("p", "a/b/c"), os.ErrExist)

	for _, rel := range []string{"", "..", ".tmp/t", ".cache/c"} {
		assert.ErrorIs(t, l.CreateLibraryFile("p", rel), ErrInvalidLibraryPath, rel)
		assert.ErrorIs(t, l.CreateLibraryDir("p", rel), ErrInvalidLibraryPath, rel)
	}

	// A dot name is a name.
	require.NoError(t, l.CreateLibraryFile("p", ".gitignore"))
	assert.FileExists(t, filepath.Join(lib, ".gitignore"))
}

func TestMoveLibraryEntryRenamesAndMovesWithoutOverwriting(t *testing.T) {
	l := Layout{Root: t.TempDir()}
	lib := l.LibraryDir("p")
	require.NoError(t, os.MkdirAll(filepath.Join(lib, "docs"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(lib, "outputs"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(lib, "docs", "a.md"), []byte("x"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(lib, "outputs", "taken.txt"), []byte("x"), 0o644))

	// Rename in place.
	require.NoError(t, l.MoveLibraryEntry("p", "docs/a.md", "docs/b.md"))
	assert.NoFileExists(t, filepath.Join(lib, "docs/a.md"))
	assert.FileExists(t, filepath.Join(lib, "docs/b.md"))

	// Move into another folder (a drag and drop).
	require.NoError(t, l.MoveLibraryEntry("p", "docs/b.md", "outputs/b.md"))
	assert.FileExists(t, filepath.Join(lib, "outputs/b.md"))

	// A whole folder moves with its contents.
	require.NoError(t, l.CreateLibraryFile("p", "docs/inner/c.md"))
	require.NoError(t, l.MoveLibraryEntry("p", "docs", "outputs/docs2"))
	assert.FileExists(t, filepath.Join(lib, "outputs/docs2/inner/c.md"))

	// No overwrite, no missing parent, no move into itself, no move into the threads' folders.
	assert.ErrorIs(t, l.MoveLibraryEntry("p", "outputs/b.md", "outputs/taken.txt"), os.ErrExist)
	assert.ErrorIs(t, l.MoveLibraryEntry("p", "outputs/b.md", "nope/b.md"), os.ErrNotExist)
	assert.ErrorIs(t, l.MoveLibraryEntry("p", "outputs/docs2", "outputs/docs2/inner/docs2"), ErrInvalidLibraryPath)
	assert.ErrorIs(t, l.MoveLibraryEntry("p", "outputs/b.md", ".tmp/b.md"), ErrInvalidLibraryPath)
	assert.ErrorIs(t, l.MoveLibraryEntry("p", "", "x.md"), ErrInvalidLibraryPath)
	assert.ErrorIs(t, l.MoveLibraryEntry("p", "outputs/b.md", ""), ErrInvalidLibraryPath)
	assert.ErrorIs(t, l.MoveLibraryEntry("p", ".trash", "old-trash"), ErrInvalidLibraryPath)

	// Moving out of the threads' scratch is fine: that is how a draft is kept.
	require.NoError(t, os.MkdirAll(filepath.Join(lib, ".tmp", "t1"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(lib, ".tmp", "t1", "draft.md"), []byte("d"), 0o644))
	require.NoError(t, l.MoveLibraryEntry("p", ".tmp/t1/draft.md", "outputs/draft.md"))
	assert.FileExists(t, filepath.Join(lib, "outputs/draft.md"))

	// A link is moved as a link, never followed; a path through one is refused.
	outside := t.TempDir()
	require.NoError(t, os.Symlink(outside, filepath.Join(lib, "outlink")))
	require.NoError(t, l.MoveLibraryEntry("p", "outlink", "outlink2"))
	assert.ErrorIs(t, l.MoveLibraryEntry("p", "outlink2/x", "outputs/x"), ErrInvalidLibraryPath)
}

func TestRemoveLibraryEntryMovesToTrashOrDeletes(t *testing.T) {
	l := Layout{Root: t.TempDir()}
	lib := l.LibraryDir("p")
	require.NoError(t, os.MkdirAll(filepath.Join(lib, "outputs", "run"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(lib, "outputs", "run", "r.md"), []byte("x"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(lib, "notes.md"), []byte("x"), 0o644))

	// A file goes to the trash, keeping its place under the stamp.
	trashed, err := l.RemoveLibraryEntry("p", "notes.md", false, false)
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(trashed, TrashDir+"/"), trashed)
	assert.True(t, strings.HasSuffix(trashed, "/notes.md"), trashed)
	assert.NoFileExists(t, filepath.Join(lib, "notes.md"))
	assert.FileExists(t, filepath.Join(lib, filepath.FromSlash(trashed)))

	// A non-empty folder needs recursive.
	_, err = l.RemoveLibraryEntry("p", "outputs", false, false)
	assert.ErrorIs(t, err, ErrLibraryNotEmpty)
	trashed, err = l.RemoveLibraryEntry("p", "outputs", true, false)
	require.NoError(t, err)
	assert.True(t, strings.HasSuffix(trashed, "/outputs"), trashed)
	assert.NoDirExists(t, filepath.Join(lib, "outputs"))
	assert.FileExists(t, filepath.Join(lib, filepath.FromSlash(trashed), "run", "r.md"))

	// Permanent deletes without keeping a copy.
	require.NoError(t, os.WriteFile(filepath.Join(lib, "gone.txt"), []byte("x"), 0o644))
	trashed, err = l.RemoveLibraryEntry("p", "gone.txt", false, true)
	require.NoError(t, err)
	assert.Empty(t, trashed)
	assert.NoFileExists(t, filepath.Join(lib, "gone.txt"))

	// The root and the trash itself cannot be deleted.
	_, err = l.RemoveLibraryEntry("p", "", true, false)
	assert.ErrorIs(t, err, ErrInvalidLibraryPath)
	_, err = l.RemoveLibraryEntry("p", TrashDir, true, false)
	assert.ErrorIs(t, err, ErrInvalidLibraryPath)
	assert.DirExists(t, filepath.Join(lib, TrashDir))

	// A link is removed itself; its target, even outside the library, stays.
	outside := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(outside, "keep"), []byte("k"), 0o644))
	require.NoError(t, os.Symlink(filepath.Join(outside, "keep"), filepath.Join(lib, "keep-link")))
	_, err = l.RemoveLibraryEntry("p", "keep-link", false, true)
	require.NoError(t, err)
	assert.NoFileExists(t, filepath.Join(lib, "keep-link"))
	assert.FileExists(t, filepath.Join(outside, "keep"))

	// Deleting through a link is refused.
	require.NoError(t, os.MkdirAll(filepath.Join(outside, "dir"), 0o755))
	require.NoError(t, os.Symlink(outside, filepath.Join(lib, "outlink")))
	_, err = l.RemoveLibraryEntry("p", "outlink/dir", true, true)
	assert.ErrorIs(t, err, ErrInvalidLibraryPath)

	// Entries under the trash are origin "trash", so the tree can label them.
	entries, err := l.ListLibraryDir("p", "")
	require.NoError(t, err)
	found := false
	for _, e := range entries {
		if e.Name == TrashDir {
			found = true
			assert.Equal(t, "trash", e.Origin)
		}
	}
	assert.True(t, found)
}

func TestTrashNamesDoNotCollide(t *testing.T) {
	l := Layout{Root: t.TempDir()}
	lib := l.LibraryDir("p")
	require.NoError(t, os.MkdirAll(lib, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(lib, "a.txt"), []byte("1"), 0o644))
	first, err := l.RemoveLibraryEntry("p", "a.txt", false, false)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(lib, "a.txt"), []byte("2"), 0o644))
	second, err := l.RemoveLibraryEntry("p", "a.txt", false, false)
	require.NoError(t, err)
	// Same second: the second copy gets a suffix rather than overwriting the first.
	if first == second {
		assert.FileExists(t, filepath.Join(lib, TrashDir, filepath.Base(first)))
	}
	assert.NotEqual(t, first, second)
	assert.FileExists(t, filepath.Join(lib, filepath.FromSlash(first)))
	assert.FileExists(t, filepath.Join(lib, filepath.FromSlash(second)))
}

func TestTrashStampSortsAndIsFilesystemSafe(t *testing.T) {
	a := trashStamp(time.Date(2026, 12, 16, 9, 8, 7, 123000000, time.UTC))
	b := trashStamp(time.Date(2026, 12, 16, 9, 8, 8, 0, time.UTC))
	assert.Less(t, a, b)
	assert.NotContains(t, a, ":")
	assert.True(t, strings.HasSuffix(a, "Z"))
}
