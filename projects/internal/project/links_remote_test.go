package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/gittest"
	"github.com/tingly-dev/tingly-box/projects/internal/project/github"
)

func TestCreatePRPushesAnSSHOriginWithoutItsSSHOrHooks(t *testing.T) {
	f := newLinksFixture(t)
	run(t, f.repo, "git", "remote", "set-url", "origin", "git@github.com:acme/widgets.git")
	ssh, sshRan := gittest.MarkerScript(t, t.TempDir(), "ssh", github.TokenEnv)
	run(t, f.repo, "git", "config", "core.sshCommand", ssh)
	_, hookRan := gittest.MarkerScript(t, filepath.Join(f.repo, ".git", "hooks"), "pre-push", github.TokenEnv)
	cs, _ := f.client(t, f.worker.ID)

	out, isErr := f.call(t, cs, "create_pr", map[string]any{"title": "Add a"})
	require.False(t, isErr, out)
	assert.Contains(t, out, "opened PR")
	gittest.AssertNotRun(t, sshRan, "origin's SSH")
	gittest.AssertNotRun(t, hookRan, "the checkout's pre-push hook")

	head := run(t, f.repo, "git", "rev-parse", "tp/work")
	assert.Equal(t, head, run(t, f.remote, "git", "rev-parse", "refs/heads/tp/work"), "the branch reached the repository")
	assert.Equal(t, head, run(t, f.repo, "git", "rev-parse", "refs/remotes/origin/tp/work"), "origin's tracking branch moved as a push to origin would")
	assert.Equal(t, "git@github.com:acme/widgets.git", run(t, f.repo, "git", "config", "--get", "remote.origin.url"), "origin is never rewritten")
	assertNoTokenUnder(t, filepath.Join(f.repo, ".git"))
	assertNoTokenUnder(t, f.remote)
	assert.NotContains(t, out, fakeToken)
}

func TestCreatePRFromAWorktreeOfAShallowClone(t *testing.T) {
	f := newLinksFixture(t)
	// A shallow clone of what GitHub has, and a worktree of it.
	clone := filepath.Join(t.TempDir(), "clone")
	run(t, f.repo, "git", "clone", "-q", "--depth=1", "--branch", "main", "file://"+f.remote, clone)
	run(t, clone, "git", "remote", "set-url", "origin", "git@github.com:acme/widgets.git")
	wt := filepath.Join(t.TempDir(), "wt")
	run(t, clone, "git", "worktree", "add", "-q", "-b", "tp/shallow", wt)
	require.NoError(t, os.WriteFile(filepath.Join(wt, "b.txt"), []byte("b\n"), 0o644))
	run(t, wt, "git", "add", ".")
	run(t, wt, "git", "commit", "-qm", "b")
	f.worker.Cwd, f.worker.Branch = wt, "tp/shallow"
	require.NoError(t, f.store.SaveThread(f.worker))
	cs, _ := f.client(t, f.worker.ID)

	out, isErr := f.call(t, cs, "create_pr", map[string]any{"title": "Add b"})
	require.False(t, isErr, out)
	assert.Equal(t, run(t, wt, "git", "rev-parse", "HEAD"), run(t, f.remote, "git", "rev-parse", "refs/heads/tp/shallow"))
	assert.Equal(t, run(t, wt, "git", "rev-parse", "HEAD"), run(t, wt, "git", "rev-parse", "refs/remotes/origin/tp/shallow"))
}

func TestCreatePRWithoutATokenPushesNothing(t *testing.T) {
	f := newLinksFixture(t)
	run(t, f.repo, "git", "remote", "set-url", "origin", "git@github.com:acme/widgets.git")
	f.gh.tokenFail = github.ErrGitHubUnavailable
	cs, _ := f.client(t, f.worker.ID)

	out, isErr := f.call(t, cs, "create_pr", map[string]any{"title": "Add a"})
	require.True(t, isErr, out)
	assert.Contains(t, out, "gh is missing or not signed in")
	assert.Empty(t, run(t, f.remote, "git", "branch", "--list", "tp/work"), "nothing was pushed")
	for _, c := range f.gh.called() {
		assert.NotContains(t, c, "create-pr")
	}
}

func TestAPushFailureNeverCarriesTheToken(t *testing.T) {
	f := newLinksFixture(t)
	// A hook that prints its environment: the token must not come back.
	hook := filepath.Join(f.remote, "hooks", "pre-receive")
	require.NoError(t, os.MkdirAll(filepath.Dir(hook), 0o755))
	require.NoError(t, os.WriteFile(hook, []byte("#!/bin/sh\necho \"leak $"+github.TokenEnv+"\" >&2\nexit 1\n"), 0o755))
	cs, _ := f.client(t, f.worker.ID)

	out, isErr := f.call(t, cs, "create_pr", map[string]any{"title": "x"})
	require.True(t, isErr, out)
	assert.Contains(t, out, "pushing tp/work failed")
	assert.Contains(t, out, "leak [redacted]")
	assert.NotContains(t, out, fakeToken)
}

// assertNoTokenUnder fails when any file under dir holds the fake token.
func assertNoTokenUnder(t *testing.T, dir string) {
	t.Helper()
	require.NoError(t, filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		if err == nil && strings.Contains(string(b), fakeToken) {
			t.Errorf("%s holds the token", path)
		}
		return nil
	}))
}
