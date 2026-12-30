package server

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

func TestWorkerSettingsAreThreadScopedAndReadableAfterRefresh(t *testing.T) {
	store, c := newServer(t, quietAgents())
	var p db.Project
	require.Equal(t, 201, c.do("POST", "/projects", map[string]any{"name": "P", "thread_model": "project-model"}, &p))
	first := &db.Thread{ProjectID: p.ID, ParentID: p.MainThreadID, Agent: db.AgentClaudeCode, Status: db.ThreadIdle, Model: "last-observed"}
	second := &db.Thread{ProjectID: p.ID, ParentID: p.MainThreadID, Agent: db.AgentClaudeCode, Status: db.ThreadIdle}
	require.NoError(t, store.CreateThread(first))
	require.NoError(t, store.CreateThread(second))
	var out db.Thread
	require.Equal(t, 200, c.do("PUT", "/projects/threads/"+first.ID+"/model", map[string]any{"model": "custom-model"}, &out))
	assert.Equal(t, "custom-model", out.ModelOverride)
	assert.Equal(t, "last-observed", out.Model)
	require.Equal(t, 200, c.do("PUT", "/projects/threads/"+first.ID+"/effort", map[string]any{"effort": "high"}, &out))
	assert.Equal(t, "high", out.EffortOverride)
	assert.Equal(t, 400, c.do("PUT", "/projects/threads/"+first.ID+"/effort", map[string]any{"effort": "invalid"}, &out))
	require.Equal(t, 200, c.do("PUT", "/projects/threads/"+first.ID+"/permission-mode", map[string]any{"permission_mode": "plan"}, &out))
	var detail struct {
		Thread db.Thread `json:"thread"`
	}
	require.Equal(t, 200, c.do("GET", "/projects/threads/"+first.ID, nil, &detail))
	assert.Equal(t, "custom-model", detail.Thread.ModelOverride)
	assert.Equal(t, "plan", detail.Thread.PermissionMode)
	assert.Equal(t, "high", detail.Thread.EffortOverride)
	sibling, err := store.GetThread(second.ID)
	require.NoError(t, err)
	assert.Empty(t, sibling.ModelOverride)
	assert.Empty(t, sibling.EffortOverride)
	assert.Empty(t, sibling.PermissionMode)
	savedProject, err := store.GetProject(p.ID)
	require.NoError(t, err)
	assert.Equal(t, p.ThreadModel, savedProject.ThreadModel)
	assert.Equal(t, p.ThreadPermissionMode, savedProject.ThreadPermissionMode)
	out = db.Thread{}
	require.Equal(t, 200, c.do("PUT", "/projects/threads/"+first.ID+"/model", map[string]any{"model": ""}, &out))
	assert.Empty(t, out.ModelOverride)
	assert.Equal(t, "last-observed", out.Model)
}

func TestProjectRunningLimitIsValidatedAndStored(t *testing.T) {
	store, c := newServer(t, quietAgents())
	var p db.Project
	require.Equal(t, 201, c.do("POST", "/projects", map[string]any{"name": "P"}, &p))
	assert.Equal(t, db.DefaultMaxRunningThreads, p.MaxRunningThreads, "a new project starts at the default")

	for _, n := range []int{2, 100, 1} {
		var out db.Project
		require.Equal(t, 200, c.do("PATCH", "/projects/"+p.ID, map[string]any{"max_running_threads": n}, &out), n)
		assert.Equal(t, n, out.MaxRunningThreads)
		saved, err := store.GetProject(p.ID)
		require.NoError(t, err)
		assert.Equal(t, n, saved.MaxRunningThreads)
	}
	require.Equal(t, 200, c.do("PATCH", "/projects/"+p.ID, map[string]any{"max_running_threads": 5}, nil))
	for _, bad := range []any{0, -1, 101, 1000000, "many", 1.5} {
		assert.Equal(t, 400, c.do("PATCH", "/projects/"+p.ID, map[string]any{"max_running_threads": bad}, nil), bad)
	}
	saved, err := store.GetProject(p.ID)
	require.NoError(t, err)
	assert.Equal(t, 5, saved.MaxRunningThreads, "a rejected value changes nothing")

	var rtime struct {
		Limit int `json:"max_running_threads_limit"`
	}
	require.Equal(t, 200, c.do("GET", "/projects/runtime", nil, &rtime))
	assert.Equal(t, 100, rtime.Limit)
}

func TestProjectThreadQuotasAreValidatedAndStored(t *testing.T) {
	store, c := newServer(t, quietAgents())
	var p db.Project
	require.Equal(t, 201, c.do("POST", "/projects", map[string]any{"name": "P"}, &p))
	assert.Zero(t, p.ThreadMemoryBytes+int64(p.ThreadTasks+p.ThreadCPU), "a new project is not limited")

	var out db.Project
	require.Equal(t, 200, c.do("PATCH", "/projects/"+p.ID, map[string]any{"thread_memory_bytes": 1 << 30, "thread_tasks": 64, "thread_cpu": 100}, &out))
	assert.Equal(t, int64(1<<30), out.ThreadMemoryBytes)
	assert.Equal(t, 64, out.ThreadTasks)
	assert.Equal(t, 100, out.ThreadCPU)

	for name, body := range map[string]map[string]any{
		"negative memory": {"thread_memory_bytes": -1},
		"small memory":    {"thread_memory_bytes": 256 << 20},
		"negative tasks":  {"thread_tasks": -5},
		"small tasks":     {"thread_tasks": 10},
		"negative cpu":    {"thread_cpu": -100},
		"small cpu":       {"thread_cpu": 50},
	} {
		assert.Equal(t, 400, c.do("PATCH", "/projects/"+p.ID, body, nil), name)
	}
	saved, err := store.GetProject(p.ID)
	require.NoError(t, err)
	assert.Equal(t, int64(1<<30), saved.ThreadMemoryBytes, "a rejected value changes nothing")

	require.Equal(t, 200, c.do("PATCH", "/projects/"+p.ID, map[string]any{"thread_tasks": 0}, &out), "zero removes a limit")
	assert.Zero(t, out.ThreadTasks)
	assert.Equal(t, 100, out.ThreadCPU, "the other limits stay")
}

func TestFolderHasNoRunningLimitSetting(t *testing.T) {
	_, c := newServer(t, quietAgents())
	var f db.Project
	require.Equal(t, 200, c.do("POST", "/projects", map[string]any{"type": "folder", "path": t.TempDir()}, &f))
	assert.Equal(t, 400, c.do("PATCH", "/projects/"+f.ID, map[string]any{"max_running_threads": 2}, nil))
}

func TestResetThreadModels(t *testing.T) {
	s, c := newServerAt(t, nil, t.TempDir())
	var p, q db.Project
	for _, v := range []*db.Project{&p, &q} {
		require.Equal(t, 201, c.do("POST", "/projects", map[string]string{"name": "P"}, v))
	}
	path := "/projects/" + p.ID + "/thread-model-reset"
	require.Equal(t, 200, c.do("PATCH", "/projects/"+p.ID, map[string]string{"thread_model": "new"}, nil))
	old := "deleted-profile"
	makeWorker := func(id string, profile *string, model string) *db.Thread {
		th := &db.Thread{ProjectID: id, Agent: db.AgentClaudeCode, ProfileOverride: profile, ModelOverride: model, Model: "history", EffortOverride: "high", Status: db.ThreadWorking}
		require.NoError(t, s.CreateThread(th))
		return th
	}
	a := makeWorker(p.ID, &old, "missing")
	makeWorker(p.ID, nil, "")
	other := makeWorker(q.ID, &old, "missing")
	var preview map[string]any
	require.Equal(t, 200, c.do("GET", path, nil, &preview))
	require.Equal(t, float64(1), preview["affected"])
	require.Equal(t, "new", preview["model"])
	require.Equal(t, 409, c.do("POST", path, map[string]any{"affected": 1, "model": "old", "profile": ""}, nil))
	require.Equal(t, 200, c.do("POST", path, preview, nil))
	require.NoError(t, s.SaveThread(a))
	got, err := s.GetThread(a.ID)
	require.NoError(t, err)
	require.Nil(t, got.ProfileOverride)
	require.Empty(t, got.ModelOverride)
	require.Equal(t, "history", got.Model)
	require.Equal(t, "high", got.EffortOverride)
	require.Equal(t, db.ThreadWorking, got.Status)
	got, err = s.GetThread(other.ID)
	require.NoError(t, err)
	require.Equal(t, "missing", got.ModelOverride)
	require.Equal(t, 409, c.do("POST", path, preview, nil))
	require.Equal(t, 404, c.do("GET", "/projects/missing/thread-model-reset", nil, nil))
}

func TestResetRejectsUnavailableProjectProfile(t *testing.T) {
	store, c := newServerAt(t, nil, t.TempDir())
	var p db.Project
	require.Equal(t, 201, c.do("POST", "/projects", map[string]string{"name": "P"}, &p))
	p.ThreadProfile = "missing"
	require.NoError(t, store.SaveProject(&p))
	path := "/projects/" + p.ID + "/thread-model-reset"
	var preview db.ThreadModelReset
	require.Equal(t, 200, c.do("GET", path, nil, &preview))
	require.Equal(t, 400, c.do("POST", path, preview, nil))
}
