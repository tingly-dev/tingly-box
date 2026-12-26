package project

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/project/github"
)

// update's draft marks a PR ready for review or turns it back into a draft:
// reversible, it merges nothing, so it follows update's rules (the thread's own
// PR as any edit of it; one it did not open is put to the user).

func TestUpdateDraftMarksAPRReadyAndBack(t *testing.T) {
	f := newLinksFixture(t)
	cs, _ := f.client(t, f.worker.ID)
	_, isErr := f.call(t, cs, "create_pr", map[string]any{"title": "Add a", "draft": true})
	require.False(t, isErr)

	out, isErr := f.call(t, cs, "update", map[string]any{"draft": false})
	require.False(t, isErr, out)
	assert.Contains(t, out, "ready for review")
	assert.Contains(t, f.gh.called(), "set-draft acme/widgets #11 false")
	l, err := f.store.FindThreadLink(f.worker.ID, "acme/widgets", 11)
	require.NoError(t, err)
	assert.False(t, l.Draft)

	// Already ready: nothing is sent.
	n := len(f.gh.called())
	out, isErr = f.call(t, cs, "update", map[string]any{"draft": false})
	require.False(t, isErr, out)
	assert.Contains(t, out, "already ready for review")
	for _, c := range f.gh.called()[n:] {
		assert.NotContains(t, c, "set-draft")
	}

	out, isErr = f.call(t, cs, "update", map[string]any{"draft": true, "title": "Add a, wip"})
	require.False(t, isErr, out)
	assert.Contains(t, out, "draft")
	assert.Contains(t, f.gh.called(), "set-draft acme/widgets #11 true")
	assert.Contains(t, f.gh.called(), "update-pr acme/widgets #11 title=Add a, wip")
	l, _ = f.store.FindThreadLink(f.worker.ID, "acme/widgets", 11)
	assert.True(t, l.Draft)
	assert.Equal(t, "Add a, wip", l.Title)
	assert.Empty(t, f.approvals, "the thread's own PR asks no one by default")
}

func TestUpdateDraftIsForPRsAndAsksForOneNotOpened(t *testing.T) {
	f := newLinksFixture(t)
	cs, _ := f.client(t, f.worker.ID)
	_, isErr := f.call(t, cs, "create_issue", map[string]any{"title": "Bug"})
	require.False(t, isErr)
	out, isErr := f.call(t, cs, "update", map[string]any{"number": 11, "draft": false})
	require.True(t, isErr)
	assert.Contains(t, out, "is an issue")

	theirs := f.gh.add(db.LinkPR, "Theirs", func(it *github.Item) { it.Draft = true })
	out, isErr = f.call(t, cs, "update", map[string]any{"number": theirs.Number, "draft": false})
	require.True(t, isErr)
	assert.Contains(t, out, "did not approve")
	require.Len(t, f.approvals, 1)
	assert.Contains(t, f.approvals[0].Summary, "ready for review")
	for _, c := range f.gh.called() {
		assert.NotContains(t, c, "set-draft")
	}

	f.allowAll()
	out, isErr = f.call(t, cs, "update", map[string]any{"number": theirs.Number, "draft": false})
	require.False(t, isErr, out)
	assert.Contains(t, f.gh.called(), "set-draft acme/widgets #12 false")
}

func TestGhCLISetDraftUsesTheGraphQLMutations(t *testing.T) {
	answer := `{"data":{"repository":{"pullRequest":{"id":"PR_kw7"}},` +
		`"markPullRequestReadyForReview":{"pullRequest":{"number":7,"url":"https://github.com/acme/widgets/pull/7","title":"T","state":"OPEN","isDraft":false,"headRefName":"tp/x","baseRefName":"main"}},` +
		`"convertPullRequestToDraft":{"pullRequest":{"number":7,"url":"https://github.com/acme/widgets/pull/7","title":"T","state":"OPEN","isDraft":true,"headRefName":"tp/x","baseRefName":"main"}}}}`
	bin, logFile := fakeGH(t, answer, 0)
	repo := github.Repo{Owner: "acme", Name: "widgets"}

	it, err := github.CLI{Bin: bin}.SetDraft(context.Background(), repo, 7, false)
	require.NoError(t, err)
	assert.False(t, it.Draft)
	assert.Equal(t, "open", it.State)
	assert.Equal(t, "tp/x", it.Head)
	b, err := os.ReadFile(logFile)
	require.NoError(t, err)
	assert.Contains(t, string(b), "api -X POST --input - graphql")
	assert.Contains(t, string(b), "markPullRequestReadyForReview")
	assert.Contains(t, string(b), `"id":"PR_kw7"`)

	it, err = github.CLI{Bin: bin}.SetDraft(context.Background(), repo, 7, true)
	require.NoError(t, err)
	assert.True(t, it.Draft)
	b, _ = os.ReadFile(logFile)
	assert.Contains(t, string(b), "convertPullRequestToDraft")
}

// The PR is read before anything is sent: a title edit with a draft change on
// a PR closed on GitHub changes nothing.
func TestUpdateDraftOnAClosedPRSendsNoEdit(t *testing.T) {
	f := newLinksFixture(t)
	cs, _ := f.client(t, f.worker.ID)
	_, isErr := f.call(t, cs, "create_pr", map[string]any{"title": "Add a", "draft": true})
	require.False(t, isErr)
	f.gh.mu.Lock()
	it := f.gh.items[11]
	it.State = "closed"
	f.gh.items[11] = it
	f.gh.mu.Unlock()

	n := len(f.gh.called())
	out, isErr := f.call(t, cs, "update", map[string]any{"draft": false, "title": "Renamed"})
	require.True(t, isErr, out)
	assert.Contains(t, out, "only an open PR")
	for _, c := range f.gh.called()[n:] {
		assert.NotContains(t, c, "update-pr")
		assert.NotContains(t, c, "set-draft")
	}
}
