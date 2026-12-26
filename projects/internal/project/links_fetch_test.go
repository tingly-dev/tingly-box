package project

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/project/gitcli"
	"github.com/tingly-dev/tingly-box/projects/internal/project/github"
)

// fetch is how a thread gets what others merged: the host fetches through the
// tools' own route (https, the tools' credential, none of the checkout's git
// setup), moves only origin's remote-tracking branches, and says how far the
// thread's branch is from its base. It changes no branch, so it asks no one.
// See .design/github-tools.md ("Fetch").

// pushToRemote adds a commit to branch on GitHub (the fixture's bare
// repository) from another clone, as a merge by someone else would, and
// returns it.
func (f *linksFixture) pushToRemote(t *testing.T, branch string) string {
	t.Helper()
	other := t.TempDir()
	run(t, other, "git", "clone", "-q", "-b", branch, f.remote, ".")
	run(t, other, "git", "commit", "-q", "--allow-empty", "-m", "merged elsewhere")
	run(t, other, "git", "push", "-q", "origin", branch)
	return run(t, f.remote, "git", "rev-parse", branch)
}

func TestFetchBringsTheBaseInAndMovesNoBranch(t *testing.T) {
	f := newLinksFixture(t)
	cs, _ := f.client(t, f.worker.ID)
	head := run(t, f.repo, "git", "rev-parse", "HEAD")
	localMain := run(t, f.repo, "git", "rev-parse", "main")
	theirs := f.pushToRemote(t, "main")
	// origin's URL in the checkout leads nowhere: the tools never fetch over it.
	run(t, f.repo, "git", "config", "--unset", "url."+f.remote+".insteadOf")

	out, isErr := f.call(t, cs, "fetch", map[string]any{})
	require.False(t, isErr, out)
	assert.Equal(t, theirs, run(t, f.repo, "git", "rev-parse", "refs/remotes/origin/main"), "origin/main is GitHub's")
	run(t, f.repo, "git", "cat-file", "-e", theirs+"^{commit}") // the objects are in the checkout, not in a scratch repository
	assert.Equal(t, head, run(t, f.repo, "git", "rev-parse", "HEAD"), "the thread's branch does not move")
	assert.Equal(t, localMain, run(t, f.repo, "git", "rev-parse", "main"), "no local branch moves")
	assert.Contains(t, out, "tp/work is 1 commit ahead of origin/main and 1 commit behind")
	assert.Contains(t, out, "git merge origin/main")
	assert.NotContains(t, out, "uncommitted")
	assert.Empty(t, f.approvals, "a fetch asks no one")
	assert.NotContains(t, out, fakeToken)

	// Up to date: said as such.
	run(t, f.repo, "git", "merge", "-q", "--no-edit", "origin/main")
	out, isErr = f.call(t, cs, "fetch", map[string]any{})
	require.False(t, isErr, out)
	assert.Contains(t, out, "has everything on origin/main")
}

func TestFetchReportsTheOwnBranchOnGitHubAndUncommittedWork(t *testing.T) {
	f := newLinksFixture(t)
	cs, _ := f.client(t, f.worker.ID)
	_, isErr := f.call(t, cs, "create_pr", map[string]any{"title": "x"})
	require.False(t, isErr)
	theirs := f.pushToRemote(t, "tp/work")
	require.NoError(t, os.WriteFile(filepath.Join(f.repo, "wip.txt"), []byte("wip\n"), 0o644))

	out, isErr := f.call(t, cs, "fetch", map[string]any{})
	require.False(t, isErr, out)
	assert.Equal(t, theirs, run(t, f.repo, "git", "rev-parse", "refs/remotes/origin/tp/work"))
	assert.Contains(t, out, "origin/tp/work has 1 commit this branch does not")
	assert.Contains(t, out, "uncommitted")
}

// A branch deleted on GitHub (after its PR merged) leaves its tracking ref
// behind, which create_pr's lease then trips on: fetch drops it, as --prune.
func TestFetchDropsTheTrackingRefOfABranchGoneFromGitHub(t *testing.T) {
	f := newLinksFixture(t)
	cs, _ := f.client(t, f.worker.ID)
	_, isErr := f.call(t, cs, "create_pr", map[string]any{"title": "x"})
	require.False(t, isErr)
	run(t, f.remote, "git", "branch", "-D", "tp/work")

	out, isErr := f.call(t, cs, "fetch", map[string]any{})
	require.False(t, isErr, out)
	assert.Contains(t, out, "tp/work is no longer on GitHub")
	_, err := gitcli.Run(t.Context(), f.repo, "rev-parse", "--verify", "--quiet", "refs/remotes/origin/tp/work")
	assert.Error(t, err, "the stale tracking ref is gone")
	assert.Equal(t, "tp/work", run(t, f.repo, "git", "branch", "--show-current"), "the local branch stays")
}

func TestFetchNamesAnotherBranch(t *testing.T) {
	f := newLinksFixture(t)
	cs, _ := f.client(t, f.worker.ID)
	f.stackBranch(t, "tp/lower", "main")
	run(t, f.repo, "git", "push", "-q", "origin", "tp/lower")
	run(t, f.repo, "git", "update-ref", "-d", "refs/remotes/origin/tp/lower")
	theirs := run(t, f.remote, "git", "rev-parse", "tp/lower")

	out, isErr := f.call(t, cs, "fetch", map[string]any{"branch": "tp/lower"})
	require.False(t, isErr, out)
	assert.Equal(t, theirs, run(t, f.repo, "git", "rev-parse", "refs/remotes/origin/tp/lower"))

	out, isErr = f.call(t, cs, "fetch", map[string]any{"branch": "--upload-pack=x"})
	require.True(t, isErr, out)
	out, isErr = f.call(t, cs, "fetch", map[string]any{"branch": "nowhere"})
	require.True(t, isErr, out)
	assert.Contains(t, out, "nowhere is not on GitHub")
}

func TestFetchWithoutGitHubSignInSaysSo(t *testing.T) {
	f := newLinksFixture(t)
	f.gh.tokenFail = github.ErrUnavailable
	cs, _ := f.client(t, f.worker.ID)
	out, isErr := f.call(t, cs, "fetch", map[string]any{})
	require.True(t, isErr)
	assert.Contains(t, out, "gh auth login")
}

// A fetch that fails moves nothing: origin/main stays where it was.
func TestFetchThatFailsMovesNothing(t *testing.T) {
	f := newLinksFixture(t)
	cs, _ := f.client(t, f.worker.ID)
	before := run(t, f.repo, "git", "rev-parse", "refs/remotes/origin/main")
	f.pushToRemote(t, "main")
	f.gh.gitURL = filepath.Join(t.TempDir(), "gone.git")

	out, isErr := f.call(t, cs, "fetch", map[string]any{})
	require.True(t, isErr, out)
	assert.Contains(t, out, "fetching from GitHub failed")
	assert.Equal(t, before, run(t, f.repo, "git", "rev-parse", "refs/remotes/origin/main"))
	assert.NotContains(t, out, fakeToken)
}

// A remote that never answers is stopped at the timeout, and nothing moves.
func TestFetchStopsAtTheTimeout(t *testing.T) {
	f := newLinksFixture(t)
	cs, _ := f.client(t, f.worker.ID)
	before := run(t, f.repo, "git", "rev-parse", "refs/remotes/origin/main")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	var mu sync.Mutex
	var conns []net.Conn
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns = append(conns, c) // accepted, never answered
			mu.Unlock()
		}
	}()
	t.Cleanup(func() {
		ln.Close()
		mu.Lock()
		defer mu.Unlock()
		for _, c := range conns {
			c.Close()
		}
	})
	f.gh.gitURL = "http://" + ln.Addr().String() + "/acme/widgets.git"
	f.links.FetchTimeout = 500 * time.Millisecond

	start := time.Now()
	out, isErr := f.call(t, cs, "fetch", map[string]any{})
	require.True(t, isErr, out)
	assert.Contains(t, out, "did not finish within 500ms")
	assert.Less(t, time.Since(start), 10*time.Second, "the call does not hang on git's helper")
	assert.Equal(t, before, run(t, f.repo, "git", "rev-parse", "refs/remotes/origin/main"))
}

// Calls at once on one checkout all succeed and agree on GitHub's commit.
func TestFetchConcurrentCallsOnOneCheckout(t *testing.T) {
	f := newLinksFixture(t)
	theirs := f.pushToRemote(t, "main")
	th := f.thread(t)
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = f.links.Fetch(t.Context(), th, "")
		}()
	}
	wg.Wait()
	for _, err := range errs {
		require.NoError(t, err)
	}
	assert.Equal(t, theirs, run(t, f.repo, "git", "rev-parse", "refs/remotes/origin/main"))
	run(t, f.repo, "git", "fsck", "--no-dangling")
}

// Worktrees of one checkout share its objects and origin's refs, so they
// share one lock: a fetch from another worktree waits for the running one.
func TestFetchLockIsSharedByTheCheckoutsWorktrees(t *testing.T) {
	f := newLinksFixture(t)
	theirs := f.pushToRemote(t, "main")
	wt := filepath.Join(t.TempDir(), "wt")
	run(t, f.repo, "git", "worktree", "add", "-q", "-b", "tp/other", wt, "main")
	other := *f.thread(t)
	other.Cwd, other.Branch = wt, "tp/other"

	common := run(t, f.repo, "git", "rev-parse", "--path-format=absolute", "--git-common-dir")
	unlock, err := github.LockRepo(t.Context(), common)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	_, err = f.links.Fetch(ctx, &other, "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "another fetch of this repository was still running")
	assert.NotEqual(t, theirs, run(t, wt, "git", "rev-parse", "refs/remotes/origin/main"), "nothing fetched while waiting")

	unlock()
	out, err := f.links.Fetch(t.Context(), &other, "")
	require.NoError(t, err)
	assert.Contains(t, out, "tp/other is 0 commits ahead")
	assert.Equal(t, theirs, run(t, f.repo, "git", "rev-parse", "refs/remotes/origin/main"), "the worktree's fetch is the checkout's")
}
