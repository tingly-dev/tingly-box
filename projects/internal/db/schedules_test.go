package db

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newScheduleStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "projects.db"))
	require.NoError(t, err)
	t.Cleanup(func() { s.Close() })
	return s
}

func scheduleProject(t *testing.T, s *Store, name string) *Project {
	t.Helper()
	p := &Project{Name: name, GitHubAuto: []string{}}
	require.NoError(t, s.CreateProjectWithMain(p, &Thread{Origin: "user"}, ""))
	return p
}

func TestScheduleCRUDIsScopedToProject(t *testing.T) {
	s := newScheduleStore(t)
	a, b := scheduleProject(t, s, "A"), scheduleProject(t, s, "B")
	next := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	sa := &Schedule{ProjectID: a.ID, Prompt: "brief", Cron: "0 9 * * *", Timezone: "Asia/Shanghai", Enabled: true, NextRunAt: &next}
	require.NoError(t, s.CreateSchedule(sa, 0))
	require.NotEmpty(t, sa.ID)
	sb := &Schedule{ProjectID: b.ID, Prompt: "other", Cron: "0 10 * * *", Timezone: "UTC", Enabled: true}
	require.NoError(t, s.CreateSchedule(sb, 0))
	require.NoError(t, s.CreateSchedule(&Schedule{ProjectID: a.ID, Prompt: "second", Cron: "0 11 * * *", Timezone: "UTC", Enabled: false}, 0))

	list, err := s.ListSchedules(a.ID)
	require.NoError(t, err)
	require.Len(t, list, 2)
	n, err := s.CountSchedules(a.ID)
	require.NoError(t, err)
	assert.EqualValues(t, 2, n)

	got, err := s.GetSchedule(a.ID, sa.ID)
	require.NoError(t, err)
	assert.Equal(t, "brief", got.Prompt)
	assert.NotNil(t, got.NextRunAt)
	assert.Equal(t, next, got.NextRunAt.UTC())

	_, err = s.GetSchedule(b.ID, sa.ID)
	assert.ErrorIs(t, err, ErrNotFound, "a schedule is only reachable through its own project")

	got.Prompt = "edited"
	got.Enabled = false
	require.NoError(t, s.UpdateSchedule(got, got.Version))
	got, err = s.GetSchedule(a.ID, sa.ID)
	require.NoError(t, err)
	assert.Equal(t, "edited", got.Prompt)
	assert.False(t, got.Enabled)
	assert.Equal(t, 2, got.Version, "an edit advances the version")

	// A caller holding the previous version cannot overwrite the newer edit.
	stale := *got
	stale.Version = 1
	stale.Prompt = "stale"
	assert.ErrorIs(t, s.UpdateSchedule(&stale, 1), ErrVersionConflict)
	got, err = s.GetSchedule(a.ID, sa.ID)
	require.NoError(t, err)
	assert.Equal(t, "edited", got.Prompt)

	require.NoError(t, s.DeleteSchedule(a.ID, sa.ID))
	_, err = s.GetSchedule(a.ID, sa.ID)
	assert.ErrorIs(t, err, ErrNotFound)
	assert.ErrorIs(t, s.DeleteSchedule(a.ID, sa.ID), ErrNotFound)
}

func TestDueSchedulesAndClaim(t *testing.T) {
	const lease = 15 * time.Minute
	s := newScheduleStore(t)
	p := scheduleProject(t, s, "P")
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	past := now.Add(-time.Minute)
	future := now.Add(time.Minute)
	due := &Schedule{ProjectID: p.ID, Prompt: "due", Cron: "* * * * *", Timezone: "UTC", Enabled: true, NextRunAt: &past}
	off := &Schedule{ProjectID: p.ID, Prompt: "off", Cron: "* * * * *", Timezone: "UTC", Enabled: false, NextRunAt: &past}
	later := &Schedule{ProjectID: p.ID, Prompt: "later", Cron: "* * * * *", Timezone: "UTC", Enabled: true, NextRunAt: &future}
	for _, sc := range []*Schedule{due, off, later} {
		require.NoError(t, s.CreateSchedule(sc, 0))
	}

	list, err := s.DueSchedules(now, lease, 10)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, due.ID, list[0].ID)

	ok, err := s.ClaimSchedule(due.ID, now, lease)
	require.NoError(t, err)
	assert.True(t, ok)
	ok, err = s.ClaimSchedule(due.ID, now, lease)
	require.NoError(t, err)
	assert.False(t, ok, "a live claim holds the entry")

	list, err = s.DueSchedules(now, lease, 10)
	require.NoError(t, err)
	assert.Empty(t, list, "a claimed entry is not due for another instance")

	// The lease is stale: another tick may claim it again.
	ok, err = s.ClaimSchedule(due.ID, now.Add(lease+time.Second), lease)
	require.NoError(t, err)
	assert.True(t, ok)

	next := now.Add(time.Hour)
	require.NoError(t, s.FinishSchedule(due.ID, now, next, due.Cron, due.Timezone, ScheduleOK, "", 2))
	got, err := s.GetSchedule(p.ID, due.ID)
	require.NoError(t, err)
	require.NotNil(t, got.LastRunAt)
	assert.Equal(t, now, got.LastRunAt.UTC())
	assert.Equal(t, ScheduleOK, got.LastStatus)
	assert.Equal(t, 2, got.LastSkipped)
	require.NotNil(t, got.NextRunAt)
	assert.Equal(t, next, got.NextRunAt.UTC())
	assert.Nil(t, got.RunningAt)
}

func TestCreateScheduleLimitIsEnforcedInOneTransaction(t *testing.T) {
	s := newScheduleStore(t)
	p := scheduleProject(t, s, "P")
	require.NoError(t, s.CreateSchedule(&Schedule{ProjectID: p.ID, Prompt: "a", Cron: "0 9 * * *", Timezone: "UTC", Enabled: true}, 1))
	err := s.CreateSchedule(&Schedule{ProjectID: p.ID, Prompt: "b", Cron: "0 9 * * *", Timezone: "UTC", Enabled: true}, 1)
	assert.ErrorIs(t, err, ErrScheduleLimit)
	n, err := s.CountSchedules(p.ID)
	require.NoError(t, err)
	assert.EqualValues(t, 1, n)
}

// An edit made while a run is in flight computed its own next run; finishing
// that run with the old expression must not overwrite it.
func TestFinishScheduleDoesNotOverwriteAnEditDuringTheRun(t *testing.T) {
	const lease = 15 * time.Minute
	s := newScheduleStore(t)
	p := scheduleProject(t, s, "P")
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	first := now.Add(-time.Minute)
	sc := &Schedule{ProjectID: p.ID, Prompt: "x", Cron: "0 9 * * *", Timezone: "UTC", Enabled: true, NextRunAt: &first}
	require.NoError(t, s.CreateSchedule(sc, 0))
	ok, err := s.ClaimSchedule(sc.ID, now, lease)
	require.NoError(t, err)
	require.True(t, ok)

	editedNext := now.Add(3 * time.Hour)
	loaded, err := s.GetSchedule(p.ID, sc.ID)
	require.NoError(t, err)
	loaded.Cron = "0 10 * * *"
	loaded.NextRunAt = &editedNext
	require.NoError(t, s.UpdateSchedule(loaded, loaded.Version))

	// The scheduler finishes with its snapshot of the old expression.
	staleNext := now.Add(time.Hour)
	require.NoError(t, s.FinishSchedule(sc.ID, now, staleNext, "0 9 * * *", "UTC", ScheduleOK, "", 0))
	got, err := s.GetSchedule(p.ID, sc.ID)
	require.NoError(t, err)
	assert.Equal(t, ScheduleOK, got.LastStatus)
	assert.Nil(t, got.RunningAt)
	require.NotNil(t, got.NextRunAt)
	assert.Equal(t, editedNext, got.NextRunAt.UTC(), "the edit's next run survives the in-flight finish")
	assert.Equal(t, "0 10 * * *", got.Cron)
}

func TestDeleteProjectCascadeRemovesSchedules(t *testing.T) {
	s := newScheduleStore(t)
	p := scheduleProject(t, s, "P")
	require.NoError(t, s.CreateSchedule(&Schedule{ProjectID: p.ID, Prompt: "x", Cron: "0 9 * * *", Timezone: "UTC", Enabled: true}, 0))
	require.NoError(t, s.DeleteProjectCascade(p.ID))
	list, err := s.ListSchedules(p.ID)
	require.NoError(t, err)
	assert.Empty(t, list)
}

func TestNextScheduleWake(t *testing.T) {
	const lease = 15 * time.Minute
	s := newScheduleStore(t)
	p := scheduleProject(t, s, "P")
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

	next, err := s.NextScheduleWake(now, lease)
	require.NoError(t, err)
	assert.True(t, next.IsZero(), "nothing scheduled")

	near, far := now.Add(time.Minute), now.Add(time.Hour)
	off := &Schedule{ProjectID: p.ID, Prompt: "off", Cron: "* * * * *", Timezone: "UTC", Enabled: false, NextRunAt: &far}
	due := &Schedule{ProjectID: p.ID, Prompt: "due", Cron: "* * * * *", Timezone: "UTC", Enabled: true, NextRunAt: &near}
	require.NoError(t, s.CreateSchedule(off, 0))
	require.NoError(t, s.CreateSchedule(due, 0))

	next, err = s.NextScheduleWake(now, lease)
	require.NoError(t, err)
	assert.Equal(t, near, next, "a disabled entry does not wake the loop")

	// A live lease belongs to another instance; the loop does not spin on it.
	claimed := now.Add(-time.Minute)
	due.NextRunAt = &claimed
	require.NoError(t, s.UpdateSchedule(due, due.Version))
	ok, err := s.ClaimSchedule(due.ID, now, lease)
	require.NoError(t, err)
	require.True(t, ok)
	next, err = s.NextScheduleWake(now, lease)
	require.NoError(t, err)
	assert.True(t, next.IsZero())
}
