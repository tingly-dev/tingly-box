package project

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func seedLibrary(t *testing.T) (Layout, string) {
	t.Helper()
	l := Layout{Root: t.TempDir()}
	lib := l.LibraryDir("p")
	for _, f := range []string{"notes.md", "outputs/run-1/report.md", "outputs/run-1/data/rows.csv", "outputs/run-2/a.txt", "uploads/z.png", ".tmp/t1/scratch", ".hidden", ".cache/go-mod/cache.bin"} {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(lib, f)), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(lib, f), []byte("x"), 0o644))
	}
	return l, lib
}

func names(es []LibraryEntry) []string {
	out := []string{}
	for _, e := range es {
		out = append(out, e.Name)
	}
	return out
}

func TestListLibraryDirOneLevelFoldersFirst(t *testing.T) {
	l, _ := seedLibrary(t)

	root, err := l.ListLibraryDir("p", "")
	require.NoError(t, err)
	// One level only; folders first; nothing is hidden: the dot folders
	// (scratch .tmp, the shared .cache) and dotfiles are listed too.
	assert.Equal(t, []string{".cache", ".tmp", "outputs", "uploads", ".hidden", "notes.md"}, names(root))
	assert.Equal(t, "dir", root[0].Kind)
	assert.Equal(t, "cache", root[0].Origin)
	assert.Equal(t, "dir", root[1].Kind)
	assert.Equal(t, ".tmp", root[1].Path)
	assert.Equal(t, "scratch", root[1].Origin)
	assert.Equal(t, "dir", root[2].Kind)
	assert.Equal(t, "outputs", root[2].Path)
	assert.Equal(t, "file", root[4].Kind)
	assert.Equal(t, "file", root[5].Kind)
	assert.Equal(t, int64(1), root[5].Size)
	assert.Equal(t, "upload", root[5].Origin)

	cache, err := l.ListLibraryDir("p", ".cache/go-mod")
	require.NoError(t, err)
	assert.Equal(t, []string{"cache.bin"}, names(cache))
	assert.Equal(t, "cache", cache[0].Origin)

	scratch, err := l.ListLibraryDir("p", ".tmp")
	require.NoError(t, err)
	assert.Equal(t, []string{"t1"}, names(scratch))
	assert.Equal(t, ".tmp/t1", scratch[0].Path)
	assert.Equal(t, "scratch", scratch[0].Origin)
	inside, err := l.ListLibraryDir("p", ".tmp/t1")
	require.NoError(t, err)
	assert.Equal(t, []string{"scratch"}, names(inside))
	assert.Equal(t, ".tmp/t1/scratch", inside[0].Path)
	assert.Equal(t, "scratch", inside[0].Origin)

	sub, err := l.ListLibraryDir("p", "outputs/run-1")
	require.NoError(t, err)
	assert.Equal(t, []string{"data", "report.md"}, names(sub))
	assert.Equal(t, "outputs/run-1/report.md", sub[1].Path)
	assert.Equal(t, "output", sub[1].Origin)
	assert.Equal(t, "output", sub[0].Origin)
}

func TestListLibraryDirRefusesAnythingOutsideTheLibrary(t *testing.T) {
	l, lib := seedLibrary(t)
	outside := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(outside, "secret"), []byte("s"), 0o644))
	require.NoError(t, os.Symlink(outside, filepath.Join(lib, "link")))
	require.NoError(t, os.Symlink(filepath.Join(lib, "notes.md"), filepath.Join(lib, "alias.md")))
	require.NoError(t, os.Symlink(filepath.Join(lib, "outputs"), filepath.Join(lib, "out-alias")))

	for _, rel := range []string{"out-alias", "out-alias/run-2", "..", "../p", "outputs/../..", "/etc", "outputs/../../..", ".hidden", "outputs/.x", "link", "link/secret", "notes.md", "nope"} {
		_, err := l.ListLibraryDir("p", rel)
		assert.Error(t, err, rel)
	}
	// Dot folders are folders like any other, at any depth.
	require.NoError(t, os.MkdirAll(filepath.Join(lib, ".tmp/t1/.git"), 0o755))
	for _, rel := range []string{".tmp", ".cache", ".tmp/t1/.git"} {
		_, err := l.ListLibraryDir("p", rel)
		assert.NoError(t, err, rel)
	}

	// Symlinks are listed as links with their target, never followed, so the
	// tree never leads outside the library.
	root, err := l.ListLibraryDir("p", "")
	require.NoError(t, err)
	byName := map[string]LibraryEntry{}
	for _, e := range root {
		byName[e.Name] = e
	}
	for name, target := range map[string]string{"link": outside, "alias.md": filepath.Join(lib, "notes.md"), "out-alias": filepath.Join(lib, "outputs")} {
		assert.Equal(t, "link", byName[name].Kind, name)
		assert.Equal(t, target, byName[name].Target, name)
		assert.Zero(t, byName[name].Size, name)
	}
}

// Special files (here a FIFO) are listed as "other": visible, never opened.
func TestListLibraryDirListsSpecialFiles(t *testing.T) {
	l, lib := seedLibrary(t)
	if err := mkfifo(filepath.Join(lib, "pipe")); err != nil {
		t.Skip("no FIFOs here:", err)
	}
	root, err := l.ListLibraryDir("p", "")
	require.NoError(t, err)
	var kind string
	for _, e := range root {
		if e.Name == "pipe" {
			kind = e.Kind
		}
	}
	assert.Equal(t, "other", kind)
	_, _, err = l.OpenLibraryFile("p", "pipe")
	assert.ErrorIs(t, err, os.ErrNotExist)
}

// A folder of many entries is listed whole: the tree has no cap.
func TestListLibraryDirListsLargeFoldersWhole(t *testing.T) {
	l, lib := seedLibrary(t)
	require.NoError(t, os.MkdirAll(filepath.Join(lib, "big"), 0o755))
	for i := 0; i < 1200; i++ {
		require.NoError(t, os.WriteFile(filepath.Join(lib, "big", fmt.Sprintf("f%04d.txt", i)), nil, 0o644))
	}
	got, err := l.ListLibraryDir("p", "big")
	require.NoError(t, err)
	assert.Len(t, got, 1200)
}

func TestListLibraryDirMissingLibraryIsEmpty(t *testing.T) {
	l := Layout{Root: t.TempDir()}
	got, err := l.ListLibraryDir("p", "")
	require.NoError(t, err)
	assert.Empty(t, got)
}

func TestListLibraryDirErrorKinds(t *testing.T) {
	l, _ := seedLibrary(t)
	_, err := l.ListLibraryDir("p", "nope")
	assert.ErrorIs(t, err, os.ErrNotExist)
	_, err = l.ListLibraryDir("p", "notes.md")
	assert.ErrorIs(t, err, ErrNotDirectory)
	_, err = l.ListLibraryDir("p", "..")
	assert.ErrorIs(t, err, ErrInvalidLibraryPath)
}

// The listing returns the stored basename unchanged. The 12-hex id that
// keeps uploads unique is only smoothed out for display in the frontend (and
// for download names); the tree never rewrites what is on disk.
func TestListLibraryDirKeepsStoredNames(t *testing.T) {
	l := Layout{Root: t.TempDir()}
	lib := l.LibraryDir("p")
	files := []string{
		"uploads/0123456789ab-report final.pdf",
		"uploads/0123456789ab-a-b.txt",
		"uploads/notes.md",
		"outputs/0123456789ab-x.txt",
	}
	for _, f := range files {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(lib, f)), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(lib, f), []byte("x"), 0o644))
	}

	uploads, err := l.ListLibraryDir("p", "uploads")
	require.NoError(t, err)
	assert.Equal(t, []string{
		"0123456789ab-a-b.txt",
		"0123456789ab-report final.pdf",
		"notes.md",
	}, names(uploads), "the stored basename is what the API returns")
	assert.Equal(t, "uploads/0123456789ab-a-b.txt", uploads[0].Path)

	outputs, err := l.ListLibraryDir("p", "outputs")
	require.NoError(t, err)
	assert.Equal(t, []string{"0123456789ab-x.txt"}, names(outputs))
}

// openRel opens a library file the way the HTTP layer does and returns its content.
func openRel(l Layout, rel string) (string, error) {
	f, _, err := l.OpenLibraryFile("p", rel)
	if err != nil {
		return "", err
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	return string(b), err
}

func TestOpenLibraryFileServesOnlyRegularFilesInsideTheLibrary(t *testing.T) {
	l, lib := seedLibrary(t)
	outside := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(outside, "secret"), []byte("s"), 0o644))
	require.NoError(t, os.Symlink(outside, filepath.Join(lib, "linkdir")))
	require.NoError(t, os.Symlink(filepath.Join(outside, "secret"), filepath.Join(lib, "secret-link")))
	require.NoError(t, os.Symlink("../../../../../../../../../../../../etc/passwd", filepath.Join(lib, "relative-escape")))
	require.NoError(t, os.Symlink(filepath.Join(lib, "notes.md"), filepath.Join(lib, "alias.md")))
	require.NoError(t, os.Symlink(filepath.Join(lib, "outputs"), filepath.Join(lib, "out-alias")))
	require.NoError(t, os.Symlink("notes.md", filepath.Join(lib, "rel-alias.md")))

	for _, rel := range []string{"notes.md", "/notes.md", "outputs/run-1/report.md", "outputs/run-2/a.txt"} {
		got, err := openRel(l, rel)
		require.NoError(t, err, rel)
		assert.Equal(t, "x", got, rel)
	}

	// Dot entries are served like any file. Escapes and any symlink (the file
	// itself or an ancestor, absolute, relative, or pointing back into the
	// library) are invalid.
	for _, rel := range []string{".tmp/t1/scratch", ".hidden", ".cache/go-mod/cache.bin"} {
		got, err := openRel(l, rel)
		require.NoError(t, err, rel)
		assert.Equal(t, "x", got, rel)
	}
	for _, rel := range []string{"..", "../p/notes.md", "outputs/../../p/notes.md", "outputs/../notes.md", "./notes.md", "outputs//run-2/a.txt",
		".tmp/.h", "outputs/.x", "linkdir/secret", "secret-link", "relative-escape", "alias.md", "rel-alias.md", "out-alias/run-2/a.txt",
		"outputs/run-1/../../../x", "\u0000", "notes.md\u0000", "no\u0000tes.md"} {
		_, _, err := l.OpenLibraryFile("p", rel)
		require.Error(t, err, rel)
	}
	for _, rel := range []string{"..", "outputs/../notes.md", "linkdir/secret", "secret-link", "alias.md", "out-alias/run-2/a.txt"} {
		_, _, err := l.OpenLibraryFile("p", rel)
		assert.ErrorIs(t, err, ErrInvalidLibraryPath, rel)
	}

	// Missing files and folders are simply not found; case variants are other names.
	for _, rel := range []string{"nope", "outputs", "outputs/run-1", "/etc/passwd", "C:\\Windows\\win.ini", "\\\\host\\share\\f", "a\\..\\notes.md", "%2e%2e/notes.md", "%2e%2e%2fnotes.md"} {
		_, _, err := l.OpenLibraryFile("p", rel)
		assert.ErrorIs(t, err, os.ErrNotExist, rel)
	}
	if _, err := os.Stat(filepath.Join(lib, "NOTES.MD")); err != nil { // a case-sensitive file system
		for _, rel := range []string{"Notes.md", "OUTPUTS/run-2/a.txt", ".TMP/t1/scratch"} {
			_, _, err := l.OpenLibraryFile("p", rel)
			assert.Error(t, err, rel)
		}
	}
	_, _, err := l.OpenLibraryFile("p", "")
	assert.ErrorIs(t, err, ErrInvalidLibraryPath)
	// Backslashes are ordinary name characters here (Windows turns them into separators, so ".." stays refused there too).
	for _, rel := range []string{"..\\notes.md", "..\\..\\etc\\passwd"} {
		_, _, err := l.OpenLibraryFile("p", rel)
		assert.Error(t, err, rel)
	}

	// A project without a library has nothing to open.
	_, _, err = Layout{Root: t.TempDir()}.OpenLibraryFile("p", "notes.md")
	assert.ErrorIs(t, err, os.ErrNotExist)
}

// A writer of the library (a thread) can swap a file for a link while a request is
// being served. Whatever the timing, the content is never from outside the library.
func TestOpenLibraryFileSurvivesFilesBeingSwappedForLinks(t *testing.T) {
	l, lib := seedLibrary(t)
	outside := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(outside, "secret"), []byte("SECRET"), 0o644))
	require.NoError(t, os.MkdirAll(filepath.Join(outside, "dir"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(outside, "dir", "report.md"), []byte("SECRET"), 0o644))

	stop := make(chan struct{})
	var wg sync.WaitGroup
	defer wg.Wait()
	defer close(stop)
	wg.Add(1)
	go func() {
		defer wg.Done()
		file, dir := filepath.Join(lib, "swap.md"), filepath.Join(lib, "swapdir")
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			_ = os.Remove(file)
			_ = os.RemoveAll(dir)
			if i%2 == 0 {
				_ = os.WriteFile(file, []byte("x"), 0o644)
				_ = os.MkdirAll(dir, 0o755)
				_ = os.WriteFile(filepath.Join(dir, "report.md"), []byte("x"), 0o644)
			} else {
				_ = os.Symlink(filepath.Join(outside, "secret"), file)
				_ = os.Symlink(filepath.Join(outside, "dir"), dir)
			}
		}
	}()
	for i := 0; i < 3000; i++ {
		for _, rel := range []string{"swap.md", "swapdir/report.md"} {
			// The file may be caught empty while the swapper is still writing it.
			if got, err := openRel(l, rel); err == nil {
				require.NotContains(t, got, "SECRET", rel)
			}
		}
	}
}

func TestRemoveLibraryFileAppliesTheSameChecks(t *testing.T) {
	l, lib := seedLibrary(t)
	outside := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(outside, "secret"), []byte("s"), 0o644))
	require.NoError(t, os.Symlink(outside, filepath.Join(lib, "linkdir")))
	require.NoError(t, os.Symlink(filepath.Join(outside, "secret"), filepath.Join(lib, "secret-link")))

	for _, rel := range []string{"..", "linkdir/secret", "secret-link", "outputs/../../x"} {
		assert.ErrorIs(t, l.RemoveLibraryFile("p", rel), ErrInvalidLibraryPath, rel)
	}
	for _, rel := range []string{"outputs", "nope"} {
		assert.ErrorIs(t, l.RemoveLibraryFile("p", rel), os.ErrNotExist, rel)
	}
	// Scratch and dotfiles are deletable, like anything else that is listed;
	// deleting through a link is not.
	assert.NoError(t, l.RemoveLibraryFile("p", ".hidden"))
	assert.NoError(t, l.RemoveLibraryFile("p", ".tmp/t1/scratch"))
	assert.NoFileExists(t, filepath.Join(lib, ".tmp/t1/scratch"))
	assert.FileExists(t, filepath.Join(outside, "secret"))
	assert.DirExists(t, filepath.Join(lib, "outputs"))

	require.NoError(t, l.RemoveLibraryFile("p", "notes.md"))
	assert.NoFileExists(t, filepath.Join(lib, "notes.md"))
}

func TestWriteLibraryFileNeverWritesThroughALinkOrOutside(t *testing.T) {
	l := Layout{Root: t.TempDir()}
	lib := l.LibraryDir("p")
	outside := t.TempDir()
	require.NoError(t, os.MkdirAll(lib, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(outside, "target"), []byte("orig"), 0o644))
	// A thread leaves links in its library.
	require.NoError(t, os.Symlink(outside, filepath.Join(lib, "uploads")))
	require.NoError(t, os.Symlink(filepath.Join(outside, "target"), filepath.Join(lib, "report.md")))
	require.NoError(t, os.WriteFile(filepath.Join(lib, "real.md"), []byte("old"), 0o644))
	require.NoError(t, os.Symlink(filepath.Join(lib, "real.md"), filepath.Join(lib, "inner.md")))

	_, err := l.WriteLibraryFile("p", "uploads/a-x.txt", strings.NewReader("pwn"), true)
	assert.ErrorIs(t, err, ErrInvalidLibraryPath)
	_, err = l.WriteLibraryFile("p", "report.md", strings.NewReader("pwn"), false)
	assert.ErrorIs(t, err, ErrInvalidLibraryPath)
	_, err = l.WriteLibraryFile("p", "inner.md", strings.NewReader("pwn"), false)
	assert.ErrorIs(t, err, ErrInvalidLibraryPath)
	for _, rel := range []string{"../x", ".tmp/x", ".tmp/t1/scratch", ".cache/x", "a/../../x", ""} {
		_, err = l.WriteLibraryFile("p", rel, strings.NewReader("pwn"), false)
		assert.ErrorIs(t, err, ErrInvalidLibraryPath, rel)
	}
	// A dot name is a name: the threads' own folders (.tmp, .cache) are the
	// ones a write may not enter.
	_, err = l.WriteLibraryFile("p", ".env", strings.NewReader("A=1"), false)
	require.NoError(t, err)
	_, err = l.WriteLibraryFile("p", "outputs/.gitkeep", strings.NewReader(""), false)
	require.NoError(t, err)

	entries, _ := os.ReadDir(outside)
	assert.Len(t, entries, 1, "nothing was created outside the library")
	b, _ := os.ReadFile(filepath.Join(outside, "target"))
	assert.Equal(t, "orig", string(b))
	b, _ = os.ReadFile(filepath.Join(lib, "real.md"))
	assert.Equal(t, "old", string(b))

	// Normal writes: new folders, overwrite, and exclusive creation.
	n, err := l.WriteLibraryFile("p", "docs/a/b.md", strings.NewReader("hello"), false)
	require.NoError(t, err)
	assert.Equal(t, int64(5), n)
	_, err = l.WriteLibraryFile("p", "docs/a/b.md", strings.NewReader("again"), false)
	require.NoError(t, err)
	b, _ = os.ReadFile(filepath.Join(lib, "docs/a/b.md"))
	assert.Equal(t, "again", string(b))
	_, err = l.WriteLibraryFile("p", "docs/a/b.md", strings.NewReader("x"), true)
	assert.ErrorIs(t, err, os.ErrExist)
}
