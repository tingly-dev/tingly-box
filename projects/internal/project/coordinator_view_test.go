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
	gh     *fakeGitHub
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
	// origin is a GitHub repository by its URL; git reaches the bare copy.
	run(t, repo, "git", "config", "remote.origin.url", "https://github.com/acme/widgets.git")
	run(t, repo, "git", "config", "url."+origin+".insteadOf", "https://github.com/acme/widgets.git")
	gh := newFakeGitHub()
	links := NewLinks(store, gh, nil)
	threads := &Threads{store: store, links: func() *Links { return links }}
	f := &gitStatusFixture{store: store, c: &Coordinator{store: store, threads: threads}, gh: gh, p: p, repo: repo, origin: origin, github: github, thread: th, wt: wt}
	t.Cleanup(func() { f.forgetFetch() })
	return f
}

// forgetFetch lets the next call fetch again instead of waiting a minute.
func (f *gitStatusFixture) forgetFetch() {
	originFetches.mu.Lock()
	delete(originFetches.last, filepath.Clean(f.repo))
	originFetches.mu.Unlock()
}

func (f *gitStatusFixture) status(t *testing.T, in coordinatorViewInput) string {
	t.Helper()
	out, err := f.c.coordinatorView(context.Background(), f.p, in)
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
func TestCoordinatorViewOfAThreadThroughASquashMerge(t *testing.T) {
	f := newGitStatusFixture(t)
	commitFile(t, f.wt, "feature.txt", "one\n", "add feature")
	require.NoError(t, os.WriteFile(filepath.Join(f.wt, "notes.txt"), []byte("wip"), 0o644))

	out := f.status(t, coordinatorViewInput{ThreadID: "#" + itoa(f.thread.Seq)})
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

	out = f.status(t, coordinatorViewInput{ThreadID: f.thread.ID[:8]})
	assert.Contains(t, out, "fetched", "within a minute the earlier fetch is reused")
	assert.Contains(t, out, "landed=no", "origin/main is as of the last fetch")
	f.forgetFetch()
	out = f.status(t, coordinatorViewInput{ThreadID: f.thread.ID[:8]})
	assert.Contains(t, out, "origin: fetched just now")
	assert.Contains(t, out, "tp/a vs origin/main: ahead=1 behind=1 landed=yes, its changes are already in origin/main (squash-merged or cherry-picked)")
	assert.Contains(t, out, "push: unpushed=0 behind_origin=0")

	// A commit: in main, and the PR its subject names.
	out = f.status(t, coordinatorViewInput{Commit: squash[:10]})
	assert.Contains(t, out, `"Add feature (#7)"`)
	assert.Contains(t, out, "in origin/main: yes")
	assert.Contains(t, out, "names PR #7")
}

func TestCoordinatorViewConflictsAndCommitOwner(t *testing.T) {
	f := newGitStatusFixture(t)
	own := commitFile(t, f.wt, "README.md", "thread\n", "edit readme in thread")
	commitFile(t, f.github, "README.md", "main\n", "edit readme on main")
	run(t, f.github, "git", "push", "-q", "origin", "main")

	run(t, f.repo, "git", "fetch", "-q", "origin") // what the tool's fetch would bring
	before := run(t, f.repo, "git", "show-ref")
	objects := run(t, f.repo, "git", "count-objects")
	out := f.status(t, coordinatorViewInput{Branch: "tp/a"})
	assert.Contains(t, out, `thread #`, "a thread's branch is read with the thread")
	assert.Contains(t, out, "ahead=1 behind=1 landed=no conflicts=yes, 1 file: README.md")
	// Nothing moved: the merge check writes no ref and no object.
	after := run(t, f.repo, "git", "show-ref")
	assert.Equal(t, before, after)
	assert.Equal(t, objects, run(t, f.repo, "git", "count-objects"), "no loose objects from the merge check")

	// A commit main lacks names the thread whose branch has it.
	out = f.status(t, coordinatorViewInput{Commit: own})
	assert.Contains(t, out, "in origin/main: no")
	assert.Contains(t, out, "on branches: tp/a")
	assert.Contains(t, out, `thread #`+itoa(f.thread.Seq)+` `+short(f.thread.ID)+` "Add feature" has it on its branch tp/a`)

	// Against another base, as origin has it.
	run(t, f.github, "git", "push", "-q", "origin", "HEAD:refs/heads/release")
	f.forgetFetch()
	out = f.status(t, coordinatorViewInput{ThreadID: f.thread.ID, Base: "origin/release"})
	assert.Contains(t, out, "base=release")
	assert.Contains(t, out, "tp/a vs origin/release: ahead=1 behind=1")
}

// A number is read from GitHub as a thread's view reads it, and a PR's branch
// is then compared in local git; a thread's record of it is brought up to date.
func TestCoordinatorViewOfAPR(t *testing.T) {
	f := newGitStatusFixture(t)
	commitFile(t, f.wt, "x.txt", "x\n", "x")
	pr := f.gh.add(db.LinkPR, "Add x", func(it *GitHubItem) {
		it.Head, it.Base, it.CI, it.MergeState = "tp/a", "main", "failing", "blocked"
		it.Checks = &db.LinkChecks{Passing: 3, Failing: 2, Failed: []db.LinkCheck{{Name: "lint"}, {Name: "go-test"}}}
	})
	require.NoError(t, f.store.UpdateThreadLinks(f.thread.ID, func([]db.ThreadLink) []db.ThreadLink {
		return []db.ThreadLink{{Kind: db.LinkPR, Repo: "acme/widgets", Number: pr.Number, State: db.LinkStateOpen, Head: "tp/a", Base: "main"}}
	}))
	out := f.status(t, coordinatorViewInput{Number: pr.Number})
	assert.Contains(t, out, `source="github"`)
	assert.Contains(t, out, "checks: failing\nmergeable: blocked\nfailing checks: lint, go-test")
	assert.Contains(t, out, "tp/a vs origin/main: ahead=1 behind=0 landed=no conflicts=no")
	assert.Contains(t, out, "worktree: clean", "the thread on the PR's branch is read with it")
	assert.NotContains(t, out, "PRs (as last read", "the GitHub reading is not repeated from the record")
	got, err := f.store.FindThreadLink(f.thread.ID, "acme/widgets", pr.Number)
	require.NoError(t, err)
	assert.Equal(t, "failing", got.CI, "the thread's record took the reading")

	// Read again within 30 s: no second request.
	f.status(t, coordinatorViewInput{Number: pr.Number})
	reads := 0
	for _, c := range f.gh.called() {
		if strings.HasPrefix(c, "read ") {
			reads++
		}
	}
	assert.Equal(t, 1, reads)

	// A PR no thread recorded, merged and its branch gone; and an issue.
	gone := f.gh.add(db.LinkPR, "Old", func(it *GitHubItem) { it.Head, it.Base, it.State = "tp/old", "main", "merged" })
	out = f.status(t, coordinatorViewInput{Number: gone.Number})
	assert.Contains(t, out, "state: merged")
	assert.Contains(t, out, "the branch tp/old is neither local nor on origin")
	issue := f.gh.add(db.LinkIssue, "Bug", nil)
	out = f.status(t, coordinatorViewInput{Number: issue.Number})
	assert.Contains(t, out, `issue #`)
	assert.NotContains(t, out, `source="git"`)
}

// The thread's PR records are shown with its branch when read by thread.
func TestCoordinatorViewOfAThreadShowsItsPRRecords(t *testing.T) {
	f := newGitStatusFixture(t)
	read := time.Now().Add(-3 * time.Minute)
	require.NoError(t, f.store.UpdateThreadLinks(f.thread.ID, func([]db.ThreadLink) []db.ThreadLink {
		return []db.ThreadLink{{Kind: db.LinkPR, Repo: "acme/widgets", Number: 12, Title: "X", State: db.LinkStateOpen, Head: "tp/a", Base: "main",
			URL: "https://github.com/acme/widgets/pull/12", CI: "failing", MergeState: "blocked", RefreshedAt: read,
			Checks: &db.LinkChecks{Passing: 3, Failing: 2, Failed: []db.LinkCheck{{Name: "lint"}, {Name: "go-test"}}}}}
	}))
	out := f.status(t, coordinatorViewInput{ThreadID: f.thread.ID})
	assert.Contains(t, out, `#12 "X" state=open branch=tp/a→main draft=false checks=failing merge=blocked (passing=3 failing=2 pending=0 failed: lint, go-test)`)
	assert.Contains(t, out, "read 3m0s ago")
	assert.Empty(t, f.gh.called(), "a thread read asks nothing of GitHub")
}

func TestCoordinatorViewRefusesBadInput(t *testing.T) {
	f := newGitStatusFixture(t)
	for _, c := range []struct {
		in   coordinatorViewInput
		want string
	}{
		{coordinatorViewInput{}, "exactly one"},
		{coordinatorViewInput{ThreadID: "#1", Number: 3}, "exactly one"},
		{coordinatorViewInput{Branch: "--upload-pack=x"}, "not a branch name"},
		{coordinatorViewInput{Branch: "a..b"}, "not a branch name"},
		{coordinatorViewInput{Branch: "main", Base: "-x"}, "base"},
		{coordinatorViewInput{Commit: "HEAD"}, "not a commit id"},
		{coordinatorViewInput{Commit: "deadbeef"}, "no commit deadbeef"},
		{coordinatorViewInput{Number: 999}, "no issue or PR #999"},
		{coordinatorViewInput{Branch: "main", Repo: "/elsewhere"}, "not part of this project"},
		{coordinatorViewInput{ThreadID: "#99"}, "#99"},
	} {
		_, err := f.c.coordinatorView(context.Background(), f.p, c.in)
		require.Error(t, err, "%+v", c.in)
		assert.Contains(t, err.Error(), c.want, "%+v", c.in)
	}
}

// The answer is bounded however big the branch is.
func TestCoordinatorViewIsBounded(t *testing.T) {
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
	out := f.status(t, coordinatorViewInput{ThreadID: f.thread.ID})
	assert.Contains(t, out, "commits not in origin/main (26, newest first)")
	assert.Contains(t, out, "… 6 more")
	assert.Contains(t, out, "files changed vs origin/main: 50")
	assert.Contains(t, out, "… 20 more")
	assert.Contains(t, out, "15 uncommitted changes")
	assert.Contains(t, out, "and 5 more")
	assert.Less(t, len(out), gitStatusMaxChars+500)
}
