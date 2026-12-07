package project

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

type fakeScheduleRunner struct {
	calls   []*db.Schedule
	results map[string]ScheduleResult
}

func (f *fakeScheduleRunner) RunSchedule(sc *db.Schedule) ScheduleResult {
	f.calls = append(f.calls, sc)
	if r, ok := f.results[sc.ID]; ok {
		return r
	}
	return ScheduleResult{Status: db.ScheduleOK}
}

func newScheduleFixture(t *testing.T, now time.Time) (*db.Store, *db.Project, *Scheduler, *fakeScheduleRunner) {
	t.Helper()
	store, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { store.Close() })
	p := mkProject(t, store, &db.Project{Name: "P"})
	runner := &fakeScheduleRunner{}
	sched := NewScheduler(store, runner)
	sched.Now = func() time.Time { return now }
	return store, p, sched, runner
}

func addSchedule(t *testing.T, store *db.Store, p *db.Project, next time.Time, enabled bool) *db.Schedule {
	t.Helper()
	sc := &db.Schedule{ProjectID: p.ID, Prompt: "brief me", Cron: "0 * * * *", Timezone: "UTC", Enabled: enabled, NextRunAt: &next}
	require.NoError(t, store.CreateSchedule(sc, 0))
	return sc
}

func TestSchedulerFiresDueAndAdvances(t *testing.T) {
	now := time.Date(2026, 1, 1, 3, 30, 0, 0, time.UTC)
	store, p, sched, runner := newScheduleFixture(t, now)
	sc := addSchedule(t, store, p, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), true)

	sched.Tick(context.Background())
	require.Len(t, runner.calls, 1)
	assert.Equal(t, sc.ID, runner.calls[0].ID)

	got, err := store.GetSchedule(p.ID, sc.ID)
	require.NoError(t, err)
	assert.Equal(t, db.ScheduleOK, got.LastStatus)
	require.NotNil(t, got.LastRunAt)
	assert.Equal(t, now, got.LastRunAt.UTC())
	require.NotNil(t, got.NextRunAt)
	assert.Equal(t, time.Date(2026, 1, 1, 4, 0, 0, 0, time.UTC), got.NextRunAt.UTC())
	assert.Equal(t, 3, got.LastSkipped, "01:00, 02:00 and 03:00 were collapsed into this catch-up")
	assert.Nil(t, got.RunningAt, "the lease is released")

	// The advanced next run is in the future: a second tick fires nothing.
	sched.Tick(context.Background())
	assert.Len(t, runner.calls, 1)
}

func TestSchedulerSkipsDisabled(t *testing.T) {
	now := time.Date(2026, 1, 1, 3, 30, 0, 0, time.UTC)
	store, p, sched, runner := newScheduleFixture(t, now)
	addSchedule(t, store, p, now.Add(-time.Hour), false)
	sched.Tick(context.Background())
	assert.Empty(t, runner.calls)
}

func TestSchedulerRunsDueEntriesInOrderSerially(t *testing.T) {
	now := time.Date(2026, 1, 1, 3, 30, 0, 0, time.UTC)
	store, p, sched, runner := newScheduleFixture(t, now)
	first := addSchedule(t, store, p, now.Add(-2*time.Hour), true)
	first.Cron = "*/5 * * * *"
	require.NoError(t, store.UpdateSchedule(first, first.Version))
	second := addSchedule(t, store, p, now.Add(-time.Hour), true)

	// One tick runs the earlier due entry first and does not overlap them.
	sched.Tick(context.Background())
	require.Len(t, runner.calls, 2)
	assert.Equal(t, first.ID, runner.calls[0].ID)
	assert.Equal(t, second.ID, runner.calls[1].ID)
}

func TestSchedulerRecordsFailure(t *testing.T) {
	now := time.Date(2026, 1, 1, 3, 30, 0, 0, time.UTC)
	store, p, sched, runner := newScheduleFixture(t, now)
	sc := addSchedule(t, store, p, now.Add(-time.Hour), true)
	runner.results = map[string]ScheduleResult{
		sc.ID: {Status: db.ScheduleFailed, Error: "coordinator is unavailable"},
	}

	sched.Tick(context.Background())
	got, err := store.GetSchedule(p.ID, sc.ID)
	require.NoError(t, err)
	assert.Equal(t, db.ScheduleFailed, got.LastStatus)
	assert.Equal(t, "coordinator is unavailable", got.LastError)
}

func TestSchedulerCannotFireOneEntryTwice(t *testing.T) {
	now := time.Date(2026, 1, 1, 3, 30, 0, 0, time.UTC)
	store, p, sched, runner := newScheduleFixture(t, now)
	sc := addSchedule(t, store, p, now.Add(-time.Hour), true)

	// Another instance holds the lease.
	ok, err := store.ClaimSchedule(sc.ID, now, time.Minute)
	require.NoError(t, err)
	require.True(t, ok)

	sched.Tick(context.Background())
	assert.Empty(t, runner.calls, "a live lease belongs to another instance")
}

func TestRunSchedulePostsToCoordinator(t *testing.T) {
	store, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { store.Close() })
	p := mkProject(t, store, &db.Project{Name: "P"})
	svc := NewService(store, Layout{Root: t.TempDir()}, Agents{}, testHost{})
	// No session: a wake cannot run a turn, so both prompts stay queued and the
	// queue is what we can observe.
	svc.Coordinator.sessions = nil
	sc := &db.Schedule{ID: "s1", ProjectID: p.ID, Prompt: "daily brief", Cron: "0 9 * * *", Timezone: "UTC", Enabled: true}

	result := svc.RunSchedule(sc)
	assert.Equal(t, db.ScheduleOK, result.Status)

	// The prompt reached the conversation as a user message from the schedule,
	// and is queued for the coordinator even while no turn runs yet.
	events, err := store.ListThreadEvents(p.MainThreadID)
	require.NoError(t, err)
	require.Len(t, events, 1)
	assert.Equal(t, db.EvUser, events[0].Kind)
	assert.Equal(t, "daily brief", events[0].Content)
	assert.Equal(t, db.SourceSchedule, events[0].Source)
	assert.Equal(t, "s1", events[0].SourceRef)
	pending, err := store.PendingWorkerInputs(p.MainThreadID)
	require.NoError(t, err)
	assert.Equal(t, 1, pending)

	// Busy is the queueing case: the message still goes in behind the turn.
	occupyCoordinator(svc, p.MainThreadID)
	defer freeCoordinator(svc, p.MainThreadID)
	result = svc.RunSchedule(sc)
	assert.Equal(t, db.ScheduleOK, result.Status)
	pending, err = store.PendingWorkerInputs(p.MainThreadID)
	require.NoError(t, err)
	assert.Equal(t, 2, pending, "a busy coordinator queues the scheduled prompt")
}

func TestRunScheduleSkipsPausedArchivedAndFolders(t *testing.T) {
	store, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { store.Close() })
	svc := NewService(store, Layout{Root: t.TempDir()}, Agents{}, testHost{})

	paused := mkProject(t, store, &db.Project{Name: "Paused", Paused: true})
	res := svc.RunSchedule(&db.Schedule{ID: "s1", ProjectID: paused.ID, Prompt: "x"})
	assert.Equal(t, db.ScheduleSkipped, res.Status)
	assert.Contains(t, res.Error, "paused")

	archived := mkProject(t, store, &db.Project{Name: "Archived"})
	now := time.Now()
	archived.ArchivedAt = &now
	require.NoError(t, store.SaveProject(archived))
	res = svc.RunSchedule(&db.Schedule{ID: "s2", ProjectID: archived.ID, Prompt: "x"})
	assert.Equal(t, db.ScheduleSkipped, res.Status)
	assert.Contains(t, res.Error, "archived")

	folder, err := store.OpenFolder(t.TempDir(), "")
	require.NoError(t, err)
	res = svc.RunSchedule(&db.Schedule{ID: "s3", ProjectID: folder.ID, Prompt: "x"})
	assert.Equal(t, db.ScheduleSkipped, res.Status)
	assert.Contains(t, res.Error, "folder")
}

func TestSchedulerSleepsUntilTheNextRunWithACap(t *testing.T) {
	now := time.Date(2026, 1, 1, 3, 30, 0, 0, time.UTC)
	assert.LessOrEqual(t, MaxScheduleSleep, time.Minute, "the idle cap stays a minute")
	store, p, sched, _ := newScheduleFixture(t, now)
	assert.Equal(t, MaxScheduleSleep, sched.sleepFor(now), "nothing scheduled: wake at the cap")

	// An entry added elsewhere while the loop sleeps is noticed on the next
	// wake, which the cap bounds; the recomputed wait is its own next run.
	addSchedule(t, store, p, now.Add(10*time.Second), true)
	assert.Equal(t, 10*time.Second, sched.sleepFor(now))

	// Far future stays at the cap, so a new entry is still found within it.
	all, err := store.ListSchedules(p.ID)
	require.NoError(t, err)
	sc := all[0]
	far := now.Add(5 * time.Minute)
	sc.NextRunAt = &far
	require.NoError(t, store.UpdateSchedule(&sc, sc.Version))
	assert.Equal(t, MaxScheduleSleep, sched.sleepFor(now))

	// A fire already due waits only a moment (the lease was lost or a race).
	loaded, err := store.GetSchedule(p.ID, sc.ID)
	require.NoError(t, err)
	sc = *loaded
	past := now.Add(-time.Second)
	sc.NextRunAt = &past
	require.NoError(t, store.UpdateSchedule(&sc, sc.Version))
	assert.Equal(t, scheduleDueRetry, sched.sleepFor(now))
}

func TestSchedulerDoesNotFireEarlyOrMissTheNext(t *testing.T) {
	now := time.Date(2026, 1, 1, 3, 30, 0, 0, time.UTC)
	store, p, sched, runner := newScheduleFixture(t, now)
	next := time.Date(2026, 1, 1, 3, 45, 0, 0, time.UTC)
	addSchedule(t, store, p, next, true)

	sched.Now = func() time.Time { return next.Add(-time.Second) }
	sched.Tick(context.Background())
	assert.Empty(t, runner.calls, "a second early is too early")

	sched.Now = func() time.Time { return next }
	sched.Tick(context.Background())
	require.Len(t, runner.calls, 1, "the due minute fires")

	// The hourly entry's next occurrence is fired too, not skipped.
	sched.Now = func() time.Time { return time.Date(2026, 1, 1, 4, 0, 1, 0, time.UTC) }
	sched.Tick(context.Background())
	require.Len(t, runner.calls, 2)
}

func TestSchedulerRunNowKeepsTheNextRun(t *testing.T) {
	now := time.Date(2026, 1, 1, 3, 30, 0, 0, time.UTC)
	store, p, sched, runner := newScheduleFixture(t, now)
	next := time.Date(2026, 1, 1, 4, 0, 0, 0, time.UTC)
	sc := addSchedule(t, store, p, next, true)
	runner.results = map[string]ScheduleResult{sc.ID: {Status: db.ScheduleFailed, Error: "boom"}}

	got, err := sched.RunNow(p.ID, sc.ID)
	require.NoError(t, err)
	require.Len(t, runner.calls, 1)
	assert.Equal(t, db.ScheduleFailed, got.LastStatus, "the result is recorded as a scheduled run's is")
	assert.Equal(t, "boom", got.LastError)
	assert.Equal(t, now, got.LastRunAt.UTC())
	assert.Equal(t, next, got.NextRunAt.UTC())
	assert.True(t, got.Enabled)
	assert.Equal(t, sc.Version, got.Version)
	assert.Nil(t, got.RunningAt, "the lease is released")

	// Another project's id does not reach it.
	other := mkProject(t, store, &db.Project{Name: "Q"})
	_, err = sched.RunNow(other.ID, sc.ID)
	assert.ErrorIs(t, err, db.ErrNotFound)
}

// An entry due at the moment it is run now is fired as that occurrence: the
// scheduler does not send it again right after.
func TestSchedulerRunNowOfADueEntryIsThatOccurrence(t *testing.T) {
	now := time.Date(2026, 1, 1, 3, 30, 0, 0, time.UTC)
	store, p, sched, runner := newScheduleFixture(t, now)
	sc := addSchedule(t, store, p, time.Date(2026, 1, 1, 3, 0, 0, 0, time.UTC), true)

	got, err := sched.RunNow(p.ID, sc.ID)
	require.NoError(t, err)
	assert.Equal(t, time.Date(2026, 1, 1, 4, 0, 0, 0, time.UTC), got.NextRunAt.UTC())
	sched.Tick(context.Background())
	assert.Len(t, runner.calls, 1)
}

func TestSchedulerRunNowRefusedWhileRunning(t *testing.T) {
	now := time.Date(2026, 1, 1, 3, 30, 0, 0, time.UTC)
	store, p, sched, runner := newScheduleFixture(t, now)
	sc := addSchedule(t, store, p, now.Add(-time.Minute), true)
	ok, err := store.ClaimSchedule(sc.ID, now, time.Minute)
	require.NoError(t, err)
	require.True(t, ok)

	_, err = sched.RunNow(p.ID, sc.ID)
	assert.ErrorIs(t, err, ErrScheduleRunning)
	assert.Empty(t, runner.calls)
}
