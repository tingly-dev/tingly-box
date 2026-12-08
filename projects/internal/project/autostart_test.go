package project

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// autoStartFixture is a project with auto-start set to perDay and one
// worker thread (#1) that can ask for more, with the given origin.
func autoStartFixture(t *testing.T, perDay int, origin string) (*testFixture, *Service, *db.Thread) {
	t.Helper()
	f, svc := newServiceFixture(t, testHost{}, idleScript, nil)
	p, err := f.store.GetProject(f.project.ID)
	require.NoError(t, err)
	p.AutoStartPerDay = perDay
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
		Payload: jsonString(map[string]any{"thread_id": th.ID, "title": th.Title, "kind": ReportNotify, "status": th.Status})}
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
	f, svc, asker := autoStartFixture(t, 0, "coordinator")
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
	f, svc, asker := autoStartFixture(t, 3, "coordinator")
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
	f, svc, asker := autoStartFixture(t, 3, "coordinator")
	notifyFrom(t, f, svc, asker, time.Now())

	// The coordinator's own plan never auto-starts.
	_, pl := propose(t, f, svc, "", "Own idea")
	assert.Equal(t, 0, startedCount(pl))
	assert.Nil(t, pl.AutoStart)
}

func TestAutoStartNeedsARecentNotifyFromThatThread(t *testing.T) {
	f, svc, asker := autoStartFixture(t, 3, "coordinator")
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
	f, svc, asker := autoStartFixture(t, 3, OriginAuto)
	notifyFrom(t, f, svc, asker, time.Now())
	_, pl := propose(t, f, svc, "#1", "Fix export")
	assert.Equal(t, 0, startedCount(pl))
	require.NotNil(t, pl.AutoStart)
	assert.Equal(t, HeldChained, pl.AutoStart.Held)
}

func TestAutoStartKeepsToTheDailyLimit(t *testing.T) {
	f, svc, asker := autoStartFixture(t, 1, "coordinator")
	notifyFrom(t, f, svc, asker, time.Now())
	_, pl := propose(t, f, svc, "#1", "One", "Two")
	assert.Equal(t, 1, startedCount(pl))
	assert.NotEmpty(t, pl.Suggestions[0].ThreadID, "the first one starts")
	assert.Equal(t, HeldLimit, pl.AutoStart.Held)

	_, pl = propose(t, f, svc, "#1", "Three")
	assert.Equal(t, 0, startedCount(pl), "the day's one is used")
	assert.Equal(t, HeldLimit, pl.AutoStart.Held)
}

func TestAutoStartWaitsForAFreeSlot(t *testing.T) {
	f, svc, asker := autoStartFixture(t, 5, "coordinator")
	p, err := f.store.GetProject(f.project.ID)
	require.NoError(t, err)
	p.MaxRunningThreads = 1
	require.NoError(t, f.store.SaveProject(p))
	slot := f.threads.slot(p)
	slot.setLimit(1)
	require.NoError(t, slot.acquire(context.Background(), "busy", nil))
	t.Cleanup(slot.release)
	notifyFrom(t, f, svc, asker, time.Now())

	_, pl := propose(t, f, svc, "#1", "Fix export")
	assert.Equal(t, 0, startedCount(pl), "no free slot: never queued behind others")
	assert.Equal(t, HeldBusy, pl.AutoStart.Held)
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
	on := coordinatorCurrentSettings(&db.Project{Name: "P", AutoStartPerDay: 3})
	assert.Contains(t, on, "Auto-start of thread requests: on, up to 3 a day")
	assert.Contains(t, on, "requested_by")
}
