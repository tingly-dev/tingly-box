package db

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// recordChanges counts the binding writes and lists the projects of the
// schedule writes the store reports.
func recordChanges(s *Store) (bindings *int, schedules *[]string) {
	bindings, schedules = new(int), &[]string{}
	s.OnChange(ChangeHooks{
		Bindings:  func() { *bindings++ },
		Schedules: func(projectID string) { *schedules = append(*schedules, projectID) },
	})
	return bindings, schedules
}

// Every write to a binding is reported, so the event stream can tell the
// pages instead of them polling; a write that changes nothing is not.
func TestStoreReportsEveryBindingWrite(t *testing.T) {
	s := newStore(t)
	_, aMain := newProject(t, s, "A")
	_, bMain := newProject(t, s, "B")
	folder, err := s.OpenFolder(t.TempDir(), "")
	require.NoError(t, err)
	n, _ := recordChanges(s)

	step := func(name string, write func() error, want int) {
		t.Helper()
		before := *n
		require.NoError(t, write(), name)
		assert.Equal(t, want, *n-before, name)
	}
	b := &ChannelBinding{Platform: "telegram", ChatID: "42", ThreadID: aMain.ID}
	step("bind", func() error { return s.UpsertChannelBinding(b) }, 1)
	step("new thread", func() error { return s.SetChannelBindingNewThread(b.ID, true) }, 1)
	step("verbose", func() error { return s.SetChannelBindingVerbose(b.ID, true) }, 1)
	step("move", func() error { _, err := s.MoveChannelBindings(aMain.ID, bMain.ID); return err }, 1)
	step("move nothing", func() error { _, err := s.MoveChannelBindings(aMain.ID, bMain.ID); return err }, 0)
	step("to a folder", func() error { return s.SetChannelBindingFolder("telegram", "42", "", folder.Path, "") }, 1)
	step("unbind", func() error { return s.DeleteChannelBinding(b.ID) }, 1)

	c := &ChannelBinding{Platform: "telegram", ChatID: "43", ThreadID: bMain.ID}
	require.NoError(t, s.UpsertChannelBinding(c))
	step("unbind a project", func() error { _, err := s.DeleteProjectChannelBindings(bMain.ProjectID); return err }, 1)
	step("unbind a project with none", func() error { _, err := s.DeleteProjectChannelBindings(bMain.ProjectID); return err }, 0)

	d := &ChannelBinding{Platform: "telegram", ChatID: "44", ThreadID: aMain.ID}
	require.NoError(t, s.UpsertChannelBinding(d))
	step("delete the bound thread", func() error { return s.DeleteThreadCascade(aMain.ID) }, 1)
	step("delete a thread nobody binds", func() error { return s.DeleteThreadCascade(bMain.ID) }, 0)
}

// Every schedule write is reported with its project, the scheduler's lease
// and outcome included (they only know the schedule's id).
func TestStoreReportsEveryScheduleWriteWithItsProject(t *testing.T) {
	s := newScheduleStore(t)
	p := scheduleProject(t, s, "P")
	_, got := recordChanges(s)
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	past := now.Add(-time.Minute)

	sc := &Schedule{ProjectID: p.ID, Prompt: "hi", Cron: "* * * * *", Timezone: "UTC", Enabled: true, NextRunAt: &past}
	require.NoError(t, s.CreateSchedule(sc, 0))
	limited := &Schedule{ProjectID: p.ID, Prompt: "two", Cron: "* * * * *", Timezone: "UTC"}
	require.NoError(t, s.CreateSchedule(limited, 5))
	require.ErrorIs(t, s.CreateSchedule(&Schedule{ProjectID: p.ID, Cron: "* * * * *", Timezone: "UTC"}, 2), ErrScheduleLimit)
	sc.Prompt = "edited"
	require.NoError(t, s.UpdateSchedule(sc, 1))
	require.ErrorIs(t, s.UpdateSchedule(sc, 1), ErrVersionConflict)
	ok, err := s.ClaimSchedule(sc.ID, now, time.Minute)
	require.NoError(t, err)
	require.True(t, ok)
	ok, err = s.ClaimSchedule(sc.ID, now, time.Minute)
	require.NoError(t, err)
	require.False(t, ok, "held by the first claim")
	require.NoError(t, s.FinishSchedule(sc.ID, now, now.Add(time.Hour), sc.Cron, sc.Timezone, ScheduleOK, "", 0))
	require.NoError(t, s.DeleteSchedule(p.ID, limited.ID))

	// create, create (limited), update, claim, finish, delete; the refused
	// create, the stale update and the lost claim changed nothing.
	assert.Equal(t, []string{p.ID, p.ID, p.ID, p.ID, p.ID, p.ID}, *got)
}
