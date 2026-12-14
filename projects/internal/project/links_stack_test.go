package project

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// A thread may work on several branches (a stack of PRs): create_pr takes a
// head, and the thread's links hold every PR. See .design/github-tools.md.

func TestCreatePRWithHeadOpensAPRForAnotherLocalBranch(t *testing.T) {
	f := newLinksFixture(t)
	f.stackBranch(t, "feat/other", "main")
	cs, _ := f.client(t, f.worker.ID)

	out, isErr := f.call(t, cs, "create_pr", map[string]any{"title": "Other", "head": "feat/other"})
	require.False(t, isErr, out)
	assert.Contains(t, out, "feat/other → main", "an other head targets the repository's default branch, not the thread's base")
	assert.Contains(t, f.gh.called(), `create-pr acme/widgets "Other" head=feat/other base=main draft=false`)
	assert.Equal(t, []string{"feat/other", "main"}, f.remoteBranches(t), "only the head was pushed")
	assert.False(t, f.remoteHas(t, "tp/work"), "the thread's own branch was not asked for")

	links, _ := f.store.ThreadLinks(f.worker.ID)
	require.Len(t, links, 1)
	assert.Equal(t, "feat/other", links[0].Head)
	assert.Equal(t, "main", links[0].Base)
}

func TestStackedPRsEachGetARecordAndABaseCanBeRetargeted(t *testing.T) {
	f := newLinksFixture(t)
	f.stackBranch(t, "tp/top", "tp/work")
	cs, _ := f.client(t, f.worker.ID)

	out, isErr := f.call(t, cs, "create_pr", map[string]any{"title": "Bottom"})
	require.False(t, isErr, out)
	out, isErr = f.call(t, cs, "create_pr", map[string]any{"title": "Top", "head": "tp/top", "base": "tp/work"})
	require.False(t, isErr, out)
	assert.Contains(t, out, "opened PR #12")
	assert.Contains(t, out, "tp/top → tp/work")
	assert.Contains(t, f.gh.called(), `create-pr acme/widgets "Top" head=tp/top base=tp/work draft=false`)

	links, err := f.store.ThreadLinks(f.worker.ID)
	require.NoError(t, err)
	require.Len(t, links, 2, "both PRs are recorded")
	assert.Equal(t, [2]string{"tp/work", "main"}, [2]string{links[0].Head, links[0].Base})
	assert.Equal(t, [2]string{"tp/top", "tp/work"}, [2]string{links[1].Head, links[1].Base})

	assert.Contains(t, linksDetail(links, *f.clock), "branch=tp/top→tp/work", "a stack's PRs are told apart by branch")

	// With two PRs a bare update asks which, and names them by branch.
	out, isErr = f.call(t, cs, "update", map[string]any{"title": "x"})
	assert.True(t, isErr)
	assert.Contains(t, out, "several PRs")
	assert.Contains(t, out, "#12 (tp/top → tp/work)")

	// The bottom PR merges; the top one is pointed back at main.
	f.gh.set(11, func(it *GitHubItem) { it.State = "merged" })
	out, isErr = f.call(t, cs, "update", map[string]any{"number": 12, "base": "main"})
	require.False(t, isErr, out)
	assert.Contains(t, f.gh.called(), "update-pr acme/widgets #12 base=main")
	top, err := f.store.FindThreadLink(f.worker.ID, "acme/widgets", 12)
	require.NoError(t, err)
	assert.Equal(t, [2]string{"tp/top", "main"}, [2]string{top.Head, top.Base}, "the record follows the new base")
	bottom, _ := f.store.FindThreadLink(f.worker.ID, "acme/widgets", 11)
	assert.Equal(t, db.LinkOpened, bottom.Role)

	// With the merged one out of the way a bare update means the open one.
	_, err = f.links.record(f.thread(t), GitHubRepo{Owner: "acme", Name: "widgets"}, db.LinkPR, db.LinkOpened, f.gh.items[11])
	require.NoError(t, err)
	out, isErr = f.call(t, cs, "update", map[string]any{"title": "Top, rebased"})
	require.False(t, isErr, out)
	assert.Contains(t, f.gh.called(), "update-pr acme/widgets #12 title=Top, rebased")
}

func TestCreatePRWithHeadIsIdempotentPerBranch(t *testing.T) {
	f := newLinksFixture(t)
	f.stackBranch(t, "feat/other", "main")
	existing := f.gh.add(db.LinkPR, "Already", func(it *GitHubItem) { it.Head, it.Base = "feat/other", "main" })
	f.gh.existing = &existing
	cs, _ := f.client(t, f.worker.ID)

	out, isErr := f.call(t, cs, "create_pr", map[string]any{"title": "Other", "head": "feat/other"})
	require.False(t, isErr, out)
	assert.Contains(t, out, "already open for branch feat/other")
	assert.Contains(t, f.gh.called(), "open-pr acme/widgets feat/other", "the lookup is for the head asked for")
	for _, c := range f.gh.called() {
		assert.NotContains(t, c, "create-pr")
	}
	assert.True(t, f.remoteHas(t, "feat/other"))
}

func TestCreatePRWithHeadRefusals(t *testing.T) {
	for _, c := range []struct {
		name  string
		setup func(f *linksFixture)
		args  map[string]any
		want  string
	}{
		{"head is the default branch", func(*linksFixture) {}, map[string]any{"head": "main", "base": "feat/other"}, "base branch feat/other is not on GitHub"},
		{"head is the default branch whatever the base", func(f *linksFixture) { f.gh.def = "feat/other" }, map[string]any{"head": "feat/other", "base": "main"}, "did not approve"},
		{"head is protected", func(f *linksFixture) { f.gh.protected = map[string]bool{"feat/other": true} }, map[string]any{"head": "feat/other"}, "did not approve"},
		{"head is not a local branch", func(*linksFixture) {}, map[string]any{"head": "feat/nope"}, "no local branch feat/nope"},
		{"head is a remote-only name", func(*linksFixture) {}, map[string]any{"head": "origin/main"}, "no local branch origin/main"},
		{"head is an option", func(*linksFixture) {}, map[string]any{"head": "--force"}, "not a valid branch name"},
		{"head is a refspec", func(*linksFixture) {}, map[string]any{"head": "feat/other:main"}, "not a valid branch name"},
		{"head is the base", func(*linksFixture) {}, map[string]any{"head": "feat/other", "base": "feat/other"}, "base of its own PR"},
		{"base is not on GitHub", func(*linksFixture) {}, map[string]any{"head": "feat/other", "base": "feat/unpushed"}, "base branch feat/unpushed is not on GitHub"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newLinksFixture(t)
			f.stackBranch(t, "feat/other", "main")
			f.stackBranch(t, "feat/unpushed", "main")
			c.setup(f)
			args := map[string]any{"title": "x"}
			for k, v := range c.args {
				args[k] = v
			}
			cs, _ := f.client(t, f.worker.ID)
			out, isErr := f.call(t, cs, "create_pr", args)
			assert.True(t, isErr, out)
			assert.Contains(t, out, c.want)
			assert.Equal(t, []string{"main"}, f.remoteBranches(t), "a refused call pushes nothing")
			for _, call := range f.gh.called() {
				assert.NotContains(t, call, "create-pr")
			}
			links, _ := f.store.ThreadLinks(f.worker.ID)
			assert.Empty(t, links)
		})
	}
}

// The push of an extra head is as plain as the thread's own: it can only
// fast-forward that one branch.
func TestCreatePRWithHeadNeverForcesAPush(t *testing.T) {
	f := newLinksFixture(t)
	f.stackBranch(t, "feat/other", "main")
	// origin already has a feat/other this checkout does not contain.
	other := newRepo(t)
	run(t, other, "git", "remote", "add", "origin", f.remote)
	run(t, other, "git", "commit", "-q", "--allow-empty", "-m", "diverged")
	run(t, other, "git", "push", "-q", "origin", "HEAD:refs/heads/feat/other")
	before := run(t, f.remote, "git", "rev-parse", "feat/other")
	cs, _ := f.client(t, f.worker.ID)

	out, isErr := f.call(t, cs, "create_pr", map[string]any{"title": "x", "head": "feat/other"})
	require.True(t, isErr, out)
	assert.Contains(t, out, "force=true")
	assert.Equal(t, before, run(t, f.remote, "git", "rev-parse", "feat/other"))
	for _, c := range f.gh.called() {
		assert.NotContains(t, c, "create-pr")
	}
}

func TestCreatePRWithHeadWorksFromAFolderSession(t *testing.T) {
	f := newLinksFixture(t)
	f.stackBranch(t, "feat/other", "main")
	f.folder.Cwd, f.folder.Branch = f.repo, ""
	require.NoError(t, f.store.SaveThread(f.folder))
	cs, _ := f.client(t, f.folder.ID)

	out, isErr := f.call(t, cs, "create_pr", map[string]any{"title": "x", "head": "feat/other"})
	require.False(t, isErr, out)
	assert.Contains(t, f.gh.called(), `create-pr acme/widgets "x" head=feat/other base=main draft=false`)
}

func TestGhCLIProtectedReadsTheBranchAndTreatsAMissingOneAsUnprotected(t *testing.T) {
	repo := GitHubRepo{Owner: "acme", Name: "widgets"}
	bin, logFile := fakeGH(t, `{"name":"release/1.0","protected":true}`, 0)
	got, err := ghCLI{bin: bin}.Protected(context.Background(), repo, "release/1.0")
	require.NoError(t, err)
	assert.True(t, got)
	b, _ := os.ReadFile(logFile)
	assert.Contains(t, string(b), "api -X GET repos/acme/widgets/branches/release/1.0")

	// A branch only this checkout has is not on GitHub: 404, not protected.
	dir := t.TempDir()
	notFound := filepath.Join(dir, "gh")
	require.NoError(t, os.WriteFile(notFound, []byte("#!/bin/sh\necho 'gh: Branch not found (HTTP 404)' >&2\nexit 1\n"), 0o755))
	got, err = ghCLI{bin: notFound}.Protected(context.Background(), repo, "feat/local")
	require.NoError(t, err)
	assert.False(t, got)

	// Any other failure is an error: an unreadable answer must not read as "not protected".
	bin, _ = fakeGH(t, "", 1)
	_, err = ghCLI{bin: bin}.Protected(context.Background(), repo, "feat/x")
	assert.Error(t, err)
}

func TestGhCLIMergePRPutsAPinnedMerge(t *testing.T) {
	repo := GitHubRepo{Owner: "acme", Name: "widgets"}
	bin, logFile := fakeGH(t, `{"merged":true,"message":"Pull Request successfully merged","sha":"def"}`, 0)
	require.NoError(t, ghCLI{bin: bin}.MergePR(context.Background(), repo, 7, MergeSquash, "abc123", "Add a", "Body."))
	b, _ := os.ReadFile(logFile)
	got := string(b)
	assert.Contains(t, got, "api -X PUT --input - repos/acme/widgets/pulls/7/merge")
	assert.Contains(t, got, `"merge_method":"squash"`)
	assert.Contains(t, got, `"sha":"abc123"`, "only the commit that was pushed is merged")
	assert.Contains(t, got, `"commit_title":"Add a"`)

	bin, logFile = fakeGH(t, `{"merged":true}`, 0)
	require.NoError(t, ghCLI{bin: bin}.MergePR(context.Background(), repo, 7, MergeSquash, "abc123", "", ""))
	b, _ = os.ReadFile(logFile)
	assert.NotContains(t, string(b), "commit_title", "no message: GitHub's default")

	bin, logFile = fakeGH(t, `{"merged":true}`, 0)
	require.NoError(t, ghCLI{bin: bin}.MergePR(context.Background(), repo, 7, MergeCommit, "abc123", "", ""))
	b, _ = os.ReadFile(logFile)
	assert.Contains(t, string(b), `"merge_method":"merge"`, "a merge commit")

	// GitHub answering "not merged" is an error, whatever the status.
	bin, _ = fakeGH(t, `{"merged":false,"message":"Pull Request is not mergeable"}`, 0)
	err := ghCLI{bin: bin}.MergePR(context.Background(), repo, 7, MergeSquash, "abc123", "", "")
	assert.ErrorContains(t, err, "not mergeable")

	bin, _ = fakeGH(t, "", 1)
	assert.Error(t, ghCLI{bin: bin}.MergePR(context.Background(), repo, 7, MergeSquash, "abc123", "", ""))
}

// A chain GitHub would not link keeps the old way: merge takes a head, so its
// PRs are merged one by one, bottom first, and a merge commit keeps the lower
// branch's commits for the PR above it.
func TestMergeToolMergesAnUnlinkedChainBottomFirstWithAMergeCommit(t *testing.T) {
	f := newLinksFixture(t)
	f.gh.stackFail = errors.New("HTTP 422 stacks are not enabled here")
	f.stackBranch(t, "tp/top", "tp/work")
	cs, _ := f.client(t, f.worker.ID)
	_, isErr := f.call(t, cs, "create_pr", map[string]any{"title": "Bottom"})
	require.False(t, isErr)
	out, isErr := f.call(t, cs, "create_pr", map[string]any{"title": "Top", "head": "tp/top", "base": "tp/work"})
	require.False(t, isErr)
	assert.Contains(t, out, "PR #12 is kept but was not linked as a stack on GitHub: HTTP 422 stacks are not enabled here")

	// The bottom PR merges alone, the plain way: it goes into main.
	out, isErr = f.call(t, cs, "merge", map[string]any{"method": "merge"})
	require.False(t, isErr, out)
	assert.Contains(t, out, "merged PR #11 into main on GitHub with a merge commit")
	bottom := run(t, f.repo, "git", "rev-parse", "tp/work")
	assert.Contains(t, f.gh.called(), `merge-pr acme/widgets #11 sha=`+bottom+` title="" message=""`, "a merge commit keeps GitHub's wording")

	// The top one is pointed at main (merge refuses until it is), then merges.
	f.gh.set(12, func(it *GitHubItem) { it.Base = "main" })
	out, isErr = f.call(t, cs, "merge", map[string]any{"method": "squash", "head": "tp/top"})
	require.False(t, isErr, out)
	assert.Contains(t, out, "squash-merged PR #12")
	links, _ := f.store.ThreadLinks(f.worker.ID)
	for _, k := range links {
		assert.Equal(t, db.LinkStateMerged, k.State, "#%d", k.Number)
	}
	assert.Empty(t, f.approvals, "the thread's own stack needs no card from the tool itself (the ask rule on merge is Claude Code's)")
}

func TestMergeToolRefusesAMethodItDoesNotKnow(t *testing.T) {
	f := newLinksFixture(t)
	_, err := f.links.Merge(context.Background(), f.thread(t), MergeInput{Method: "rebase"})
	assert.ErrorContains(t, err, `"squash", "merge" or "merge_request"`)
}

// The incident: the upper PR of a stack was merged while it still pointed at
// the lower branch, whose PR had already gone into main, so the work landed in
// that branch and never reached main. merge refuses until the PR is
// retargeted, whether the thread merged the lower PR or GitHub says it was
// merged by someone else.
func TestMergeRefusesAStackedPRWhoseLowerPRIsMerged(t *testing.T) {
	for _, byTool := range []bool{true, false} {
		f := newLinksFixture(t)
		// A chain GitHub did not link: in a linked stack GitHub retargets the PR itself.
		f.gh.stackFail = errors.New("HTTP 422 no")
		f.stackBranch(t, "tp/top", "tp/work")
		cs, _ := f.client(t, f.worker.ID)
		_, isErr := f.call(t, cs, "create_pr", map[string]any{"title": "Bottom"})
		require.False(t, isErr)
		_, isErr = f.call(t, cs, "create_pr", map[string]any{"title": "Top", "head": "tp/top", "base": "tp/work"})
		require.False(t, isErr)
		// The lower PR went in (by GitHub's page, or by the tool once alone on main).
		f.gh.set(11, func(it *GitHubItem) { it.State = "merged" })
		if byTool {
			_, err := f.links.record(f.thread(t), GitHubRepo{Owner: "acme", Name: "widgets"}, db.LinkPR, db.LinkOpened, f.gh.items[11])
			require.NoError(t, err)
		}

		out, isErr := f.call(t, cs, "merge", map[string]any{"method": "squash", "head": "tp/top"})
		assert.True(t, isErr, out)
		assert.Contains(t, out, "PR #12 (tp/top → tp/work) was not merged")
		assert.Contains(t, out, "update (number 12, base main)")
		assert.NotContains(t, f.gh.called(), "squash-pr acme/widgets #12", "nothing went into the merged lower branch")

		f.gh.set(12, func(it *GitHubItem) { it.Base = "main" })
		out, isErr = f.call(t, cs, "merge", map[string]any{"method": "squash", "head": "tp/top"})
		require.False(t, isErr, out)
		assert.Contains(t, out, "squash-merged PR #12 into main")
	}
}

// A chain whose lower PR is still open is merged as a stack, never into the
// lower branch: when GitHub will not link it, nothing is merged.
func TestMergeOfAChainedPRAboveAnOpenOneIsNeverMergedIntoTheLowerBranch(t *testing.T) {
	f := newLinksFixture(t)
	f.gh.stackFail = errors.New("HTTP 422 no")
	f.stackBranch(t, "tp/top", "tp/work")
	cs, _ := f.client(t, f.worker.ID)
	_, isErr := f.call(t, cs, "create_pr", map[string]any{"title": "Bottom"})
	require.False(t, isErr)
	_, isErr = f.call(t, cs, "create_pr", map[string]any{"title": "Top", "head": "tp/top", "base": "tp/work"})
	require.False(t, isErr)
	out, isErr := f.call(t, cs, "merge", map[string]any{"method": "squash", "head": "tp/top"})
	assert.True(t, isErr, out)
	assert.Contains(t, out, "nothing was merged")
	assert.NotContains(t, strings.Join(f.gh.called(), "\n"), "squash-pr")
}
