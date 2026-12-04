package project

import (
	"os"
	"testing"
)

// TestMain gives git a committer identity, so the merges the code under test
// runs work on machines without one (CI runners), and stops git from finding a
// repository above the test temp root.
//
// t.TempDir() is created under os.TempDir(). When that lives inside a git
// worktree — a user whose home is a repo, and a TMPDIR under it — every
// "plain directory" in a test is really inside that repository, so
// `git rev-parse --show-toplevel` returns the home repo instead of failing and
// directory inspection reports the wrong root. The ceiling makes the temp root
// its own world: a .git created inside it is still found, one above it is not.
func TestMain(m *testing.M) {
	for k, v := range map[string]string{
		"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@t",
		"GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@t",
	} {
		os.Setenv(k, v)
	}
	os.Setenv("GIT_CEILING_DIRECTORIES", ceiling(os.Getenv("GIT_CEILING_DIRECTORIES")))
	os.Exit(m.Run())
}

// ceiling adds the test temp root to GIT_CEILING_DIRECTORIES, keeping any the
// user set.
func ceiling(existing string) string {
	root := os.TempDir()
	if existing == "" {
		return root
	}
	return existing + string(os.PathListSeparator) + root
}
