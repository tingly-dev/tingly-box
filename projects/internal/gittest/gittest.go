// Package gittest holds the git helpers tests share across Projects' packages:
// running a command in a directory and making a repository with one commit.
package gittest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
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

// MarkerScript writes an executable named name in dir that, when it runs,
// writes the value of the environment variable echoVar to a marker file and
// fails. A test puts it where a hook, an SSH command or a credential helper
// would be, then checks with AssertNotRun that git never ran it.
func MarkerScript(t testing.TB, dir, name, echoVar string) (script, marker string) {
	t.Helper()
	marker = filepath.Join(t.TempDir(), name+"-ran")
	script = filepath.Join(dir, name)
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(script, []byte("#!/bin/sh\necho \"$"+echoVar+"\" > "+marker+"\nexit 1\n"), 0o755))
	return script, marker
}

// AssertNotRun fails the test when marker exists, that is when the
// MarkerScript it belongs to ran; what names the script in the message.
func AssertNotRun(t testing.TB, marker, what string) {
	t.Helper()
	_, err := os.Stat(marker)
	assert.True(t, os.IsNotExist(err), "%s ran", what)
}
