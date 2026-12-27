package project

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/utils"
)

// autoStartFixture is a project with auto-start on or off and one worker
// thread (#1) that can ask for more, with the given origin.
func autoStartFixture(t *testing.T, on bool, origin string) (*testFixture, *Service, *db.Thread) {
	t.Helper()
	f, svc := newServiceFixture(t, testHost{}, idleScript, nil)
	p, err := f.store.GetProject(f.project.ID)
	require.NoError(t, err)
	p.AutoStartRequests = on
	require.NoError(t, f.store.SaveProject(p))
	f.project = p
	asker := &db.Thread{ProjectID: p.ID, ParentID: p.MainThreadID, Title: "Fix login", Task: "fix it", Status: db.ThreadIdle, Origin: origin}
	require.NoError(t, f.store.CreateThread(asker))
	return f, svc, asker
}

// notifyFrom records th's notify_coordinator in the conversation, at.
func notifyFrom(t *testing.T, f *testFixture, svc *Service, th *db.Thread, at time.Time) {
	t.Helper()
	e := &db.ThreadEvent{Kind: db.EvThreadUpdate, Content: "The export bug needs its own thread.", CreatedAt: at,
		Payload: utils.JSONString(map[string]any{"thread_id": th.ID, "title": th.Title, "kind": ReportNotify, "status": th.Status})}
	svc.Coordinator.addEvent(f.project.ID, e)
}

func propose(t *testing.T, f *testFixture, svc *Service, requestedBy string, titles ...string) (string, suggestionsPayload) {
	t.Helper()
	in := proposeInput{RequestedBy: requestedBy}
	for _, title := range titles {
		in.Threads = append(in.Threads, proposedThread{Suggestion: Suggestion{Title: title, Task: "do " + title, Repo: "none"}})
	}
	p, err := f.store.GetProject(f.project.ID)
	require.NoError(t, err)
	out, err := svc.Coordinator.proposeThreads(context.Background(), p, in)
	require.NoError(t, err)
	events, err := f.store.ListThreadEvents(p.MainThreadID)
	require.NoError(t, err)
	var card *db.ThreadEvent
	for i := range events {
		if events[i].Kind == db.EvSuggestions {
			card = &events[i]
		}
	}
	require.NotNil(t, card)
	var pl suggestionsPayload
	require.NoError(t, json.Unmarshal([]byte(card.Payload), &pl))
	return out, pl
}

func startedCount(pl suggestionsPayload) int {
	n := 0
	for _, s := range pl.Suggestions {
		if s.ThreadID != "" {
			n++
		}
	}
	return n
}

func TestAutoStartOffLeavesTheCardButNamesWhoAsked(t *testing.T) {
	f, svc, asker := autoStartFixture(t, false, "coordinator")
	notifyFrom(t, f, svc, asker, time.Now())

	out, pl := propose(t, f, svc, "#1", "Fix export")
	assert.Equal(t, 0, startedCount(pl))
	assert.Equal(t, asker.ID, pl.RequestedBy)
	assert.Equal(t, 1, pl.RequestedBySeq)
	assert.Nil(t, pl.AutoStart, "auto-start off writes no auto-start record")
	assert.Contains(t, out, "the user can start them from the card")
	assert.Len(t, threadsOf(t, f), 1, "only the asking thread")
}

func TestAutoStartStartsWhatAThreadAskedFor(t *testing.T) {
	f, svc, asker := autoStartFixture(t, true, "coordinator")
	notifyFrom(t, f, svc, asker, time.Now())

	out, pl := propose(t, f, svc, asker.ID[:8], "Fix export", "Add export test")
	assert.Equal(t, 2, startedCount(pl))
	require.NotNil(t, pl.AutoStart)
	assert.Equal(t, 2, pl.AutoStart.Started)
	assert.Empty(t, pl.AutoStart.Held)
	assert.Contains(t, out, "started automatically")
	for _, s := range pl.Suggestions {
		th, err := f.store.GetThread(s.ThreadID)
		require.NoError(t, err)
		assert.Equal(t, OriginAuto, th.Origin)
	}
}

func TestAutoStartNeedsARequest(t *testing.T) {
	f, svc, asker := autoStartFixture(t, true, "coordinator")
	notifyFrom(t, f, svc, asker, time.Now())

	// The coordinator's own plan never auto-starts.
	_, pl := propose(t, f, svc, "", "Own idea")
	assert.Equal(t, 0, startedCount(pl))
	assert.Nil(t, pl.AutoStart)
}

func TestAutoStartNeedsARecentNotifyFromThatThread(t *testing.T) {
	f, svc, asker := autoStartFixture(t, true, "coordinator")
	out, pl := propose(t, f, svc, "#1", "Fix export")
	assert.Equal(t, 0, startedCount(pl), "no notify: the request is unverified")
	require.NotNil(t, pl.AutoStart)
	assert.Equal(t, HeldUnverified, pl.AutoStart.Held)
	assert.Contains(t, out, "not started automatically")

	notifyFrom(t, f, svc, asker, time.Now().Add(-3*time.Hour))
	_, pl = propose(t, f, svc, "#1", "Fix export")
	assert.Equal(t, 0, startedCount(pl), "a notify older than the window does not count")
	assert.Equal(t, HeldUnverified, pl.AutoStart.Held)
}

func TestAutoStartDoesNotChain(t *testing.T) {
	f, svc, asker := autoStartFixture(t, true, OriginAuto)
	notifyFrom(t, f, svc, asker, time.Now())
	_, pl := propose(t, f, svc, "#1", "Fix export")
	assert.Equal(t, 0, startedCount(pl))
	require.NotNil(t, pl.AutoStart)
	assert.Equal(t, HeldChained, pl.AutoStart.Held)
}

// fullProject sets the project's running limit to limit and fills every
// slot; the returned func frees one.
func fullProject(t *testing.T, f *testFixture, limit int) func() {
	t.Helper()
	p, err := f.store.GetProject(f.project.ID)
	require.NoError(t, err)
	p.MaxRunningThreads = limit
	require.NoError(t, f.store.SaveProject(p))
	slot := f.threads.slot(p)
	slot.setLimit(limit)
	for range limit {
		require.NoError(t, slot.acquire(context.Background(), "busy", nil))
	}
	freed := 0
	t.Cleanup(func() {
		for ; freed < limit; freed++ {
			slot.release()
		}
	})
	return func() { freed++; slot.release() }
}

func cardOf(t *testing.T, f *testFixture) suggestionsPayload {
	t.Helper()
	events, err := f.store.ListThreadEvents(f.project.MainThreadID)
	require.NoError(t, err)
	var pl suggestionsPayload
	for _, e := range events {
		if e.Kind == db.EvSuggestions {
			require.NoError(t, json.Unmarshal([]byte(e.Payload), &pl))
		}
	}
	return pl
}

func TestAutoStartWaitsForASlotAndStartsWhenOneFrees(t *testing.T) {
	f, svc, asker := autoStartFixture(t, true, "coordinator")
	free := fullProject(t, f, 1)
	notifyFrom(t, f, svc, asker, time.Now())

	out, pl := propose(t, f, svc, "#1", "Fix export")
	assert.Equal(t, 0, startedCount(pl), "no free slot: never queued behind others")
	assert.Equal(t, HeldBusy, pl.AutoStart.Held, "it waits for a slot")
	assert.Contains(t, out, "wait for a free running slot")

	free()
	require.Eventually(t, func() bool { return startedCount(cardOf(t, f)) == 1 }, 5*time.Second, 20*time.Millisecond, "a freed slot starts it")
	pl = cardOf(t, f)
	assert.Equal(t, 1, pl.AutoStart.Started)
	assert.Empty(t, pl.AutoStart.Held, "nothing waits any more")
	th, err := f.store.GetThread(pl.Suggestions[0].ThreadID)
	require.NoError(t, err)
	assert.Equal(t, OriginAuto, th.Origin)
}

func TestAutoStartFillsWhatFitsAndKeepsTheRestWaiting(t *testing.T) {
	f, svc, asker := autoStartFixture(t, true, "coordinator")
	free := fullProject(t, f, 2)
	free() // one slot free
	notifyFrom(t, f, svc, asker, time.Now())

	// The tool result is the state right after the pass: once the first
	// thread's turn ends, its slot goes to the second.
	out, pl := propose(t, f, svc, "#1", "One", "Two")
	assert.NotEmpty(t, pl.Suggestions[0].ThreadID, "the first fills the free slot")
	assert.Contains(t, out, `"One"`)
	assert.Contains(t, out, "1 wait for a free running slot")
	require.Eventually(t, func() bool { return startedCount(cardOf(t, f)) == 2 }, 5*time.Second, 20*time.Millisecond, "the second starts when the first's turn frees the slot")
}

func TestAWaitingProposalTheUserDismissedOrAnInstructionSupersededIsNotStarted(t *testing.T) {
	f, svc, asker := autoStartFixture(t, true, "coordinator")
	free := fullProject(t, f, 1)
	notifyFrom(t, f, svc, asker, time.Now())
	propose(t, f, svc, "#1", "Gone", "Stale")
	events, err := f.store.ListThreadEvents(f.project.MainThreadID)
	require.NoError(t, err)
	card := events[len(events)-1]
	_, err = svc.Coordinator.DismissSuggestions(f.project.MainThreadID, card.ID, []int{0}, Source{})
	require.NoError(t, err)
	svc.Coordinator.SupersedeSuggestions(f.project.MainThreadID, "", Source{})

	free()
	require.Eventually(t, func() bool { return cardOf(t, f).AutoStart.Held == "" }, 5*time.Second, 20*time.Millisecond, "the wait ends: nothing is left to start")
	assert.Equal(t, 0, startedCount(cardOf(t, f)))
}

func TestTurningAutoStartOffEndsTheWait(t *testing.T) {
	f, svc, asker := autoStartFixture(t, true, "coordinator")
	fullProject(t, f, 1)
	notifyFrom(t, f, svc, asker, time.Now())
	propose(t, f, svc, "#1", "Fix export")

	p, err := f.store.GetProject(f.project.ID)
	require.NoError(t, err)
	p.AutoStartRequests = false
	require.NoError(t, f.store.SaveProject(p))
	svc.Coordinator.RetryAutoStarts(context.Background())
	pl := cardOf(t, f)
	assert.Equal(t, HeldOff, pl.AutoStart.Held, "left for the user, with the reason")
	assert.Equal(t, 0, startedCount(pl))
}

func TestAWaitingProposalThatCannotStartIsLeftForTheUser(t *testing.T) {
	f, svc, asker := autoStartFixture(t, true, "coordinator")
	free := fullProject(t, f, 1)
	notifyFrom(t, f, svc, asker, time.Now())
	run(t, f.repo, "git", "branch", "release")
	p, err := f.store.GetProject(f.project.ID)
	require.NoError(t, err)
	_, err = svc.Coordinator.proposeThreads(context.Background(), p, proposeInput{RequestedBy: "#1", Threads: []proposedThread{
		{Suggestion: Suggestion{Title: "On release", Task: "fix it on release", Base: "release"}},
	}})
	require.NoError(t, err)
	assert.Equal(t, HeldBusy, cardOf(t, f).AutoStart.Held)
	run(t, f.repo, "git", "branch", "-D", "release") // the base is gone before a slot frees

	free()
	require.Eventually(t, func() bool { return cardOf(t, f).AutoStart.Held == HeldFailed }, 5*time.Second, 20*time.Millisecond,
		"a start that fails is not retried forever: the card goes to the user")
	assert.Equal(t, 0, startedCount(cardOf(t, f)))
}

func TestNewThreadsTakeTheProjectThreadAutoAnswer(t *testing.T) {
	p := &db.Project{ThreadAutoAnswer: "now"}
	th := &db.Thread{}
	pinThreadDefaults(p, th)
	assert.Equal(t, "now", th.AutoAnswer)

	th = &db.Thread{}
	pinThreadDefaults(&db.Project{}, th)
	assert.Empty(t, th.AutoAnswer, "empty keeps the kind's default")
}

func TestCoordinatorSettingsSayWhenAutoStartIsOn(t *testing.T) {
	off := coordinatorCurrentSettings(&db.Project{Name: "P"})
	assert.NotContains(t, off, "Auto-start")
	on := coordinatorCurrentSettings(&db.Project{Name: "P", AutoStartRequests: true})
	assert.Contains(t, on, "Auto-start of thread requests: on.")
	assert.Contains(t, on, "requested_by")
}
