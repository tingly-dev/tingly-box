package project

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// A thread works a stack end to end through its own tools: create_pr links
// each PR on another open PR's branch into a GitHub stack, view says where a
// PR sits, and one merge of the top PR lands the whole stack through the
// async endpoint (see .design/github-tools.md, Stacked work).

// threeStack opens tp/work → main, tp/mid → tp/work and tp/top → tp/mid as
// PRs #11, #12 and #13, and returns create_pr's answers.
func threeStack(t *testing.T, f *linksFixture) []string {
	t.Helper()
	f.stackBranch(t, "tp/mid", "tp/work")
	f.stackBranch(t, "tp/top", "tp/mid")
	cs, _ := f.client(t, f.worker.ID)
	var outs []string
	for _, in := range []map[string]any{
		{"title": "Bottom"},
		{"title": "Middle", "head": "tp/mid", "base": "tp/work"},
		{"title": "Top", "head": "tp/top", "base": "tp/mid"},
	} {
		out, isErr := f.call(t, cs, "create_pr", in)
		require.False(t, isErr, out)
		outs = append(outs, out)
	}
	return outs
}

func TestCreatePRLinksEachPROnAnotherPRsBranchIntoOneStack(t *testing.T) {
	f := newLinksFixture(t)
	outs := threeStack(t, f)
	assert.NotContains(t, outs[0], "stack", "a PR on main is in no stack")
	assert.Contains(t, outs[1], "PR #12 linked into GitHub stack #901 into main, position 2 of 2 (bottom first: #11 → #12)")
	assert.Contains(t, outs[2], "PR #13 linked into GitHub stack #901 into main, position 3 of 3 (bottom first: #11 → #12 → #13)")
	calls := strings.Join(f.gh.called(), "\n")
	assert.Contains(t, calls, "create-stack acme/widgets [11 12]", "the chain below is linked as a new stack")
	assert.Contains(t, calls, "add-to-stack acme/widgets #901 [13]", "the next PR goes on top of it")
	assert.Empty(t, f.approvals, "linking asks nothing beyond create_pr's own rules")
}

// A chain that was opened before (nobody linked it) is linked whole, bottom up.
func TestCreatePRLinksTheWholeChainBelow(t *testing.T) {
	f := newLinksFixture(t)
	a := f.gh.add(db.LinkPR, "A", func(it *GitHubItem) { it.Head, it.Base = "tp/a", "main" })
	b := f.gh.add(db.LinkPR, "B", func(it *GitHubItem) { it.Head, it.Base = "tp/b", "tp/a" })
	f.stackBranch(t, "tp/a", "main")
	f.stackBranch(t, "tp/b", "tp/a")
	f.stackBranch(t, "tp/c", "tp/b")
	run(t, f.repo, "git", "push", "-q", "origin", "tp/a", "tp/b")
	cs, _ := f.client(t, f.worker.ID)
	out, isErr := f.call(t, cs, "create_pr", map[string]any{"title": "C", "head": "tp/c", "base": "tp/b"})
	require.False(t, isErr, out)
	assert.Contains(t, strings.Join(f.gh.called(), "\n"), fmt.Sprintf("create-stack acme/widgets [%d %d 13]", a.Number, b.Number))
	assert.Contains(t, out, "position 3 of 3")
}

func TestCreatePRKeepsThePRWhenGitHubWillNotLinkIt(t *testing.T) {
	f := newLinksFixture(t)
	f.gh.stackFail = fmt.Errorf("GitHub POST repos/acme/widgets/stacks: HTTP 422 cannot form a stack")
	outs := threeStack(t, f)
	assert.Contains(t, outs[1], "opened PR #12")
	assert.Contains(t, outs[1], "PR #12 is kept but was not linked as a stack on GitHub: GitHub POST repos/acme/widgets/stacks: HTTP 422 cannot form a stack")
	assert.Contains(t, outs[1], "merging it alone would land it in tp/work")
	links, _ := f.store.ThreadLinks(f.worker.ID)
	assert.Len(t, links, 3, "every PR is recorded")
}

// A stack whose top is not the PR below does not fork: the PR is kept, unlinked.
func TestCreatePRDoesNotForkAStack(t *testing.T) {
	f := newLinksFixture(t)
	threeStack(t, f)
	f.stackBranch(t, "tp/side", "tp/mid")
	cs, _ := f.client(t, f.worker.ID)
	out, isErr := f.call(t, cs, "create_pr", map[string]any{"title": "Side", "head": "tp/side", "base": "tp/mid"})
	require.False(t, isErr, out)
	assert.Contains(t, out, "PR #12 below it is in stack #901 but not its top PR")
}

func TestViewSaysWhereAPRSitsInItsStack(t *testing.T) {
	f := newLinksFixture(t)
	threeStack(t, f)
	f.gh.set(11, func(it *GitHubItem) { it.State = "merged" })
	f.advance(linkMinGap * 2)
	cs, _ := f.client(t, f.worker.ID)
	out, isErr := f.call(t, cs, "view", map[string]any{"number": 12})
	require.False(t, isErr, out)
	assert.Contains(t, out, "stack: PR #12 is in GitHub stack #901 into main, position 2 of 3 (bottom first: #11 (merged) → #12 → #13)")
}

// One call on the top PR merges the whole stack, all or none, and says which PRs went in.
func TestMergeToolMergesAStackFromItsTopInOneCall(t *testing.T) {
	f := newLinksFixture(t)
	threeStack(t, f)
	f.links.stackMergeWait = 0
	cs, _ := f.client(t, f.worker.ID)
	out, isErr := f.call(t, cs, "merge", map[string]any{"method": "squash", "head": "tp/top"})
	require.False(t, isErr, out)
	assert.Contains(t, out, "merged PR #13 with the PRs below it in its stack, all into main on GitHub in one async merge: #11, #12, #13 (bottom first; merged now: #11, #12, #13)")
	calls := strings.Join(f.gh.called(), "\n")
	assert.Contains(t, calls, "merge-async acme/widgets #13 method=squash")
	assert.NotContains(t, calls, "squash-pr", "never the sync merge GitHub refuses for a stack")
	links, _ := f.store.ThreadLinks(f.worker.ID)
	for _, k := range links {
		assert.Equal(t, db.LinkStateMerged, k.State, "#%d", k.Number)
		assert.Equal(t, "main", k.MergedInto, "#%d", k.Number)
	}
}

// When the call asks the user (another thread's branch here), the card says
// the stack merge: which PRs go in.
func TestMergeToolsCardNamesThePRsAStackMergeTakes(t *testing.T) {
	f := newLinksFixture(t)
	threeStack(t, f)
	f.links.stackMergeWait = 0
	pre := f.links.stackOfHead(t.Context(), f.thread(t), "tp/top")
	require.NotNil(t, pre)
	assert.Equal(t, []int{11, 12, 13}, pre.landing())
	assert.Nil(t, f.links.stackOfHead(t.Context(), f.thread(t), "tp/none"), "no PR of the branch: no stack")
}

func TestMergeToolStackPendingIsReadOnceAndFailedMergesNothing(t *testing.T) {
	f := newLinksFixture(t)
	threeStack(t, f)
	f.links.stackMergeWait = 0
	f.gh.asyncQueued = true
	cs, _ := f.client(t, f.worker.ID)
	out, isErr := f.call(t, cs, "merge", map[string]any{"method": "squash", "head": "tp/mid"})
	require.False(t, isErr, out)
	assert.Contains(t, out, "GitHub put PR #12 and the PRs below it in its stack (#11, #12) in the merge queue")

	f.gh.asyncQueued, f.gh.asyncFailed = false, "Required status check \"ci\" is failing"
	out, isErr = f.call(t, cs, "merge", map[string]any{"method": "squash", "head": "tp/top"})
	assert.True(t, isErr, out)
	assert.Contains(t, out, "GitHub did not merge PR #13 or the PRs below it (#11, #12, #13): Required status check")
	assert.Contains(t, out, "Nothing was merged")
	for _, n := range []int{11, 12, 13} {
		k, _ := f.store.FindThreadLink(f.worker.ID, "acme/widgets", n)
		assert.Equal(t, db.LinkStateOpen, k.State, "#%d", n)
	}
}

// merge opening the PR of a thread whose base is another open PR's branch did
// not tell the user it merges a stack: it stops there, and the next call does.
func TestMergeOfAJustOpenedChainedPRAsksAgain(t *testing.T) {
	f := newLinksFixture(t)
	f.links.stackMergeWait = 0
	f.stackBranch(t, "tp/low", "main")
	cs, _ := f.client(t, f.worker.ID)
	_, isErr := f.call(t, cs, "create_pr", map[string]any{"title": "Low", "head": "tp/low", "base": "main"})
	require.False(t, isErr)
	th := f.thread(t)
	th.BaseBranch = "tp/low"
	require.NoError(t, f.store.SaveThread(th))

	out, isErr := f.call(t, cs, "merge", map[string]any{"method": "squash", "title": "Work"})
	assert.True(t, isErr, out)
	assert.Contains(t, out, "PR #12 (tp/work → tp/low) sits on PR #11's branch: merging it merges #11, #12 together")
	assert.NotContains(t, strings.Join(f.gh.called(), "\n"), "merge-async")

	out, isErr = f.call(t, cs, "merge", map[string]any{"method": "squash"})
	require.False(t, isErr, out)
	assert.Contains(t, out, "#11, #12 (bottom first")
}
