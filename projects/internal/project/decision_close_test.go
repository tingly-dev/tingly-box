package project

import (
	"context"
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/project/links"
	"github.com/tingly-dev/tingly-box/projects/internal/utils"
)

// A new card about the same thread and PR replaces the one still waiting: the
// older closes as superseded, naming the newer, and the coordinator is told.
// A card about another PR of the same thread, or about nothing, replaces none.
func TestANewCardSupersedesTheOldOneAboutTheSameThreadAndPR(t *testing.T) {
	c, p := citeFixture(t)
	a := conflictThread(t, c, p, "Fix login", 12)
	require.NoError(t, c.store.UpdateThreadLinks(a.ID, func(l []db.ThreadLink) []db.ThreadLink {
		return append(l, db.ThreadLink{Kind: db.LinkPR, Repo: "acme/widgets", Number: 13, State: db.LinkStateOpen, Role: db.LinkOpened})
	}))
	first := askAbout(t, c, p, `{"question":"Merge PR #12?",`+conflictOptions+`,"thread_id":"`+a.ID[:8]+`","number":12}`)
	other := askAbout(t, c, p, `{"question":"Merge PR #13?",`+conflictOptions+`,"thread_id":"`+a.ID[:8]+`","number":13}`)
	loose := askAbout(t, c, p, `{"question":"Rename the project?",`+conflictOptions+`}`)
	loose2 := askAbout(t, c, p, `{"question":"Rename it again?",`+conflictOptions+`}`)

	var d Decision
	_, err := c.requestDecision(t.Context(), p, mustDecision(t, `{"question":"Rebase PR #12 first?",`+conflictOptions+`,"thread_id":"`+a.ID[:8]+`","number":12}`))
	require.NoError(t, err)
	newer := lastDecision(t, c, p)

	d = decisionNow(t, c, first.ID)
	assert.Equal(t, DecisionSuperseded, d.Closed)
	assert.Equal(t, newer.ID, d.SupersededBy)
	assert.NotNil(t, d.ClosedAt)
	assert.False(t, PendingDecision(*mustEvent(t, c, first.ID)))
	assert.True(t, decisionNow(t, c, other.ID).waiting(), "another PR of the thread is another question")
	assert.True(t, decisionNow(t, c, loose.ID).waiting(), "a card about nothing replaces nothing")
	assert.True(t, decisionNow(t, c, loose2.ID).waiting())
	assert.True(t, decisionNow(t, c, newer.ID).waiting())

	// The tool result tells the coordinator, and its history shows why.
	out, err := c.requestDecision(t.Context(), p, mustDecision(t, `{"question":"Still rebase PR #12?",`+conflictOptions+`,"thread_id":"#`+strconv.Itoa(a.Seq)+`"}`))
	require.NoError(t, err)
	// No number: the thread has two open PRs, so it is about the thread, and
	// replaces every card still waiting about it.
	assert.Contains(t, out, "replaces your earlier card")
	assert.Contains(t, out, utils.Short(newer.ID))
	assert.Contains(t, out, utils.Short(other.ID))
	assert.Contains(t, historyOf(t, c, newer.ID), "closed, superseded by a newer card")
}

// A card about a PR closes when the PR is merged or closed, whether or not the
// coordinator hears of it, with the reason on the card. A card about another
// thread's PR of the same number is left alone.
func TestACardClosesWhenItsPRIsMergedOrClosed(t *testing.T) {
	for _, kind := range []string{links.EventPRMerged, links.EventPRClosed} {
		t.Run(kind, func(t *testing.T) {
			c, p := citeFixture(t)
			a := conflictThread(t, c, p, "Fix login", 21)
			b := conflictThread(t, c, p, "Other repo", 21)
			mine := askAbout(t, c, p, `{"question":"Merge it?",`+conflictOptions+`,"thread_id":"`+a.ID[:8]+`","number":21}`)
			theirs := askAbout(t, c, p, `{"question":"Merge theirs?",`+conflictOptions+`,"thread_id":"`+b.ID[:8]+`","number":21}`)

			state := db.LinkStateMerged
			if kind == links.EventPRClosed {
				state = db.LinkStateClosed
			}
			c.onPRChanges([]links.PRChange{{ThreadID: a.ID, Kind: kind, Quiet: true,
				Link: db.ThreadLink{Kind: db.LinkPR, Repo: "acme/widgets", Number: 21, State: state, Role: db.LinkOpened}}})

			d := decisionNow(t, c, mine.ID)
			assert.Equal(t, DecisionResolved, d.Closed)
			assert.Equal(t, kind, d.ResolvedBy)
			assert.Contains(t, d.ClosedNote, "PR #21")
			assert.True(t, decisionNow(t, c, theirs.ID).waiting(), "another thread's PR is not this one")
		})
	}
}

// A card asked while its PR had conflicts closes once GitHub reports them
// gone; a card about the same PR asked for another reason does not.
func TestAConflictCardClosesWhenTheConflictIsGone(t *testing.T) {
	c, p := citeFixture(t)
	a := conflictThread(t, c, p, "Fix login", 31)
	b := conflictThread(t, c, p, "Add export", 32)
	require.NoError(t, c.store.UpdateThreadLinks(a.ID, func(l []db.ThreadLink) []db.ThreadLink {
		l[0].MergeState = "conflicts"
		return l
	}))
	conflict := askAbout(t, c, p, `{"question":"Resolve the conflicts of PR #31?",`+conflictOptions+`,"thread_id":"`+a.ID[:8]+`"}`)
	plain := askAbout(t, c, p, `{"question":"Merge PR #32?",`+conflictOptions+`,"thread_id":"`+b.ID[:8]+`"}`)
	assert.True(t, decisionNow(t, c, conflict.ID).Conflicts, "the system marks a card asked while its PR conflicts")
	assert.False(t, decisionNow(t, c, plain.ID).Conflicts)

	gone := func(th *db.Thread, n int) {
		c.onPRChanges([]links.PRChange{{ThreadID: th.ID, Kind: links.EventPRConflictsGone, Quiet: true,
			Link: db.ThreadLink{Kind: db.LinkPR, Repo: "acme/widgets", Number: n, State: db.LinkStateOpen, MergeState: "clean", Role: db.LinkOpened}}})
	}
	gone(b, 32)
	assert.True(t, decisionNow(t, c, plain.ID).waiting(), "a card not about the conflict stays")
	gone(a, 31)
	d := decisionNow(t, c, conflict.ID)
	assert.Equal(t, DecisionResolved, d.Closed)
	assert.Equal(t, links.EventPRConflictsGone, d.ResolvedBy)
}

// With an expiry set, a card still waiting that long closes as expired; it
// stays in the conversation. Off (the default) leaves it waiting.
func TestAnOldCardExpiresUnderTheProjectSetting(t *testing.T) {
	c, p := citeFixture(t)
	old := addMain(t, c, p, db.ThreadEvent{Kind: db.EvDecision, Content: "Merge?", CreatedAt: time.Now().Add(-3 * time.Hour),
		Payload: `{"question":"Merge?",` + conflictOptions + `}`})
	fresh := askAbout(t, c, p, `{"question":"Ship?",`+conflictOptions+`}`)

	c.RetimeAutoAnswers(p.ID)
	time.Sleep(30 * time.Millisecond)
	assert.True(t, decisionNow(t, c, old.ID).waiting(), "off by default")

	p.DecisionExpiryHours = 2
	require.NoError(t, c.store.SaveProject(p))
	c.RetimeAutoAnswers(p.ID)
	require.Eventually(t, func() bool { return decisionNow(t, c, old.ID).Closed == DecisionExpired }, 2*time.Second, 10*time.Millisecond)
	assert.True(t, decisionNow(t, c, fresh.ID).waiting(), "a card younger than the setting waits")
	_, err := c.store.GetThreadEvent(old.ID)
	require.NoError(t, err, "an expired card is kept")
}

// The user closes cards without answering: handled or dismissed. A closed
// card takes no answer, and cards already settled are skipped.
func TestTheUserDismissesCards(t *testing.T) {
	c, p := citeFixture(t)
	a := askAbout(t, c, p, `{"question":"One?",`+conflictOptions+`}`)
	b := askAbout(t, c, p, `{"question":"Two?",`+conflictOptions+`}`)
	answered := askAbout(t, c, p, `{"question":"Three?",`+conflictOptions+`}`)
	_, err := c.Choose(t.Context(), p.MainThreadID, answered.ID, 0, Source{})
	require.NoError(t, err)

	closed, err := c.DismissDecisions(p.MainThreadID, []string{a.ID}, DecisionHandled)
	require.NoError(t, err)
	require.Len(t, closed, 1)
	assert.Equal(t, DecisionHandled, decisionNow(t, c, a.ID).Closed)

	closed, err = c.DismissDecisions(p.MainThreadID, []string{a.ID, b.ID, answered.ID}, "")
	require.NoError(t, err)
	require.Len(t, closed, 1, "only the card still waiting closes")
	assert.Equal(t, b.ID, closed[0].ID)
	assert.Equal(t, DecisionDismissed, decisionNow(t, c, b.ID).Closed)
	assert.Equal(t, DecisionHandled, decisionNow(t, c, a.ID).Closed, "a closed card keeps its first reason")
	assert.Nil(t, decisionNow(t, c, answered.ID).ClosedAt, "an answered card stays answered")

	_, err = c.Choose(t.Context(), p.MainThreadID, b.ID, 0, Source{})
	assert.ErrorIs(t, err, ErrDecisionClosed)
	_, err = c.DismissDecisions(p.MainThreadID, []string{a.ID}, "forget")
	assert.Error(t, err, "only handled or dismissed")
	_, err = c.DismissDecisions(p.MainThreadID, nil, "")
	assert.Error(t, err)
}

// The coordinator withdraws a card it asked, by the id its history names,
// with a reason the user reads; an answered card cannot be withdrawn.
func TestCloseDecisionToolWithdrawsACard(t *testing.T) {
	c, p := citeFixture(t)
	card := askAbout(t, c, p, `{"question":"Merge?",`+conflictOptions+`}`)
	answered := askAbout(t, c, p, `{"question":"Ship?",`+conflictOptions+`}`)
	_, err := c.Choose(t.Context(), p.MainThreadID, answered.ID, 1, Source{})
	require.NoError(t, err)

	_, err = c.closeDecisionTool(context.Background(), p, struct{ Card, Reason string }{Card: utils.Short(card.ID)})
	assert.ErrorContains(t, err, "reason is required")
	_, err = c.closeDecisionTool(context.Background(), p, struct{ Card, Reason string }{Card: "zzzz", Reason: "x"})
	assert.ErrorContains(t, err, "no decision card")

	out, err := c.closeDecisionTool(context.Background(), p, struct{ Card, Reason string }{Card: utils.Short(card.ID), Reason: "the user answered in the chat"})
	require.NoError(t, err)
	assert.Contains(t, out, "closed card "+utils.Short(card.ID))
	d := decisionNow(t, c, card.ID)
	assert.Equal(t, DecisionWithdrawn, d.Closed)
	assert.Equal(t, "the user answered in the chat", d.ClosedNote)
	assert.Contains(t, d.closedReason(), "the user answered in the chat")

	out, err = c.closeDecisionTool(context.Background(), p, struct{ Card, Reason string }{Card: utils.Short(card.ID), Reason: "again"})
	require.NoError(t, err)
	assert.Contains(t, out, "already closed")
	_, err = c.closeDecisionTool(context.Background(), p, struct{ Card, Reason string }{Card: utils.Short(answered.ID), Reason: "moot"})
	assert.ErrorContains(t, err, "already answered")

	hist := historyOf(t, c, card.ID)
	assert.Contains(t, hist, "closed, withdrawn by you: the user answered in the chat")
	assert.NotContains(t, hist, "recommended", "a closed card recommends nothing")
}

func mustDecision(t *testing.T, input string) Decision {
	t.Helper()
	var d Decision
	require.NoError(t, json.Unmarshal([]byte(input), &d))
	return d
}

func mustEvent(t *testing.T, c *Coordinator, id string) *db.ThreadEvent {
	t.Helper()
	m, err := c.store.GetThreadEvent(id)
	require.NoError(t, err)
	return m
}

func lastDecision(t *testing.T, c *Coordinator, p *db.Project) db.ThreadEvent {
	t.Helper()
	events, err := c.store.ListDecisionEvents(p.MainThreadID)
	require.NoError(t, err)
	require.NotEmpty(t, events)
	return events[len(events)-1]
}

// historyOf is how the coordinator's history renders one card (after a user
// message: a history starts with one).
func historyOf(t *testing.T, c *Coordinator, id string) string {
	t.Helper()
	hist := renderHistory([]db.ThreadEvent{{Kind: db.EvUser, Content: "hi"}, *mustEvent(t, c, id)}, "")
	require.Len(t, hist, 2)
	return hist[1].Content
}

// One thread with PR #21 in two repositories: the merge of one closes only
// the card about that one.
func TestACardClosesOnlyForItsOwnRepositorysPR(t *testing.T) {
	c, p := citeFixture(t)
	a := conflictThread(t, c, p, "Two repos", 21)
	require.NoError(t, c.store.UpdateThreadLinks(a.ID, func(l []db.ThreadLink) []db.ThreadLink {
		return append(l, db.ThreadLink{Kind: db.LinkPR, Repo: "acme/other", Number: 21, State: db.LinkStateOpen, Role: db.LinkOpened})
	}))
	other := askAbout(t, c, p, `{"question":"Merge it?",`+conflictOptions+`,"thread_id":"`+a.ID[:8]+`","repo":"acme/other","number":21}`)
	c.onPRChanges([]links.PRChange{{ThreadID: a.ID, Kind: links.EventPRMerged, Quiet: true,
		Link: db.ThreadLink{Kind: db.LinkPR, Repo: "acme/widgets", Number: 21, State: db.LinkStateMerged, Role: db.LinkOpened}}})
	assert.True(t, decisionNow(t, c, other.ID).waiting(), "acme/widgets#21 merged, not acme/other#21")
	c.onPRChanges([]links.PRChange{{ThreadID: a.ID, Kind: links.EventPRMerged, Quiet: true,
		Link: db.ThreadLink{Kind: db.LinkPR, Repo: "acme/other", Number: 21, State: db.LinkStateMerged, Role: db.LinkOpened}}})
	d := decisionNow(t, c, other.ID)
	assert.Equal(t, DecisionResolved, d.Closed)
	assert.Contains(t, d.ClosedNote, "acme/other#21")
}
