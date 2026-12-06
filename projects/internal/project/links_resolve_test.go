package project

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/agentboot/engine/enginetest"
	"github.com/tingly-dev/tingly-box/projects/internal/coordtest"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// With the setting off (the default) a conflict is the card's: recorded in
// the thread, shown in the coordinator's thread table, and no input for it.
func TestConflictsStayOnTheCardWhenNotificationsAreOff(t *testing.T) {
	f := eventsFixture(t)
	f.notifyConflicts(t, false)
	l := f.stackedPR(t, "Fix", "tp/work", "main")
	f.setMerge(l.Number, "conflicts")

	f.sweepAfter(linkInterval)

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
	f.sweepAfter(linkInterval)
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
	f.sweepAfter(linkInterval)
	require.Equal(t, 1, f.pending(t))
	require.NotNil(t, f.link(t, l.Number).ConflictsToldAt)

	f.setMerge(l.Number, "ready")
	f.sweepAfter(linkInterval)
	f.restart()
	f.setMerge(l.Number, "conflicts")
	f.sweepAfter(linkInterval)
	assert.Equal(t, 1, f.pending(t), "within 30 minutes of the last event, across a restart")
	assert.Len(t, githubNotes(t, f, f.worker.ID), 3, "entered, resolved, entered again: all recorded")

	f.setMerge(l.Number, "ready")
	f.sweepAfter(linkInterval)
	f.advance(conflictWakeGap)
	f.setMerge(l.Number, "conflicts")
	f.sweepAfter(linkInterval)
	assert.Equal(t, 2, f.pending(t), "a new entry after the gap is sent")
}

// A tool's own record of the PR keeps the conflict stamp and the Resolve.
func TestAToolRecordKeepsTheConflictStampAndResolve(t *testing.T) {
	f := eventsFixture(t)
	l := f.stackedPR(t, "Fix", "tp/work", "main")
	f.setMerge(l.Number, "conflicts")
	f.sweepAfter(linkInterval)
	_, err := f.store.UpdateThreadLink(f.worker.ID, l.Repo, l.Kind, l.Number, func(k *db.ThreadLink) {
		k.Resolve = &db.LinkResolve{State: db.ResolveRunning, At: *f.clock}
	})
	require.NoError(t, err)
	f.gh.mu.Lock()
	it := f.gh.items[l.Number]
	f.gh.mu.Unlock()
	_, err = f.links.record(f.thread(t), GitHubRepo{Owner: "acme", Name: "widgets"}, db.LinkPR, db.LinkOpened, it)
	require.NoError(t, err)
	k := f.link(t, l.Number)
	assert.NotNil(t, k.ConflictsToldAt)
	require.NotNil(t, k.Resolve)
	assert.Equal(t, db.ResolveRunning, k.Resolve.State)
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
	it := gh.add(db.LinkPR, "Fix export", func(it *GitHubItem) { it.Head, it.Base, it.MergeState = "tp/x", "main", "conflicts" })
	k, err := f.store.UpsertThreadLink(w.ID, db.ThreadLink{Kind: db.LinkPR, Repo: "acme/widgets", Number: it.Number, Role: db.LinkOpened, State: db.LinkStateOpen, Head: "tp/x", Base: "main", MergeState: "conflicts"})
	require.NoError(t, err)
	return f, svc, gh, w, k
}

func resolveOf(t *testing.T, f *testFixture, threadID string, number int) *db.LinkResolve {
	t.Helper()
	k, err := f.store.FindThreadLink(threadID, "acme/widgets", number)
	require.NoError(t, err)
	return k.Resolve
}

func noGitHubInputs(t *testing.T, f *testFixture) {
	t.Helper()
	events, err := f.store.ListThreadEvents(f.project.MainThreadID)
	require.NoError(t, err)
	for _, e := range events {
		assert.NotContains(t, e.Payload, `"kind":"github"`, "nothing about GitHub reached the coordinator")
	}
}

// The whole Resolve: the click reaches the thread as the user's own words,
// the turn ends, the PR is read again and the conflict is gone from the card.
func TestResolveSendsTheUsersRequestAndClearsWhenTheConflictIsGone(t *testing.T) {
	var mu sync.Mutex
	var prompt string
	var gh *fakeGitHub
	var number int
	f, svc, g, w, k := resolveFixture(t, func(turn *enginetest.Turn) error {
		mu.Lock()
		prompt = turn.Prompt
		mu.Unlock()
		gh.set(number, func(it *GitHubItem) { it.MergeState = "ready" }) // the thread pushed
		turn.Say("Merged main into tp/x, resolved, checks pass, pushed.", 1, 1)
		return nil
	})
	gh, number = g, k.Number

	_, err := svc.ResolveConflicts(context.Background(), w.ID, k.Repo, k.Number)
	require.NoError(t, err)
	r := resolveOf(t, f, w.ID, k.Number)
	require.NotNil(t, r, "marked at once")

	require.Eventually(t, func() bool { return resolveOf(t, f, w.ID, k.Number) == nil }, 5*time.Second, 10*time.Millisecond, "cleared once GitHub says the conflict is gone")
	got, err := f.store.FindThreadLink(w.ID, k.Repo, k.Number)
	require.NoError(t, err)
	assert.Equal(t, "ready", got.MergeState)

	mu.Lock()
	p := prompt
	mu.Unlock()
	assert.Contains(t, p, "Resolve the merge conflicts on PR #11 (tp/x → main): merge origin/main into tp/x (no rebase)")
	assert.Contains(t, p, "plain push (no force-push)")
	assert.Contains(t, p, "ask me before choosing")
	assert.NotContains(t, p, "From the project coordinator", "the user's own words, not relayed")

	require.Eventually(t, func() bool {
		events, _ := f.store.ListThreadEvents(w.ID)
		for _, e := range events {
			if e.Kind == db.EvSystem && e.Content == "Conflicts on PR #11 are resolved." {
				return true
			}
		}
		return false
	}, 5*time.Second, 10*time.Millisecond, "the thread records the conflict gone")
	events, err := f.store.ListThreadEvents(w.ID)
	require.NoError(t, err)
	user := false
	for _, e := range events {
		if e.Kind == db.EvUser && strings.HasPrefix(e.Content, resolveLead(k.Number)) {
			user = true
			assert.Empty(t, e.Source, "sent as the user on the web")
		}
	}
	assert.True(t, user, "the thread shows the user's message")
	waitQuiet(t, f, svc, w.ID)
	noGitHubInputs(t, f)
}

func TestResolveThatStillConflictsNeedsHelp(t *testing.T) {
	f, svc, _, w, k := resolveFixture(t, func(turn *enginetest.Turn) error {
		turn.Say("Pushed.", 1, 1)
		return nil
	})
	_, err := svc.ResolveConflicts(context.Background(), w.ID, k.Repo, k.Number)
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		r := resolveOf(t, f, w.ID, k.Number)
		return r != nil && r.State == db.ResolveChecking
	}, 5*time.Second, 10*time.Millisecond, "the turn ended: checking")
	waitQuiet(t, f, svc, w.ID)

	// GitHub right after the push may not have caught up: no verdict yet.
	_, err = svc.Links.RefreshThread(context.Background(), w.ID, nil)
	require.NoError(t, err)
	assert.Equal(t, db.ResolveChecking, resolveOf(t, f, w.ID, k.Number).State)

	clock := time.Now().Add(resolveCheckGrace)
	svc.Links.now = func() time.Time { return clock }
	_, err = svc.Links.RefreshThread(context.Background(), w.ID, nil)
	require.NoError(t, err)
	r := resolveOf(t, f, w.ID, k.Number)
	require.NotNil(t, r)
	assert.Equal(t, db.ResolveNeedsHelp, r.State)
	assert.Contains(t, r.Note, "still reports conflicts")

	// Pressing it again sends again.
	_, err = svc.ResolveConflicts(context.Background(), w.ID, k.Repo, k.Number)
	require.NoError(t, err)
	waitQuiet(t, f, svc, w.ID)
	noGitHubInputs(t, f)
}

func TestResolveWhoseTurnFailsNeedsHelp(t *testing.T) {
	f, svc, _, w, k := resolveFixture(t, func(turn *enginetest.Turn) error {
		return errors.New("model unavailable")
	})
	_, err := svc.ResolveConflicts(context.Background(), w.ID, k.Repo, k.Number)
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		r := resolveOf(t, f, w.ID, k.Number)
		return r != nil && r.State == db.ResolveNeedsHelp
	}, 5*time.Second, 10*time.Millisecond)
	waitQuiet(t, f, svc, w.ID)
}

func TestResolveWhoseThreadAsksTheUserNeedsHelp(t *testing.T) {
	f, svc, _, w, k := resolveFixture(t, func(turn *enginetest.Turn) error {
		turn.Say("Both sides rename the export.\nNEEDS_INPUT: keep which name?", 1, 1)
		return nil
	})
	_, err := svc.ResolveConflicts(context.Background(), w.ID, k.Repo, k.Number)
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		r := resolveOf(t, f, w.ID, k.Number)
		return r != nil && r.State == db.ResolveNeedsHelp
	}, 5*time.Second, 10*time.Millisecond)
	waitQuiet(t, f, svc, w.ID)
}

func TestResolveRefusesWhatHasNoConflict(t *testing.T) {
	block := make(chan struct{})
	f, svc, _, w, k := resolveFixture(t, func(turn *enginetest.Turn) error {
		<-block
		turn.Say("ok", 1, 1)
		return nil
	})
	_, err := svc.ResolveConflicts(context.Background(), w.ID, k.Repo, 99)
	assert.ErrorIs(t, err, db.ErrNotFound)

	_, err = svc.ResolveConflicts(context.Background(), w.ID, k.Repo, k.Number)
	require.NoError(t, err)
	_, err = svc.ResolveConflicts(context.Background(), w.ID, k.Repo, k.Number)
	assert.ErrorIs(t, err, ErrNoConflict, "one Resolve at a time")
	close(block)
	waitQuiet(t, f, svc, w.ID)

	_, err = f.store.UpdateThreadLink(w.ID, k.Repo, k.Kind, k.Number, func(l *db.ThreadLink) { l.MergeState, l.Resolve = "ready", nil })
	require.NoError(t, err)
	_, err = svc.ResolveConflicts(context.Background(), w.ID, k.Repo, k.Number)
	assert.ErrorIs(t, err, ErrNoConflict, "nothing to resolve")
}

// A Resolve pressed while the thread runs another turn waits for its message:
// the end of the turn before it is not its outcome.
func TestTheTurnBeforeTheResolveMessageIsNotItsOutcome(t *testing.T) {
	f := eventsFixture(t)
	l := f.stackedPR(t, "Fix", "tp/work", "main")
	_, err := f.store.UpdateThreadLink(f.worker.ID, l.Repo, l.Kind, l.Number, func(k *db.ThreadLink) {
		k.MergeState, k.Resolve = "conflicts", &db.LinkResolve{State: db.ResolveRunning, At: *f.clock}
	})
	require.NoError(t, err)
	k := f.link(t, l.Number)
	require.NoError(t, f.store.AddThreadEvent(&db.ThreadEvent{ThreadID: f.worker.ID, Kind: db.EvQueued, Content: resolveMessage(*k), Payload: `{"state":"held"}`}))

	f.links.turnEnded(Report{Thread: *f.thread(t), Kind: ReportFinished})
	assert.Equal(t, db.ResolveRunning, f.link(t, l.Number).Resolve.State)
}
