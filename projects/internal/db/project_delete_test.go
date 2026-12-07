package db

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestADeletedProjectIsHiddenAndItsRowsStay(t *testing.T) {
	s := newStore(t)
	p, main := newProject(t, s, "Gone")
	other, _ := newProject(t, s, "Kept")
	worker := &Thread{ProjectID: p.ID, ParentID: main.ID, Agent: AgentClaudeCode, Title: "W", Status: ThreadIdle}
	require.NoError(t, s.CreateThread(worker))
	next := time.Now().Add(-time.Minute)
	require.NoError(t, s.CreateSchedule(&Schedule{ProjectID: p.ID, Prompt: "x", Cron: "* * * * *", Timezone: "UTC", Enabled: true, NextRunAt: &next}, 10))

	now := time.Now()
	require.NoError(t, s.SetProjectDeleted(p.ID, &now))
	_, err := s.GetProject(p.ID)
	assert.ErrorIs(t, err, ErrNotFound)
	got, err := s.GetProjectAny(p.ID)
	require.NoError(t, err)
	assert.NotNil(t, got.DeletedAt)
	assert.NotNil(t, got.ArchivedAt, "deleting archives a project that was not archived")
	for _, archived := range []bool{false, true} {
		list, err := s.ListProjects("", archived)
		require.NoError(t, err)
		for _, q := range list {
			assert.NotEqual(t, p.ID, q.ID)
		}
	}
	deleted, err := s.ListDeletedProjects()
	require.NoError(t, err)
	require.Len(t, deleted, 1)
	assert.Equal(t, p.ID, deleted[0].ID)
	due, err := s.DueSchedules(time.Now(), time.Minute, 0)
	require.NoError(t, err)
	assert.Empty(t, due, "a deleted project's schedule never fires")
	wake, err := s.NextScheduleWake(time.Now(), time.Minute)
	require.NoError(t, err)
	assert.True(t, wake.IsZero(), "nor does the scheduler wake for it")
	_, err = s.GetThread(worker.ID)
	assert.NoError(t, err, "the rows stay")

	// Save cannot undelete; only SetProjectDeleted does.
	got.DeletedAt = nil
	require.NoError(t, s.SaveProject(got))
	again, err := s.GetProjectAny(p.ID)
	require.NoError(t, err)
	assert.NotNil(t, again.DeletedAt)
	require.NoError(t, s.SetProjectDeleted(p.ID, nil))
	back, err := s.GetProject(p.ID)
	require.NoError(t, err)
	assert.Nil(t, back.DeletedAt)
	assert.NotNil(t, back.ArchivedAt, "a restored project stays archived")

	assert.ErrorIs(t, s.SetProjectDeleted("no-such", &now), ErrNotFound)
	_, err = s.GetProject(other.ID)
	assert.NoError(t, err)
}

func TestDeleteProjectCascadeLeavesNoRowsBehind(t *testing.T) {
	s := newStore(t)
	p, main := newProject(t, s, "Gone")
	other, otherMain := newProject(t, s, "Kept")
	worker := &Thread{ProjectID: p.ID, ParentID: main.ID, Agent: AgentClaudeCode, Title: "W", Status: ThreadIdle}
	require.NoError(t, s.CreateThread(worker))
	require.NoError(t, s.db.Create(&CoordinatorSettingsDelivery{ThreadID: main.ID, SessionID: "s", Digest: "d"}).Error)
	require.NoError(t, s.db.Create(&CoordinatorSettingsDelivery{ThreadID: otherMain.ID, SessionID: "s", Digest: "d"}).Error)
	// A binding that names only a thread of the project (no target project).
	require.NoError(t, s.db.Create(&ChannelBinding{ID: newID(), Platform: "telegram", ChatID: "1", ThreadID: worker.ID}).Error)
	require.NoError(t, s.UpsertChannelBinding(&ChannelBinding{Platform: "telegram", ChatID: "2", ThreadID: otherMain.ID, TargetProjectID: other.ID}))

	require.NoError(t, s.DeleteProjectCascade(p.ID))

	var n int64
	require.NoError(t, s.db.Model(&CoordinatorSettingsDelivery{}).Where("thread_id IN ?", []string{main.ID, worker.ID}).Count(&n).Error)
	assert.Zero(t, n)
	require.NoError(t, s.db.Model(&ChannelBinding{}).Where("thread_id = ?", worker.ID).Count(&n).Error)
	assert.Zero(t, n)
	require.NoError(t, s.db.Model(&Thread{}).Where("project_id = ?", p.ID).Count(&n).Error)
	assert.Zero(t, n)
	// The other project keeps its own.
	require.NoError(t, s.db.Model(&CoordinatorSettingsDelivery{}).Where("thread_id = ?", otherMain.ID).Count(&n).Error)
	assert.EqualValues(t, 1, n)
	_, err := s.GetChannelBinding("telegram", "2")
	assert.NoError(t, err)
}

func TestThreadSessionIDsListsEveryKnownSession(t *testing.T) {
	s := newStore(t)
	_, main := newProject(t, s, "P")
	main.SessionID = "first"
	require.NoError(t, s.SaveThread(main))
	require.NoError(t, s.RotateThreadSession(main.ID, "first", "second", &ThreadEvent{}))
	ids, err := s.ThreadSessionIDs(main.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"first", "second"}, ids)
}
