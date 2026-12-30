package project

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/agentboot/engine/enginetest"
	"github.com/tingly-dev/tingly-box/projects/internal/coordtest"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/project/github"
	"github.com/tingly-dev/tingly-box/projects/internal/project/links"
)

// With the setting off (the default) a conflict is the card's: recorded in
// the thread, shown in the coordinator's thread table, and no input for it.
func TestConflictsStayOnTheCardWhenNotificationsAreOff(t *testing.T) {
	f := eventsFixture(t)
	f.notifyConflicts(t, false)
	l := f.stackedPR(t, "Fix", "tp/work", "main")
	f.setMerge(l.Number, "conflicts")

	f.sweepAfter(links.LinkInterval)

	notes := githubNotes(t, f, f.worker.ID)
	require.Len(t, notes, 1)
	assert.Contains(t, notes[0].Content, "has merge conflicts with main.")
	assert.NotContains(t, notes[0].Payload, "coordinator_event", "the coordinator was not told")
	assert.Empty(t, githubInputs(t, f))
	assert.Equal(t, 0, f.pending(t))
	k := f.link(t, l.Number)
	assert.Equal(t, "conflicts", k.MergeState, "the card reads it from the link")
	assert.Nil(t, k.ConflictsToldAt)
	assert.Contains(t, linksNote(f.thread(t).Links), "merge=conflicts", "the coordinator's thread table still says it")

	// Turned on later, a conflict that stays is not news: nothing is sent.
	f.notifyConflicts(t, true)
	f.sweepAfter(links.LinkInterval)
	assert.Equal(t, 0, f.pending(t))
}

func TestANewProjectDoesNotNotifyTheCoordinatorAboutConflicts(t *testing.T) {
	f := newLinksFixture(t)
	p, err := f.store.GetProject(f.p.ID)
	require.NoError(t, err)
	assert.False(t, p.NotifyPRConflicts)
}

// The 30-minute cap is on the record: a restart in between does not let the
// same PR wake the coordinator again.
func TestTheConflictCapSurvivesARestart(t *testing.T) {
	f := eventsFixture(t)
	l := f.stackedPR(t, "Fix", "tp/work", "main")
	f.setMerge(l.Number, "conflicts")
	f.sweepAfter(links.LinkInterval)
	require.Equal(t, 1, f.pending(t))
	require.NotNil(t, f.link(t, l.Number).ConflictsToldAt)

	f.setMerge(l.Number, "ready")
	f.sweepAfter(links.LinkInterval)
	f.restart()
	f.setMerge(l.Number, "conflicts")
	f.sweepAfter(links.LinkInterval)
	assert.Equal(t, 1, f.pending(t), "within 30 minutes of the last event, across a restart")
	assert.Len(t, githubNotes(t, f, f.worker.ID), 3, "entered, resolved, entered again: all recorded")

	f.setMerge(l.Number, "ready")
	f.sweepAfter(links.LinkInterval)
	f.advance(links.ConflictWakeGap)
	f.setMerge(l.Number, "conflicts")
	f.sweepAfter(links.LinkInterval)
	assert.Equal(t, 2, f.pending(t), "a new entry after the gap is sent")
}

// A tool's own record of the PR keeps the conflict stamp.
func TestAToolRecordKeepsTheConflictStamp(t *testing.T) {
	f := eventsFixture(t)
	l := f.stackedPR(t, "Fix", "tp/work", "main")
	f.setMerge(l.Number, "conflicts")
	f.sweepAfter(links.LinkInterval)
	f.gh.mu.Lock()
	it := f.gh.items[l.Number]
	f.gh.mu.Unlock()
	_, err := f.links.Record(f.thread(t), github.Repo{Owner: "acme", Name: "widgets"}, db.LinkPR, db.LinkOpened, it)
	require.NoError(t, err)
	assert.NotNil(t, f.link(t, l.Number).ConflictsToldAt)
}

// resolveFixture is a project with conflict notifications off and a thread
// whose open PR GitHub says conflicts; worker scripts the thread's turns and
// the coordinator only replies.
func resolveFixture(t *testing.T, worker func(*enginetest.Turn) error) (*testFixture, *Service, *fakeGitHub, *db.Thread, db.ThreadLink) {
	t.Helper()
	f, svc := newServiceFixture(t, sinkHost{fakeSink: newFakeSink()}, worker, func(c *coordtest.Turn) error {
		c.Call("no_update", nil)
		return nil
	})
	gh := newFakeGitHub()
	svc.SetGitHub(gh)
	w := &db.Thread{ProjectID: f.project.ID, ParentID: f.project.MainThreadID, Agent: db.AgentClaudeCode, Title: "Fix export", Status: db.ThreadReady, Cwd: f.repo, SessionID: "fix-export"}
	require.NoError(t, f.store.CreateThread(w))
	it := gh.add(db.LinkPR, "Fix export", func(it *github.Item) { it.Head, it.Base, it.MergeState = "tp/x", "main", "conflicts" })
	k, err := f.store.UpsertThreadLink(w.ID, db.ThreadLink{Kind: db.LinkPR, Repo: "acme/widgets", Number: it.Number, Role: db.LinkOpened, State: db.LinkStateOpen, Head: "tp/x", Base: "main", MergeState: "conflicts"})
	require.NoError(t, err)
	return f, svc, gh, w, k
}

func noGitHubInputs(t *testing.T, f *testFixture) {
	t.Helper()
	events, err := f.store.ListThreadEvents(f.project.MainThreadID)
	require.NoError(t, err)
	for _, e := range events {
		assert.NotContains(t, e.Payload, `"kind":"github"`, "nothing about GitHub reached the coordinator")
	}
}

// The whole Resolve: the click reaches the thread as the user's own words and
// nothing is recorded on the PR; the reading after the thread's turn sees the
// push and the conflict leaves the card.
func TestResolveSendsTheUsersRequestAndTheReadingAfterTheTurnClearsIt(t *testing.T) {
	var mu sync.Mutex
	var prompt string
	var gh *fakeGitHub
	var number int
	f, svc, g, w, k := resolveFixture(t, func(turn *enginetest.Turn) error {
		mu.Lock()
		prompt = turn.Prompt
		mu.Unlock()
		gh.set(number, func(it *github.Item) { it.MergeState = "ready" }) // the thread pushed
		turn.Say("Merged main into tp/x, resolved, checks pass, pushed.", 1, 1)
		return nil
	})
	gh, number = g, k.Number

	_, err := svc.ResolveConflicts(context.Background(), w.ID, k.Repo, k.Number)
	require.NoError(t, err)
	waitQuiet(t, f, svc, w.ID)
	got, err := f.store.FindThreadLink(w.ID, k.Repo, k.Number)
	require.NoError(t, err)
	assert.Equal(t, "conflicts", got.MergeState, "still what GitHub last said: nothing read yet")

	// The turn's end asked for a reading; it falls due a little later.
	svc.Links.FollowUps(context.Background())
	got, _ = f.store.FindThreadLink(w.ID, k.Repo, k.Number)
	assert.Equal(t, "conflicts", got.MergeState, "not due yet")
	clock := time.Now().Add(links.FollowUpAfter)
	svc.Links.Now = func() time.Time { return clock }
	svc.Links.FollowUps(context.Background())
	got, _ = f.store.FindThreadLink(w.ID, k.Repo, k.Number)
	assert.Equal(t, "ready", got.MergeState, "the mark is gone with the conflict")

	mu.Lock()
	p := prompt
	mu.Unlock()
	assert.Contains(t, p, "Resolve the merge conflicts on PR #11 (tp/x → main): merge origin/main into tp/x (no rebase)")
	assert.Contains(t, p, "plain push (no force-push)")
	assert.Contains(t, p, "read the PR with view")
	assert.Contains(t, p, "ask me before choosing")
	assert.NotContains(t, p, "From the project coordinator", "the user's own words, not relayed")

	events, err := f.store.ListThreadEvents(w.ID)
	require.NoError(t, err)
	user, cleared := false, false
	for _, e := range events {
		if e.Kind == db.EvUser && strings.HasPrefix(e.Content, resolveLead("#"+strconv.Itoa(k.Number))) {
			user = true
			assert.Empty(t, e.Source, "sent as the user on the web")
		}
		cleared = cleared || (e.Kind == db.EvSystem && e.Content == "Conflicts on PR #11 are resolved.")
	}
	assert.True(t, user, "the thread shows the user's message")
	assert.True(t, cleared, "the thread records the conflict gone")
	noGitHubInputs(t, f)
}

// A Resolve whose push did not clear the conflict leaves the mark: there is no
// state to get stuck in, and pressing it again sends again.
func TestResolveThatDidNotClearKeepsTheMarkAndCanBePressedAgain(t *testing.T) {
	f, svc, _, w, k := resolveFixture(t, func(turn *enginetest.Turn) error {
		turn.Say("Pushed.", 1, 1)
		return nil
	})
	_, err := svc.ResolveConflicts(context.Background(), w.ID, k.Repo, k.Number)
	require.NoError(t, err)
	waitQuiet(t, f, svc, w.ID)
	clock := time.Now().Add(links.FollowUpAfter)
	svc.Links.Now = func() time.Time { return clock }
	svc.Links.FollowUps(context.Background())
	got, err := f.store.FindThreadLink(w.ID, k.Repo, k.Number)
	require.NoError(t, err)
	assert.Equal(t, "conflicts", got.MergeState)

	_, err = svc.ResolveConflicts(context.Background(), w.ID, k.Repo, k.Number)
	require.NoError(t, err)
	waitQuiet(t, f, svc, w.ID)
	noGitHubInputs(t, f)
}

func TestResolveRefusesWhatHasNoConflict(t *testing.T) {
	f, svc, _, w, k := resolveFixture(t, func(turn *enginetest.Turn) error {
		turn.Say("ok", 1, 1)
		return nil
	})
	_, err := svc.ResolveConflicts(context.Background(), w.ID, k.Repo, 99)
	assert.ErrorIs(t, err, db.ErrNotFound)

	_, err = f.store.UpdateThreadLink(w.ID, k.Repo, k.Kind, k.Number, func(l *db.ThreadLink) { l.MergeState = "ready" })
	require.NoError(t, err)
	_, err = svc.ResolveConflicts(context.Background(), w.ID, k.Repo, k.Number)
	assert.ErrorIs(t, err, ErrNoConflict, "nothing to resolve")

	_, err = f.store.UpdateThreadLink(w.ID, k.Repo, k.Kind, k.Number, func(l *db.ThreadLink) { l.MergeState, l.Role = "conflicts", db.LinkCommented })
	require.NoError(t, err)
	_, err = svc.ResolveConflicts(context.Background(), w.ID, k.Repo, k.Number)
	assert.ErrorIs(t, err, ErrNoConflict, "not the thread's own PR")
}

// Every GitHub call of a thread is followed by one reading of its unsettled
// PRs: create_pr pushes while GitHub still answers "unknown", so the call's
// own answer keeps the conflict, and the reading after it clears it.
func TestAGitHubCallIsFollowedByAReadingOfTheUnsettledPRs(t *testing.T) {
	f := newLinksFixture(t)
	cs, _ := f.client(t, f.worker.ID)
	out, isErr := f.call(t, cs, "create_pr", map[string]any{"title": "Add a"})
	require.False(t, isErr, out)
	f.setMerge(11, "conflicts")
	f.links.FollowUps(context.Background())
	f.advance(links.FollowUpAfter)
	f.links.FollowUps(context.Background())
	require.Equal(t, "conflicts", f.link(t, 11).MergeState, "the reading after create_pr sees the conflict")

	reads := func() int {
		n := 0
		for _, c := range f.gh.called() {
			if strings.HasPrefix(c, "read ") {
				n++
			}
		}
		return n
	}
	// The thread pushes the fix with create_pr; GitHub has not worked it out yet.
	f.setMerge(11, "unknown")
	f.advance(time.Minute)
	out, isErr = f.call(t, cs, "create_pr", map[string]any{"title": "Add a", "force": true})
	require.False(t, isErr, out)
	assert.Equal(t, "conflicts", f.link(t, 11).MergeState, "unknown keeps the last answer")
	due := f.links.FollowUpsDue()[f.worker.ID]
	// A call before the reading is due joins it.
	f.advance(5 * time.Second)
	out, isErr = f.call(t, cs, "view", map[string]any{"number": 11})
	require.False(t, isErr, out)
	assert.Equal(t, due, f.links.FollowUpsDue()[f.worker.ID], "one reading for both calls")
	f.setMerge(11, "ready")
	before := reads()
	f.advance(links.FollowUpAfter)
	f.links.FollowUps(context.Background())
	assert.Equal(t, before+1, reads())
	assert.Equal(t, "ready", f.link(t, 11).MergeState, "the mark is gone")

	// A PR that merges cleanly is settled: a call costs no reading for it.
	_, _ = f.call(t, cs, "comment", map[string]any{"number": 11, "body": "thanks"})
	before = reads()
	f.advance(links.FollowUpAfter)
	f.links.FollowUps(context.Background())
	assert.Equal(t, before, reads())
}

// The end of a turn asks for a reading only when the thread has an unsettled
// PR, and none is made while GitHub's request budget is low.
func TestATurnIsFollowedByAReadingOnlyWhenAPRIsUnsettled(t *testing.T) {
	f := eventsFixture(t)
	l := f.stackedPR(t, "Fix", "tp/work", "main")
	f.setMerge(l.Number, "ready")
	f.sweepAfter(links.LinkInterval)
	f.links.AfterTurn(f.thread(t).ID)
	assert.Empty(t, f.links.FollowUpsDue(), "a PR that merges cleanly needs no reading")

	f.setMerge(l.Number, "conflicts")
	f.sweepAfter(links.LinkInterval)
	f.links.AfterTurn(f.thread(t).ID)
	assert.Contains(t, f.links.FollowUpsDue(), f.worker.ID)

	f.links.NoteRate(github.Rate{Remaining: links.RateFloor - 1, ResetAt: f.clock.Add(time.Hour)})
	f.setMerge(l.Number, "ready")
	f.advance(links.FollowUpAfter)
	f.links.FollowUps(context.Background())
	assert.Equal(t, "conflicts", f.link(t, l.Number).MergeState, "nothing read while the budget is low")
	assert.Empty(t, f.links.FollowUpsDue(), "and the reading is not kept for later: the sweep has it")
}
