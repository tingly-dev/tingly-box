package projects_test

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects"
)

// RunGit returns git's output byte for byte (a stored file keeps its last
// newline) and never follows a GIT_DIR from the host's environment.
func TestRunGit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	ctx := context.Background()
	other, dir := t.TempDir(), t.TempDir()
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	_, err := projects.RunGit(ctx, dir, "init", "-q")
	require.NoError(t, err)
	require.DirExists(t, filepath.Join(dir, ".git"))
	require.NoDirExists(t, filepath.Join(other, ".git"))

	body := []byte("line\n\n")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a.txt"), body, 0o644))
	oid, err := projects.RunGit(ctx, dir, "hash-object", "-w", "a.txt")
	require.NoError(t, err)
	got, err := projects.RunGit(ctx, dir, "cat-file", "blob", string(bytes.TrimSpace(oid)))
	require.NoError(t, err)
	require.Equal(t, body, got)

	_, err = projects.RunGit(ctx, dir, "rev-parse", "--verify", "nope")
	require.ErrorContains(t, err, "Needed a single revision")
	require.NotContains(t, err.Error(), "rev-parse", "git's words only, not the command line")
}
