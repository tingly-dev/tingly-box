//go:build unix

package project

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// Permission failures are refused cleanly: a directory that cannot be listed,
// and a parent that cannot take a new folder (chmod 0500: read and enter, no
// write).
func TestBrowseDirectoriesPermissionErrors(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads and writes everything")
	}
	home := t.TempDir()
	unreadable := filepath.Join(home, "unreadable")
	readonly := filepath.Join(home, "readonly")
	require.NoError(t, os.Mkdir(unreadable, 0o300))
	require.NoError(t, os.Mkdir(readonly, 0o500))
	t.Cleanup(func() {
		_ = os.Chmod(unreadable, 0o700)
		_ = os.Chmod(readonly, 0o700)
	})

	_, err := browseDirectories(home, nil, "unreadable", false)
	require.Error(t, err)

	_, err = createFolder(home, nil, "readonly", "new")
	require.Error(t, err)
	require.NoDirExists(t, filepath.Join(readonly, "new"))
}
