package server

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// The Workspace home lists open threads as rows; brief=true leaves out the
// task and the last report (most of each thread's bytes), and only them.
func TestNeedingThreadsBriefLeavesOutTaskAndReport(t *testing.T) {
	store, c := newServer(t, quietAgents())
	var f db.Project
	require.Equal(t, 200, c.do("POST", "/projects", map[string]any{"type": "folder", "path": t.TempDir()}, &f))
	th := &db.Thread{ProjectID: f.ID, Agent: db.AgentClaudeCode, Status: db.ThreadWaiting, Title: "Fix the build", Task: "a long task", LastReport: "a long report", WaitReason: "Approve Bash"}
	require.NoError(t, store.CreateThread(th))

	var full, brief struct{ Threads []db.Thread }
	require.Equal(t, 200, c.do("GET", "/projects/threads?status=waiting", nil, &full))
	require.Equal(t, 200, c.do("GET", "/projects/threads?status=waiting&brief=true", nil, &brief))
	require.Len(t, full.Threads, 1)
	require.Len(t, brief.Threads, 1)
	assert.Equal(t, "a long task", full.Threads[0].Task)
	assert.Equal(t, "a long report", full.Threads[0].LastReport)

	got := brief.Threads[0]
	assert.Empty(t, got.Task)
	assert.Empty(t, got.LastReport)
	// Everything a row shows stays.
	want := full.Threads[0]
	want.Task, want.LastReport = "", ""
	assert.Equal(t, want, got)
}
