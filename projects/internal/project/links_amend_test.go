package project

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/project/github"
)

// A PR opened wrong is put right on the same PR: create_pr on a branch that has
// an open PR, and update, edit it; a closed PR is recorded as closed and its
// branch can have a new one. See .design/github-tools.md ("Putting a PR right").

func (f *linksFixture) updates() []string {
	var out []string
	for _, c := range f.gh.called() {
		if len(c) >= 9 && c[:9] == "update-pr" {
			out = append(out, c)
		}
	}
	return out
}

func (f *linksFixture) creates() int {
	n := 0
	for _, c := range f.gh.called() {
		if len(c) >= 9 && c[:9] == "create-pr" {
			n++
		}
	}
	return n
}

func TestCreatePRAgainIsRefusedAndNamesThePR(t *testing.T) {
	f := newLinksFixture(t)
	cs, _ := f.client(t, f.worker.ID)
	_, isErr := f.call(t, cs, "create_pr", map[string]any{"title": "Wrong title", "body": "Wrong text"})
	require.False(t, isErr)

	out, isErr := f.call(t, cs, "create_pr", map[string]any{"title": "Right title", "body": "Right text"})
	require.True(t, isErr, out)
	assert.Contains(t, out, "acme/widgets#11")
	assert.Contains(t, out, "Wrong title")
	assert.Contains(t, out, "update tool")
	assert.Equal(t, 1, f.creates(), "no second PR")
	assert.Empty(t, f.updates(), "nothing is edited behind the thread's back")
}

func TestCreatePRForcePushesAnOpenPRsBranchWithoutEditingIt(t *testing.T) {
	f := newLinksFixture(t)
	cs, _ := f.client(t, f.worker.ID)
	_, isErr := f.call(t, cs, "create_pr", map[string]any{"title": "Add a", "body": "Adds a."})
	require.False(t, isErr)

	out, isErr := f.call(t, cs, "create_pr", map[string]any{"title": "Other words", "force": true})
	require.False(t, isErr, out)
	assert.Contains(t, out, "already open")
	assert.Empty(t, f.updates())
	assert.Equal(t, 1, f.creates())
}

func TestMergeRequestDoesNotRewriteAnOpenPR(t *testing.T) {
	f := newLinksFixture(t)
	cs, _ := f.client(t, f.worker.ID)
	_, isErr := f.call(t, cs, "create_pr", map[string]any{"title": "Carefully worded"})
	require.False(t, isErr)

	out, isErr := f.call(t, cs, "merge", map[string]any{"method": "merge_request"})
	require.False(t, isErr, out)
	assert.Contains(t, out, "already open")
	assert.Empty(t, f.updates(), "merge's default title is the thread's, never written over a PR's")
}

func TestAClosedPRIsRecordedAsClosedWhenItsBranchGetsANewOne(t *testing.T) {
	f := newLinksFixture(t)
	cs, _ := f.client(t, f.worker.ID)
	_, isErr := f.call(t, cs, "create_pr", map[string]any{"title": "Wrong PR"})
	require.False(t, isErr)
	// The user closes it on GitHub; the thread's record still says open.
	f.gh.set(11, func(it *github.Item) { it.State = "closed" })
	old, _ := f.store.FindThreadLink(f.worker.ID, "acme/widgets", 11)
	require.Equal(t, db.LinkStateOpen, old.State)

	out, isErr := f.call(t, cs, "create_pr", map[string]any{"title": "Right PR"})
	require.False(t, isErr, out)
	assert.Contains(t, out, "opened PR #12")
	assert.Contains(t, out, "#11 was closed")

	old, _ = f.store.FindThreadLink(f.worker.ID, "acme/widgets", 11)
	assert.Equal(t, db.LinkStateClosed, old.State, "the closed PR is told apart from the new one")
	fresh, _ := f.store.FindThreadLink(f.worker.ID, "acme/widgets", 12)
	assert.Equal(t, db.LinkStateOpen, fresh.State)

	// A bare update means the open one; it used to ask "several PRs".
	out, isErr = f.call(t, cs, "update", map[string]any{"title": "Right PR, again"})
	require.False(t, isErr, out)
	assert.Contains(t, f.gh.called(), "update-pr acme/widgets #12 title=Right PR, again")
}

func TestAClosedRecordIsMarkedClosedEvenWhenGitHubCannotBeRead(t *testing.T) {
	f := newLinksFixture(t)
	cs, _ := f.client(t, f.worker.ID)
	_, isErr := f.call(t, cs, "create_pr", map[string]any{"title": "Wrong PR"})
	require.False(t, isErr)
	f.gh.set(11, func(it *github.Item) { it.State = "closed" })
	f.gh.failPR = assert.AnError

	out, isErr := f.call(t, cs, "create_pr", map[string]any{"title": "Right PR"})
	require.False(t, isErr, out)
	old, _ := f.store.FindThreadLink(f.worker.ID, "acme/widgets", 11)
	assert.Equal(t, db.LinkStateClosed, old.State, "GitHub has no open PR for the branch, so the record cannot be open")
}

func TestAMergedBranchWithNothingNewCannotGetAnotherPR(t *testing.T) {
	f := newLinksFixture(t)
	cs, _ := f.client(t, f.worker.ID)
	_, isErr := f.call(t, cs, "create_pr", map[string]any{"title": "Add a"})
	require.False(t, isErr)
	f.gh.set(11, func(it *github.Item) { it.State = "merged" })
	// The merge landed on main (as a squash commit would): the branch has no commit beyond it.
	run(t, f.repo, "git", "branch", "-f", "main", "tp/work")
	run(t, f.repo, "git", "push", "-q", "origin", "main")

	out, isErr := f.call(t, cs, "create_pr", map[string]any{"title": "Again"})
	assert.True(t, isErr)
	assert.Contains(t, out, "no commit beyond")
	old, _ := f.store.FindThreadLink(f.worker.ID, "acme/widgets", 11)
	assert.Equal(t, db.LinkStateMerged, old.State, "the record learned the PR is merged")
}

func TestAPRForAnotherBranchAgainstTheSameBaseIsFlaggedAsPossibleReplacement(t *testing.T) {
	f := newLinksFixture(t)
	f.stackBranch(t, "tp/right", "main")
	cs, _ := f.client(t, f.worker.ID)
	_, isErr := f.call(t, cs, "create_pr", map[string]any{"title": "From the wrong branch"})
	require.False(t, isErr)

	out, isErr := f.call(t, cs, "create_pr", map[string]any{"title": "From the right branch", "head": "tp/right", "base": "main"})
	require.False(t, isErr, out)
	assert.Contains(t, out, "opened PR #12")
	assert.Contains(t, out, "#11 (tp/work → main) is still open")
	assert.Contains(t, out, "close it with the close tool (the user is asked)")

	// A stack is not a replacement: another base does not trigger the note.
	f.stackBranch(t, "tp/top", "tp/right")
	out, isErr = f.call(t, cs, "create_pr", map[string]any{"title": "Top", "head": "tp/top", "base": "tp/right"})
	require.False(t, isErr, out)
	assert.NotContains(t, out, "still open")
}

func TestUpdateRefusalOfAClosedPRSaysHowToCarryOn(t *testing.T) {
	f := newLinksFixture(t)
	cs, _ := f.client(t, f.worker.ID)
	_, _ = f.call(t, cs, "create_pr", map[string]any{"title": "Add a"})
	f.gh.set(11, func(it *github.Item) { it.State = "closed" })
	_, _ = f.call(t, cs, "view", map[string]any{})

	out, isErr := f.call(t, cs, "update", map[string]any{"title": "x", "base": "main"})
	assert.True(t, isErr)
	assert.Contains(t, out, "is closed")
	assert.Contains(t, out, "create_pr")
}

func itoa(n int) string { return strconv.Itoa(n) }
