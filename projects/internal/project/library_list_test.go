package project

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A single entry the walk cannot read (a scratch folder a sandbox left mode
// 000 under .tmp, say) is skipped; the rest of the library is still listed.
func TestListLibrarySkipsUnreadableEntries(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads past mode 0000")
	}
	l, lib := seedLibrary(t)
	locked := filepath.Join(lib, ".tmp", "t1", "oracle", "verifier")
	require.NoError(t, os.MkdirAll(locked, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(locked, "probe.txt"), []byte("x"), 0o644))
	require.NoError(t, os.Chmod(locked, 0o000))
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	files, err := l.ListLibrary("p")
	require.NoError(t, err)
	paths := map[string]bool{}
	for _, f := range files {
		paths[f.Path] = true
	}
	for _, want := range []string{"notes.md", ".tmp/t1/scratch", "outputs/run-1/report.md", "outputs/run-2/a.txt", "uploads/z.png", ".cache/go-mod/cache.bin"} {
		assert.True(t, paths[want], want)
	}
	assert.NotContains(t, paths, ".tmp/t1/oracle/verifier/probe.txt")
}

// An unreadable library root stays fatal: it is not one entry under the
// library but the library itself.
func TestListLibraryUnreadableRootIsAnError(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads past mode 0000")
	}
	l, lib := seedLibrary(t)
	require.NoError(t, os.Chmod(lib, 0o000))
	t.Cleanup(func() { _ = os.Chmod(lib, 0o755) })

	_, err := l.ListLibrary("p")
	require.Error(t, err)
	assert.ErrorIs(t, err, fs.ErrPermission)
}
