package project

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/utils"
)

func scheduleDB(t *testing.T, f *toolsFixture) []db.Schedule {
	t.Helper()
	all, err := f.store.ListSchedules(f.p.ID)
	require.NoError(t, err)
	return all
}

func TestScheduleToolCreateListAndToggle(t *testing.T) {
	f := newToolsFixture(t)
	cs, _ := f.client(t, f.p.MainThreadID)

	out, isErr := callTool(t, cs, "schedule_create", map[string]any{
		"prompt": "Summarize what shipped yesterday.", "cron": "0 9 * * 1-5", "timezone": "Asia/Shanghai",
	})
	require.False(t, isErr, out)
	assert.Contains(t, out, "created schedule")
	assert.Contains(t, out, "next run")
	assert.Contains(t, out, "Asia/Shanghai")

	all := scheduleDB(t, f)
	require.Len(t, all, 1)
	sc := all[0]
	assert.Equal(t, "0 9 * * 1-5", sc.Cron)
	assert.Equal(t, "Asia/Shanghai", sc.Timezone)
	assert.True(t, sc.Enabled)
	assert.Equal(t, 1, sc.Version)
	require.NotNil(t, sc.NextRunAt)
	assert.Contains(t, sc.CreatedBy, "coordinator session", "audit names the source conversation")

	out, isErr = callTool(t, cs, "schedule_list", map[string]any{})
	require.False(t, isErr, out)
	assert.Contains(t, out, utils.Short(sc.ID))
	assert.Contains(t, out, `cron="0 9 * * 1-5"`)
	assert.Contains(t, out, "timezone=Asia/Shanghai")
	assert.Contains(t, out, "enabled")
	assert.Contains(t, out, "next=")
	assert.Contains(t, out, "version=1")
	assert.Contains(t, out, "Summarize what shipped yesterday.")

	out, isErr = callTool(t, cs, "schedule_update", map[string]any{"id": utils.Short(sc.ID), "version": 1, "enabled": false})
	require.False(t, isErr, out)
	assert.Contains(t, out, "version 2")
	assert.Contains(t, out, "paused")

	all = scheduleDB(t, f)
	require.Len(t, all, 1)
	assert.False(t, all[0].Enabled)
	assert.Equal(t, 2, all[0].Version)
	assert.Contains(t, all[0].UpdatedBy, "coordinator session")

	// A stale version is refused instead of overwriting the newer edit.
	out, isErr = callTool(t, cs, "schedule_update", map[string]any{"id": sc.ID, "version": 1, "prompt": "stale"})
	assert.True(t, isErr)
	assert.Contains(t, out, "changed since version 1")
	assert.Equal(t, "Summarize what shipped yesterday.", scheduleDB(t, f)[0].Prompt)
}

func TestScheduleToolRejectsBadInput(t *testing.T) {
	f := newToolsFixture(t)
	cs, _ := f.client(t, f.p.MainThreadID)

	for _, tc := range []struct {
		name string
		args map[string]any
		want string
	}{
		{"missing timezone", map[string]any{"prompt": "x", "cron": "0 9 * * *"}, "timezone"},
		{"empty timezone", map[string]any{"prompt": "x", "cron": "0 9 * * *", "timezone": " "}, "timezone"},
		{"bad zone", map[string]any{"prompt": "x", "cron": "0 9 * * *", "timezone": "Mars/Olympus"}, "timezone"},
		{"bad cron", map[string]any{"prompt": "x", "cron": "not a cron", "timezone": "UTC"}, "cron"},
		{"empty prompt", map[string]any{"prompt": "  ", "cron": "0 9 * * *", "timezone": "UTC"}, "prompt"},
		{"long prompt", map[string]any{"prompt": strings.Repeat("x", MaxSchedulePrompt+1), "cron": "0 9 * * *", "timezone": "UTC"}, "too long"},
	} {
		out, isErr := callTool(t, cs, "schedule_create", tc.args)
		assert.True(t, isErr, tc.name)
		assert.Contains(t, strings.ToLower(out), strings.ToLower(tc.want), tc.name)
	}
	assert.Empty(t, scheduleDB(t, f))
}

func TestScheduleToolCountLimit(t *testing.T) {
	f := newToolsFixture(t)
	for i := 0; i < MaxSchedulesPerProject; i++ {
		require.NoError(t, f.store.CreateSchedule(&db.Schedule{
			ProjectID: f.p.ID, Prompt: "p", Cron: "0 9 * * *", Timezone: "UTC", Enabled: true,
		}, 0))
	}
	cs, _ := f.client(t, f.p.MainThreadID)
	out, isErr := callTool(t, cs, "schedule_create", map[string]any{"prompt": "x", "cron": "0 9 * * *", "timezone": "UTC"})
	assert.True(t, isErr)
	assert.Contains(t, out, "limit")
}

func TestScheduleWritePermissionFromIM(t *testing.T) {
	f := newToolsFixture(t)
	create := map[string]any{"prompt": "daily brief", "cron": "0 9 * * *", "timezone": "UTC"}

	// A group whose sender role cannot be determined fails closed.
	unknown, _ := connectToolsFrom(t, f.svc, f.p.MainThreadID, true, ToolOrigin{
		Kind: db.SourceIM, Platform: "telegram", ChatID: "group-1", Group: true, Role: db.SourceRoleUnknown, EventID: "evt-unknown",
	})
	out, isErr := callTool(t, unknown, "schedule_create", create)
	assert.True(t, isErr)
	assert.Contains(t, out, "privileged")
	assert.Empty(t, scheduleDB(t, f))

	// A plain member cannot write either.
	member, _ := connectToolsFrom(t, f.svc, f.p.MainThreadID, true, ToolOrigin{
		Kind: db.SourceIM, Platform: "telegram", ChatID: "group-1", Group: true, Role: db.SourceRoleMember,
	})
	out, isErr = callTool(t, member, "schedule_create", create)
	assert.True(t, isErr)
	assert.Contains(t, out, "privileged")
	assert.Empty(t, scheduleDB(t, f))

	// A direct chat is the paired owner; no group check applies.
	direct, _ := connectToolsFrom(t, f.svc, f.p.MainThreadID, true, ToolOrigin{
		Kind: db.SourceIM, Platform: "telegram", ChatID: "dm-1", Role: db.SourceRoleMember,
	})
	_, isErr = callTool(t, direct, "schedule_create", map[string]any{"prompt": "direct", "cron": "0 9 * * *", "timezone": "UTC"})
	assert.False(t, isErr)

	// A privileged operator may create and update; the audit names the chat.
	priv, _ := connectToolsFrom(t, f.svc, f.p.MainThreadID, true, ToolOrigin{
		Kind: db.SourceIM, Platform: "telegram", ChatID: "group-1", Group: true, Role: db.SourceRolePrivileged,
		Actor: "Ann (u-1)", EventID: "evt-1", SessionID: "sess-1",
	})
	out, isErr = callTool(t, priv, "schedule_create", map[string]any{"prompt": "from group", "cron": "0 9 * * *", "timezone": "UTC"})
	require.False(t, isErr, out)
	all := scheduleDB(t, f)
	require.Len(t, all, 2)
	var directRow, groupRow *db.Schedule
	for i := range all {
		switch all[i].Prompt {
		case "direct":
			directRow = &all[i]
		case "from group":
			groupRow = &all[i]
		}
	}
	require.NotNil(t, directRow)
	require.NotNil(t, groupRow)
	assert.Contains(t, groupRow.CreatedBy, "im:telegram/group-1")
	assert.Contains(t, groupRow.CreatedBy, "actor:Ann (u-1)")

	// Updates use the same rule.
	out, isErr = callTool(t, member, "schedule_update", map[string]any{"id": directRow.ID, "version": directRow.Version, "enabled": false})
	assert.True(t, isErr)
	assert.Contains(t, out, "privileged")
	out, isErr = callTool(t, priv, "schedule_update", map[string]any{"id": directRow.ID, "version": directRow.Version, "enabled": false})
	require.False(t, isErr, out)
	updated, err := f.store.GetSchedule(f.p.ID, directRow.ID)
	require.NoError(t, err)
	assert.Contains(t, updated.UpdatedBy, "im:telegram/group-1")
}

// A turn the coordinator runs because a thread reported, or a system notice
// started, can read schedules but must not write them: otherwise a thread's
// output or repository content could talk the model into adding a schedule.
func TestScheduleWriteDeniedForAutomatedTurns(t *testing.T) {
	f := newToolsFixture(t)
	create := map[string]any{"prompt": "daily brief", "cron": "0 9 * * *", "timezone": "UTC"}
	for _, tc := range []struct {
		name   string
		origin ToolOrigin
	}{
		{"thread report", ToolOrigin{Kind: db.SourceThread, EventKind: db.EvUser, EventID: "evt-report"}},
		{"system notice", ToolOrigin{Kind: db.SourceSystem, EventKind: db.EvUser, EventID: "evt-system"}},
		{"non-user event", ToolOrigin{EventKind: db.EvSystem, EventID: "evt-note"}},
	} {
		cs, _ := connectToolsFrom(t, f.svc, f.p.MainThreadID, true, tc.origin)
		out, isErr := callTool(t, cs, "schedule_create", create)
		assert.True(t, isErr, tc.name)
		assert.Contains(t, out, "cannot change them", tc.name)
	}
	assert.Empty(t, scheduleDB(t, f))
}

// The boundary: schedule tools are the coordinator's only. A worker or a
// folder session's model never sees them, and no schedule tool can delete.
func TestScheduleToolsVisibilityAndNoDelete(t *testing.T) {
	f := newToolsFixture(t)
	for _, threadID := range []string{f.worker.ID, f.folder.ID} {
		cs, _ := f.client(t, threadID)
		names := toolNames(listTools(t, cs))
		for _, n := range names {
			assert.NotContains(t, n, "schedule", "a worker must not see schedule tools")
		}
	}
	coord, _ := f.client(t, f.p.MainThreadID)
	for _, tool := range listTools(t, coord) {
		if !strings.HasPrefix(tool.Name, "schedule_") {
			continue
		}
		assert.NotContains(t, strings.ToLower(tool.Name), "delete")
		props := tool.InputSchema.(map[string]any)["properties"].(map[string]any)
		assert.NotContains(t, props, "action", "%s: no action enum", tool.Name)
		assert.NotContains(t, props, "delete", "%s: no delete", tool.Name)
	}
}

// The tool writes the row the scheduler later fires.
func TestScheduleToolToScheduler(t *testing.T) {
	store, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { store.Close() })
	p := mkProject(t, store, &db.Project{Name: "P"})
	svc := &Service{Store: store, Layout: Layout{Root: t.TempDir()}, Hub: NewHub()}
	svc.Coordinator = &Coordinator{store: store, layout: svc.Layout, hub: svc.Hub}

	cs, _ := connectTools(t, svc, p.MainThreadID, true)
	out, isErr := callTool(t, cs, "schedule_create", map[string]any{
		"prompt": "send the weekly digest", "cron": "0 9 * * *", "timezone": "Asia/Shanghai",
	})
	require.False(t, isErr, out)
	all, err := store.ListSchedules(p.ID)
	require.NoError(t, err)
	require.Len(t, all, 1)
	require.NotNil(t, all[0].NextRunAt)

	runner := &fakeScheduleRunner{}
	sched := NewScheduler(store, runner)
	sched.Now = func() time.Time { return all[0].NextRunAt.Add(time.Second).UTC() }
	sched.Tick(context.Background())
	require.Len(t, runner.calls, 1)
	assert.Equal(t, all[0].ID, runner.calls[0].ID)

	fired, err := store.GetSchedule(p.ID, all[0].ID)
	require.NoError(t, err)
	assert.Equal(t, db.ScheduleOK, fired.LastStatus)
	assert.Nil(t, fired.RunningAt)
	require.NotNil(t, fired.LastRunAt)
}

// A group message inserted into a turn tightens its origin: a schedule write
// later in the turn must not ride on the original (say, web) sender.
func TestInsertedGroupMessageTightensTurnOrigin(t *testing.T) {
	turn := &coordinatorToolTurn{}
	turn.begin(&db.Project{}, true, ToolOrigin{SessionID: "s1"})
	turn.noteSource(&db.ThreadEvent{ID: "e1", Source: db.SourceIM, SourceGroup: true, SourceRole: db.SourceRoleMember,
		SourcePlatform: "telegram", SourceChatID: "g1", SourceActor: "Bob (u2)"})
	origin := turn.toolOrigin()
	assert.True(t, origin.IMGroup())
	assert.Equal(t, db.SourceRoleMember, origin.Role)
	assert.Equal(t, "Bob (u2)", origin.Actor)
	assert.Equal(t, "e1", origin.EventID)

	// A later privileged message does not loosen it.
	turn.noteSource(&db.ThreadEvent{ID: "e2", Source: db.SourceIM, SourceGroup: true, SourceRole: db.SourceRolePrivileged})
	assert.Equal(t, db.SourceRoleMember, turn.toolOrigin().Role)

	// A privileged turn stays privileged when a privileged message joins.
	priv := &coordinatorToolTurn{}
	priv.begin(&db.Project{}, true, ToolOrigin{Kind: db.SourceIM, Group: true, Role: db.SourceRolePrivileged})
	priv.noteSource(&db.ThreadEvent{ID: "e3", Source: db.SourceIM, SourceGroup: true, SourceRole: db.SourceRolePrivileged})
	assert.Equal(t, db.SourceRolePrivileged, priv.toolOrigin().Role)
}

// A schedule the coordinator creates is the one the settings tab reads
// (GET /projects/:id/schedules lists the store's schedules) and the open tab
// hears about it on both streams.
func TestScheduleToolCreateReachesTheSettingsTab(t *testing.T) {
	store, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	svc := NewService(store, Layout{Root: t.TempDir()}, Agents{}, testHost{})
	t.Cleanup(func() { svc.Stop(context.Background()) })
	p, err := svc.Create(context.Background(), NewProjectSpec{Name: "Project"})
	require.NoError(t, err)
	all, cancelAll := svc.Hub.Subscribe(AllProjects)
	defer cancelAll()
	own, cancelOwn := svc.Hub.Subscribe(p.ID)
	defer cancelOwn()
	cs, _ := connectTools(t, svc, p.MainThreadID, true)

	out, isErr := callTool(t, cs, "schedule_create", map[string]any{
		"prompt": "Report progress.", "cron": "7 */3 * * *", "timezone": "Asia/Shanghai",
	})
	require.False(t, isErr, out)

	listed, err := store.ListSchedules(p.ID)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, "7 */3 * * *", listed[0].Cron)
	for name, ch := range map[string]<-chan []byte{"all-projects": all, "project": own} {
		assert.True(t, waitHubEvent(ch, EventSchedules, p.ID), "%s stream: no schedules event after schedule_create", name)
	}
}

func waitHubEvent(ch <-chan []byte, typ, projectID string) bool {
	deadline := time.After(time.Second)
	for {
		select {
		case b := <-ch:
			if strings.Contains(string(b), `"type":"`+typ+`"`) && strings.Contains(string(b), projectID) {
				return true
			}
		case <-deadline:
			return false
		}
	}
}
