package project

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// gitStatusFixture is a project whose directory is a clone of a bare origin,
// with a thread on its own branch and worktree, and a second clone ("github")
// that merges on origin the way GitHub would.
type gitStatusFixture struct {
	store  *db.Store
	c      *Coordinator
	p      *db.Project
	repo   string
	origin string
	github string
	thread *db.Thread
	wt     string
}

func newGitStatusFixture(t *testing.T) *gitStatusFixture {
	t.Helper()
	seed := newRepo(t)
	origin := filepath.Join(t.TempDir(), "origin.git")
	run(t, seed, "git", "clone", "-q", "--bare", seed, origin)
	repo := filepath.Join(t.TempDir(), "repo")
	run(t, seed, "git", "clone", "-q", origin, repo)
	github := filepath.Join(t.TempDir(), "github")
	run(t, seed, "git", "clone", "-q", origin, github)

	store, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	p := mkProject(t, store, &db.Project{Name: "G", Repos: []db.Repo{{Path: repo, BaseBranch: "main"}}})
	wt := filepath.Join(t.TempDir(), "wt")
	require.NoError(t, AddWorktree(context.Background(), repo, wt, "tp/a", "main"))
	th := &db.Thread{ProjectID: p.ID, ParentID: p.MainThreadID, Agent: db.AgentClaudeCode, Title: "Add feature",
		RepoPath: repo, Branch: "tp/a", BaseBranch: "main", Cwd: wt}
	require.NoError(t, store.CreateThread(th))
	f := &gitStatusFixture{store: store, c: &Coordinator{store: store}, p: p, repo: repo, origin: origin, github: github, thread: th, wt: wt}
	t.Cleanup(func() { f.forgetFetch() })
	return f
}

// forgetFetch lets the next call fetch again instead of waiting a minute.
func (f *gitStatusFixture) forgetFetch() {
	originFetches.mu.Lock()
	delete(originFetches.last, filepath.Clean(f.repo))
	originFetches.mu.Unlock()
}

func (f *gitStatusFixture) status(t *testing.T, in gitStatusInput) string {
	t.Helper()
	out, err := f.c.gitStatus(context.Background(), f.p, in)
	require.NoError(t, err)
	return out
}

func commitFile(t *testing.T, dir, name, content, msg string) string {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644))
	run(t, dir, "git", "add", name)
	run(t, dir, "git", "commit", "-qm", msg)
	return run(t, dir, "git", "rev-parse", "HEAD")
}

// The examples the coordinator used to wake a thread for: what a branch has,
// whether it is pushed, its worktree, and whether it landed after a squash
// merge on GitHub.
func TestGitStatusOfAThreadThroughASquashMerge(t *testing.T) {
	f := newGitStatusFixture(t)
	commitFile(t, f.wt, "feature.txt", "one\n", "add feature")
	require.NoError(t, os.WriteFile(filepath.Join(f.wt, "notes.txt"), []byte("wip"), 0o644))

	out := f.status(t, gitStatusInput{ThreadID: "#" + itoa(f.thread.Seq)})
	assert.Contains(t, out, `thread #`+itoa(f.thread.Seq))
	assert.Contains(t, out, "origin: fetched just now")
	assert.Contains(t, out, "tp/a vs origin/main: ahead=1 behind=0 landed=no conflicts=no")
	assert.Contains(t, out, "add feature")
	assert.Contains(t, out, "+1 -0 feature.txt")
	assert.Contains(t, out, "push: not on origin")
	assert.Contains(t, out, "worktree: 1 uncommitted change: ?? notes.txt")
	assert.Contains(t, out, "PRs: none recorded")
	assert.Contains(t, out, `trust="relay"`, "commit subjects are a thread's words")

	// Pushed, then squash-merged on GitHub; the branch is not an ancestor of
	// main, but its changes are all there.
	run(t, f.wt, "git", "push", "-q", "origin", "tp/a")
	run(t, f.github, "git", "fetch", "-q", "origin")
	run(t, f.github, "git", "merge", "-q", "--squash", "origin/tp/a")
	run(t, f.github, "git", "commit", "-qm", "Add feature (#7)")
	squash := run(t, f.github, "git", "rev-parse", "HEAD")
	run(t, f.github, "git", "push", "-q", "origin", "main")

	out = f.status(t, gitStatusInput{ThreadID: f.thread.ID[:8]})
	assert.Contains(t, out, "fetched", "within a minute the earlier fetch is reused")
	assert.Contains(t, out, "landed=no", "origin/main is as of the last fetch")
	f.forgetFetch()
	out = f.status(t, gitStatusInput{ThreadID: f.thread.ID[:8]})
	assert.Contains(t, out, "origin: fetched just now")
	assert.Contains(t, out, "tp/a vs origin/main: ahead=1 behind=1 landed=yes, its changes are already in origin/main (squash-merged or cherry-picked)")
	assert.Contains(t, out, "push: unpushed=0 behind_origin=0")

	// A commit: in main, and the PR its subject names.
	out = f.status(t, gitStatusInput{Commit: squash[:10]})
	assert.Contains(t, out, `"Add feature (#7)"`)
	assert.Contains(t, out, "in origin/main: yes")
	assert.Contains(t, out, "names PR #7")
}

func TestGitStatusConflictsAndCommitOwner(t *testing.T) {
	f := newGitStatusFixture(t)
	own := commitFile(t, f.wt, "README.md", "thread\n", "edit readme in thread")
	commitFile(t, f.github, "README.md", "main\n", "edit readme on main")
	run(t, f.github, "git", "push", "-q", "origin", "main")

	run(t, f.repo, "git", "fetch", "-q", "origin") // what the tool's fetch would bring
	before := run(t, f.repo, "git", "show-ref")
	objects := run(t, f.repo, "git", "count-objects")
	out := f.status(t, gitStatusInput{Branch: "tp/a"})
	assert.Contains(t, out, `thread #`, "a thread's branch is read with the thread")
	assert.Contains(t, out, "ahead=1 behind=1 landed=no conflicts=yes, 1 file: README.md")
	// Nothing moved: the merge check writes no ref and no object.
	after := run(t, f.repo, "git", "show-ref")
	assert.Equal(t, before, after)
	assert.Equal(t, objects, run(t, f.repo, "git", "count-objects"), "no loose objects from the merge check")

	// A commit main lacks names the thread whose branch has it.
	out = f.status(t, gitStatusInput{Commit: own})
	assert.Contains(t, out, "in origin/main: no")
	assert.Contains(t, out, "on branches: tp/a")
	assert.Contains(t, out, `thread #`+itoa(f.thread.Seq)+` `+short(f.thread.ID)+` "Add feature" has it on its branch tp/a`)

	// Against another base, as origin has it.
	run(t, f.github, "git", "push", "-q", "origin", "HEAD:refs/heads/release")
	f.forgetFetch()
	out = f.status(t, gitStatusInput{ThreadID: f.thread.ID, Base: "origin/release"})
	assert.Contains(t, out, "base=release")
	assert.Contains(t, out, "tp/a vs origin/release: ahead=1 behind=1")
}

func TestGitStatusOfAPRFromTheRecord(t *testing.T) {
	f := newGitStatusFixture(t)
	commitFile(t, f.wt, "x.txt", "x\n", "x")
	read := time.Now().Add(-3 * time.Minute)
	require.NoError(t, f.store.UpdateThreadLinks(f.thread.ID, func([]db.ThreadLink) []db.ThreadLink {
		return []db.ThreadLink{
			{Kind: db.LinkPR, Repo: "o/r", Number: 12, Title: "X", State: db.LinkStateOpen, Head: "tp/a", Base: "main", URL: "https://github.com/o/r/pull/12",
				CI: "failing", MergeState: "blocked", RefreshedAt: read,
				Checks: &db.LinkChecks{Passing: 3, Failing: 2, Failed: []db.LinkCheck{{Name: "lint"}, {Name: "go-test"}}}},
			{Kind: db.LinkPR, Repo: "o/r", Number: 9, State: db.LinkStateMerged, Head: "tp/old", Base: "main", RefreshedAt: read},
		}
	}))
	out := f.status(t, gitStatusInput{PR: 12})
	assert.Contains(t, out, "branch=tp/a")
	assert.Contains(t, out, "tp/a vs origin/main: ahead=1")
	assert.Contains(t, out, `#12 "X" state=open branch=tp/a→main draft=false checks=failing merge=blocked (passing=3 failing=2 pending=0 failed: lint, go-test)`)
	assert.Contains(t, out, "read 3m0s ago")
	assert.NotContains(t, out, "#9 ", "only the PR asked about")

	// A PR whose branch is gone after the merge.
	out = f.status(t, gitStatusInput{PR: 9})
	assert.Contains(t, out, "the branch tp/old is neither local nor on origin")
	assert.Contains(t, out, "#9")
}

func TestGitStatusRefusesBadInput(t *testing.T) {
	f := newGitStatusFixture(t)
	for _, c := range []struct {
		in   gitStatusInput
		want string
	}{
		{gitStatusInput{}, "exactly one"},
		{gitStatusInput{ThreadID: "#1", Branch: "main"}, "exactly one"},
		{gitStatusInput{Branch: "--upload-pack=x"}, "not a branch name"},
		{gitStatusInput{Branch: "a..b"}, "not a branch name"},
		{gitStatusInput{Branch: "main", Base: "-x"}, "base"},
		{gitStatusInput{Commit: "HEAD"}, "not a commit id"},
		{gitStatusInput{Commit: "deadbeef"}, "no commit deadbeef"},
		{gitStatusInput{PR: 999}, "PR #999 is in no thread's record"},
		{gitStatusInput{Branch: "main", Repo: "/elsewhere"}, "not part of this project"},
		{gitStatusInput{ThreadID: "#99"}, "#99"},
	} {
		_, err := f.c.gitStatus(context.Background(), f.p, c.in)
		require.Error(t, err, "%+v", c.in)
		assert.Contains(t, err.Error(), c.want, "%+v", c.in)
	}
}

// The answer is bounded however big the branch is.
func TestGitStatusIsBounded(t *testing.T) {
	f := newGitStatusFixture(t)
	for i := 0; i < 25; i++ {
		name := "f" + itoa(i) + ".txt"
		require.NoError(t, os.WriteFile(filepath.Join(f.wt, name), []byte(strings.Repeat("x\n", 10)), 0o644))
	}
	for i := 0; i < 25; i++ {
		commitFile(t, f.wt, "g"+itoa(i)+".txt", "y\n", "commit "+itoa(i))
	}
	run(t, f.wt, "git", "add", ".")
	run(t, f.wt, "git", "commit", "-qm", "many files")
	for i := 0; i < 15; i++ {
		require.NoError(t, os.WriteFile(filepath.Join(f.wt, "dirty"+itoa(i)), nil, 0o644))
	}
	out := f.status(t, gitStatusInput{ThreadID: f.thread.ID})
	assert.Contains(t, out, "commits not in origin/main (26, newest first)")
	assert.Contains(t, out, "… 6 more")
	assert.Contains(t, out, "files changed vs origin/main: 50")
	assert.Contains(t, out, "… 20 more")
	assert.Contains(t, out, "15 uncommitted changes")
	assert.Contains(t, out, "and 5 more")
	assert.Less(t, len(out), gitStatusMaxChars+500)
}
