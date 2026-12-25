// Package gittest holds the git helpers tests share across Projects' packages:
// running a command in a directory and making a repository with one commit.
package gittest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Run runs args[0] with the rest as arguments in dir, with a fixed git author
// and committer, fails the test on an error and returns the trimmed output.
func Run(t testing.TB, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	return strings.TrimSpace(string(out))
}

// NewRepo makes a repository on main with one commit (README.md) in a
// temporary directory and returns its path.
func NewRepo(t testing.TB) string {
	t.Helper()
	dir := t.TempDir()
	Run(t, dir, "git", "init", "-q", "-b", "main")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "README.md"), []byte("hi\n"), 0o644))
	Run(t, dir, "git", "add", ".")
	Run(t, dir, "git", "commit", "-qm", "init")
	return dir
}
