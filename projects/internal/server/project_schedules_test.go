package server

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

type scheduleList struct {
	Schedules []db.Schedule `json:"schedules"`
}

func TestProjectScheduleCRUD(t *testing.T) {
	_, c := newServer(t, nil)
	var p db.Project
	require.Equal(t, 201, c.do("POST", "/projects", map[string]any{"name": "P"}, &p))

	var empty scheduleList
	require.Equal(t, 200, c.do("GET", "/projects/"+p.ID+"/schedules", nil, &empty))
	require.NotNil(t, empty.Schedules)
	assert.Empty(t, empty.Schedules)

	var sc db.Schedule
	code := c.do("POST", "/projects/"+p.ID+"/schedules", map[string]any{
		"prompt": "Summarize what changed yesterday", "cron": "0 9 * * *", "timezone": "Asia/Shanghai", "enabled": true,
	}, &sc)
	require.Equal(t, 201, code, "create")
	assert.NotEmpty(t, sc.ID)
	assert.Equal(t, "0 9 * * *", sc.Cron)
	assert.Equal(t, "Asia/Shanghai", sc.Timezone)
	assert.True(t, sc.Enabled)
	require.NotNil(t, sc.NextRunAt, "next run is computed on create")
	assert.Empty(t, sc.LastStatus, "status is empty before the first run")
	assert.Equal(t, 1, sc.Version)
	assert.Equal(t, "web", sc.CreatedBy)

	var list scheduleList
	require.Equal(t, 200, c.do("GET", "/projects/"+p.ID+"/schedules", nil, &list))
	require.Len(t, list.Schedules, 1)

	// Pause: the next run stays known, but the entry is off.
	var paused db.Schedule
	require.Equal(t, 200, c.do("PATCH", "/projects/"+p.ID+"/schedules/"+sc.ID, map[string]any{"version": 1, "enabled": false}, &paused))
	assert.False(t, paused.Enabled)
	assert.Equal(t, 2, paused.Version)

	// Edit the expression and zone; next run is recomputed.
	var edited db.Schedule
	require.Equal(t, 200, c.do("PATCH", "/projects/"+p.ID+"/schedules/"+sc.ID, map[string]any{"version": 2, "cron": "30 18 * * 1-5", "timezone": "America/New_York"}, &edited))
	assert.Equal(t, "30 18 * * 1-5", edited.Cron)
	assert.Equal(t, "America/New_York", edited.Timezone)
	assert.Equal(t, 3, edited.Version)
	assert.Equal(t, "web", edited.UpdatedBy)
	require.NotNil(t, edited.NextRunAt)

	// A form holding the previous version is refused rather than overwriting.
	var conflict map[string]any
	assert.Equal(t, 409, c.do("PATCH", "/projects/"+p.ID+"/schedules/"+sc.ID, map[string]any{"version": 1, "prompt": "stale"}, &conflict))
	assert.Contains(t, conflict["error"], "changed")

	// Version 0 is not "no check": it is an invalid version, refused.
	assert.Equal(t, 400, c.do("PATCH", "/projects/"+p.ID+"/schedules/"+sc.ID, map[string]any{"version": 0, "prompt": "sneaky"}, &conflict))

	var ok map[string]any
	require.Equal(t, 200, c.do("DELETE", "/projects/"+p.ID+"/schedules/"+sc.ID, nil, &ok))
	assert.Equal(t, true, ok["ok"])

	require.Equal(t, 404, c.do("DELETE", "/projects/"+p.ID+"/schedules/"+sc.ID, nil, nil))
	require.Equal(t, 200, c.do("GET", "/projects/"+p.ID+"/schedules", nil, &list))
	assert.Len(t, list.Schedules, 0)
}

func TestProjectScheduleValidation(t *testing.T) {
	_, c := newServer(t, nil)
	var p db.Project
	require.Equal(t, 201, c.do("POST", "/projects", map[string]any{"name": "P"}, &p))
	var e map[string]any

	require.Equal(t, 400, c.do("POST", "/projects/"+p.ID+"/schedules", map[string]any{"prompt": "x", "cron": "not a cron", "timezone": "UTC"}, &e))
	assert.Contains(t, e["error"], "cron")

	require.Equal(t, 400, c.do("POST", "/projects/"+p.ID+"/schedules", map[string]any{"prompt": "  ", "cron": "0 9 * * *", "timezone": "UTC"}, &e))
	assert.Contains(t, e["error"], "prompt")

	require.Equal(t, 400, c.do("POST", "/projects/"+p.ID+"/schedules", map[string]any{"prompt": "x", "cron": "0 9 * * *", "timezone": "Mars/Olympus"}, &e))
	assert.Contains(t, e["error"], "timezone")

	// The zone is required: the server never picks one for the user.
	require.Equal(t, 400, c.do("POST", "/projects/"+p.ID+"/schedules", map[string]any{"prompt": "x", "cron": "0 9 * * *"}, &e))
	assert.Contains(t, strings.ToLower(fmt.Sprint(e["error"])), "timezone")

	require.Equal(t, 400, c.do("POST", "/projects/"+p.ID+"/schedules", map[string]any{"prompt": string(make([]byte, 9000)), "cron": "0 9 * * *", "timezone": "UTC"}, &e))

	// An expression that parses but can never fire (February 30) is refused
	// instead of stored with no next run.
	require.Equal(t, 400, c.do("POST", "/projects/"+p.ID+"/schedules", map[string]any{"prompt": "x", "cron": "0 0 30 2 *", "timezone": "UTC"}, &e))
	assert.Contains(t, e["error"], "never fires")

	// A folder has no coordinator to receive the prompt.
	var f db.Project
	require.Contains(t, []int{200, 201}, c.do("POST", "/projects", map[string]any{"type": "folder", "path": t.TempDir()}, &f))
	require.Equal(t, 400, c.do("GET", "/projects/"+f.ID+"/schedules", nil, &e))

	require.Equal(t, 404, c.do("POST", "/projects/no-such-project/schedules", map[string]any{"prompt": "x", "cron": "0 9 * * *", "timezone": "UTC"}, &e))
}

func TestProjectSchedulePreview(t *testing.T) {
	_, c := newServer(t, nil)
	var p db.Project
	require.Equal(t, 201, c.do("POST", "/projects", map[string]any{"name": "P"}, &p))

	var preview struct {
		NextRuns []string `json:"next_runs"`
		Error    string   `json:"error"`
	}
	require.Equal(t, 200, c.do("POST", "/projects/"+p.ID+"/schedules/preview", map[string]any{"cron": "*/15 * * * *", "timezone": "UTC"}, &preview))
	require.Empty(t, preview.Error)
	require.Len(t, preview.NextRuns, 5)

	preview = struct {
		NextRuns []string `json:"next_runs"`
		Error    string   `json:"error"`
	}{}
	require.Equal(t, 200, c.do("POST", "/projects/"+p.ID+"/schedules/preview", map[string]any{"cron": "61 * * * *", "timezone": "UTC"}, &preview))
	assert.NotEmpty(t, preview.Error)
	assert.Empty(t, preview.NextRuns)
}

func TestProjectScheduleIsScopedToItsProject(t *testing.T) {
	_, c := newServer(t, nil)
	var a, b db.Project
	require.Equal(t, 201, c.do("POST", "/projects", map[string]any{"name": "A"}, &a))
	require.Equal(t, 201, c.do("POST", "/projects", map[string]any{"name": "B"}, &b))
	var sc db.Schedule
	require.Equal(t, 201, c.do("POST", "/projects/"+a.ID+"/schedules", map[string]any{"prompt": "x", "cron": "0 9 * * *", "timezone": "UTC"}, &sc))

	var e map[string]any
	require.Equal(t, 404, c.do("PATCH", "/projects/"+b.ID+"/schedules/"+sc.ID, map[string]any{"prompt": "y"}, &e))
	require.Equal(t, 404, c.do("DELETE", "/projects/"+b.ID+"/schedules/"+sc.ID, nil, &e))
}

// Run now fires an entry once, as a scheduled run does, and changes nothing
// else about it; a run already in flight refuses a second.
func TestProjectScheduleRunNow(t *testing.T) {
	store, c := newServer(t, nil)
	var p db.Project
	require.Equal(t, 201, c.do("POST", "/projects", map[string]any{"name": "P"}, &p))
	var sc db.Schedule
	require.Equal(t, 201, c.do("POST", "/projects/"+p.ID+"/schedules", map[string]any{
		"prompt": "Report progress now", "cron": "0 9 * * *", "timezone": "Asia/Shanghai", "enabled": false,
	}, &sc))

	var ran db.Schedule
	require.Equal(t, 200, c.do("POST", "/projects/"+p.ID+"/schedules/"+sc.ID+"/run", nil, &ran))
	assert.Equal(t, db.ScheduleOK, ran.LastStatus)
	require.NotNil(t, ran.LastRunAt)
	assert.False(t, ran.Enabled, "a paused entry runs once and stays paused")
	assert.Equal(t, sc.Version, ran.Version)
	assert.Equal(t, sc.Cron, ran.Cron)
	require.NotNil(t, ran.NextRunAt)
	assert.True(t, sc.NextRunAt.Equal(*ran.NextRunAt), "next run stays %v, got %v", sc.NextRunAt, ran.NextRunAt)

	events, err := store.ListThreadEvents(p.MainThreadID)
	require.NoError(t, err)
	sent := 0
	for _, e := range events {
		if e.Kind == db.EvUser && e.Source == db.SourceSchedule && e.Content == "Report progress now" {
			sent++
		}
	}
	assert.Equal(t, 1, sent, "the prompt went to the coordinator once, as the schedule")

	// A run in flight (scheduled or not) holds the lease.
	claimed, err := store.ClaimScheduleRun(p.ID, sc.ID, time.Now(), time.Hour)
	require.NoError(t, err)
	require.True(t, claimed)
	var busy map[string]any
	assert.Equal(t, 409, c.do("POST", "/projects/"+p.ID+"/schedules/"+sc.ID+"/run", nil, &busy))
	assert.Contains(t, busy["error"], "running")

	assert.Equal(t, 404, c.do("POST", "/projects/"+p.ID+"/schedules/nope/run", nil, nil))
}
