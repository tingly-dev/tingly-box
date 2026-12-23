package session

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// Older Claude Code versions named a directory's history differently (only the
// separators replaced): such a directory is listed after today's.
func TestLocalSessionDirsFindsALegacyDirectory(t *testing.T) {
	projects := t.TempDir()
	s, err := NewStore(projects)
	require.NoError(t, err)
	folder := "/work/my.app_v2"
	legacy := filepath.Join(projects, "-work-my.app_v2")
	require.NotEqual(t, legacy, s.GetProjectSessionsDir(folder))
	require.NoError(t, os.MkdirAll(legacy, 0o755))
	require.Equal(t, []string{s.GetProjectSessionsDir(folder), legacy}, s.LocalSessionDirs(folder))
}

func TestLocalSessionDirsListsOnlyWhatExists(t *testing.T) {
	s, err := NewStore(t.TempDir())
	require.NoError(t, err)
	// Today's directory is always first, whether or not it exists yet.
	require.Equal(t, []string{s.GetProjectSessionsDir("/work/app")}, s.LocalSessionDirs("/work/app"))
}
