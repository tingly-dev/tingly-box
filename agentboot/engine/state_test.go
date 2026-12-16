package engine

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/agentboot/claude"
	"github.com/tingly-dev/tingly-box/agentboot/process"
)

// requireStateMatchesReaders checks that State(id) says what the six
// single-field readers say, which are its views.
func requireStateMatchesReaders(t *testing.T, e *Engine, id string) State {
	t.Helper()
	s := e.State(id)
	assert.Equal(t, e.Busy(id), s.Busy, "Busy")
	assert.Equal(t, e.CanRetry(id), s.CanRetry, "CanRetry")
	assert.Equal(t, e.AwaitingInput(id), s.AwaitingInput, "AwaitingInput")
	assert.Equal(t, e.Injectable(id), s.Injectable, "Injectable")
	assert.Equal(t, e.LastActivity(id), s.LastActivity, "LastActivity")
	assert.Equal(t, e.BackgroundTasks(id), s.Tasks, "Tasks")
	return s
}

func TestState_UnknownSessionIsEmpty(t *testing.T) {
	e := New(Config{Store: newMemStore()})
	s := requireStateMatchesReaders(t, e, "nobody")
	assert.Equal(t, State{Process: ProcessNone}, s)
}

// A turn's end callback still running shows as Settling, and ends with it.
func TestState_SettlingWhileTheTurnEndCallbackRuns(t *testing.T) {
	e := New(Config{Store: newMemStore()})
	e.mu.Lock()
	e.startSettling("s")
	e.mu.Unlock()
	assert.True(t, e.State("s").Settling)
	e.finishSettling("s")
	assert.False(t, e.State("s").Settling)
}

// A turn blocked on an approval on a live process: busy, waiting for the
// user, able to take a message, alive. A restart clears all of it.
func TestState_DuringApprovalAndAfterRestart(t *testing.T) {
	p := newLiveProc(t, func(h *process.FakeHandle, dec *json.Decoder, in chan map[string]any) {
		read(dec, in)
		send(t, h, map[string]any{"type": "system", "subtype": "init", "session_id": "s1"})
		send(t, h, map[string]any{
			"type": "control_request", "request_id": "stuck",
			"request": map[string]any{"subtype": "can_use_tool", "tool_name": "Bash", "input": map[string]any{}},
		})
		<-h.Done()
	})
	e, rec := p.engine(t)
	require.True(t, e.Start("id", t.TempDir(), "first", false, nil))
	deadline := time.Now().Add(5 * time.Second)
	for !e.State("id").AwaitingInput {
		if time.Now().After(deadline) {
			t.Fatal("approval not received")
		}
		time.Sleep(10 * time.Millisecond)
	}
	s := requireStateMatchesReaders(t, e, "id")
	assert.True(t, s.Busy)
	assert.True(t, s.Injectable)
	assert.False(t, s.CanRetry)
	assert.Equal(t, ProcessRunning, s.Process)
	assert.False(t, s.LastActivity.IsZero())

	require.NoError(t, e.Restart("id"))
	rec.wait(t)
	s = requireStateMatchesReaders(t, e, "id")
	assert.False(t, s.Busy)
	assert.False(t, s.AwaitingInput)
	assert.False(t, s.Injectable)
	assert.Equal(t, ProcessNone, s.Process)
}

// A failed turn leaves the session idle and retryable; a retry claims it.
func TestState_FailedTurnCanRetry(t *testing.T) {
	agent := &fakePersistentAgent{scripts: []fakePersistentScript{
		{crashBeforeOutput: true}, {crashBeforeOutput: true}, {crashBeforeOutput: true}, {},
	}}
	e, endCh := newPersistentRetryEngine(t, agent)
	require.True(t, e.Start("s1", t.TempDir(), "hello", false, nil))
	require.Error(t, (<-endCh).Err)

	s := requireStateMatchesReaders(t, e, "s1")
	assert.True(t, s.CanRetry)
	assert.False(t, s.Busy)

	require.True(t, e.Retry("s1", t.TempDir(), nil))
	s = requireStateMatchesReaders(t, e, "s1")
	assert.False(t, s.CanRetry, "a retry in flight leaves nothing to retry")
	<-endCh
	e.Shutdown(context.Background())
}

// The background tasks the process last reported are part of State, as a
// copy the caller may keep.
func TestState_Tasks(t *testing.T) {
	e := New(Config{Store: newMemStore()})
	e.record("s1", claude.NewTranscript(), tasksChangedMessage(
		map[string]any{"task_id": "b1", "task_type": "local_bash", "description": "pnpm test"},
	))
	s := requireStateMatchesReaders(t, e, "s1")
	require.Equal(t, []TaskBrief{{TaskID: "b1", TaskType: "local_bash", Description: "pnpm test"}}, s.Tasks)
	s.Tasks[0].TaskID = "changed"
	assert.Equal(t, "b1", e.State("s1").Tasks[0].TaskID)
}
