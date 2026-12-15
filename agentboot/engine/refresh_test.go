package engine

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/agentboot/process"
)

// A Stop that lands after a turn claimed the session but before its prompt was
// sent still stops it: the interrupt has nothing to take yet, so the turn is
// cancelled and aborts on the way in. The idle process stays.
func TestEngine_InterruptDuringLaunchStopsTheTurn(t *testing.T) {
	p := newLiveProc(t, serveTurns(t))
	e, rec := p.engine(t)
	dir := t.TempDir()
	require.NoError(t, e.Open(context.Background(), "id", dir, false, func(context.Context) agentboot.ExecutionOptions {
		return agentboot.ExecutionOptions{}
	}))
	assert.Equal(t, ProcessIdle, e.State("id").Process)

	launched := make(chan struct{})
	release := make(chan struct{})
	require.True(t, e.Start("id", dir, "hello", true, func(context.Context) agentboot.ExecutionOptions {
		close(launched)
		<-release
		return agentboot.ExecutionOptions{}
	}))
	<-launched

	done, ok := e.BeginInterrupt("id")
	require.True(t, ok)
	close(release)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the turn did not end")
	}

	end := rec.wait(t)
	assert.True(t, end.Stopped, "the turn was stopped before its prompt was sent")
	assert.Equal(t, ProcessIdle, e.State("id").Process, "the idle process stays")
	assert.Len(t, p.factory.Starts(), 1)
}

// A turn claimed while a configuration refresh is closing an idle process
// waits for that restart and then starts, instead of being refused as "not
// sent" with nothing left to wake its queue.
func TestEngine_StartWaitsForAConfigRestart(t *testing.T) {
	p := newLiveProc(t, func(h *process.FakeHandle, dec *json.Decoder, in chan map[string]any) {
		for {
			v := read(dec, in)
			if v == nil {
				// The close takes a moment, so the restart is observable.
				time.Sleep(150 * time.Millisecond)
				h.FinishOutput()
				h.SignalExit(nil)
				return
			}
			if v["type"] == "control_request" {
				send(t, h, map[string]any{"type": "control_response", "response": map[string]any{"subtype": "success", "request_id": v["request_id"]}})
				continue
			}
			if v["type"] == "user" {
				send(t, h, map[string]any{"type": "system", "subtype": "init", "session_id": "s1"})
				result(t, h)
			}
		}
	})
	e, rec := p.engine(t)
	opts := agentboot.ExecutionOptions{Model: "m"}
	require.True(t, e.Start("id", t.TempDir(), "one", false, func(context.Context) agentboot.ExecutionOptions { return opts }))
	next(t, p.in)
	rec.wait(t)

	changed := opts
	changed.Env = []string{"TINGLY_TEST=1"}
	refreshed := make(chan ConfigRefresh, 1)
	go func() {
		got, _ := e.RefreshConfig("id", changed)
		refreshed <- got
	}()
	eventually(t, "the refresh never started its restart", func() bool {
		e.mu.Lock()
		defer e.mu.Unlock()
		return e.restarting["id"]
	})

	assert.True(t, e.Start("id", t.TempDir(), "two", true, func(context.Context) agentboot.ExecutionOptions { return changed }),
		"the turn waited for the restart instead of being refused")
	next(t, p.in)
	end := rec.wait(t)
	assert.NoError(t, end.Err)
	assert.Equal(t, ConfigRestarted, <-refreshed)
	assert.Len(t, p.factory.Starts(), 2)
}

// A process that refuses the permission-rule layer keeps running: the rules
// wait for its next natural start, as the design says, instead of every rule
// edit cold-restarting idle threads.
func TestEngine_RefreshConfigKeepsTheProcessWhenRulesAreRefused(t *testing.T) {
	p := newLiveProc(t, func(h *process.FakeHandle, dec *json.Decoder, in chan map[string]any) {
		for {
			v := read(dec, in)
			if v == nil {
				h.FinishOutput()
				h.SignalExit(nil)
				return
			}
			switch v["type"] {
			case "control_request":
				req, _ := v["request"].(map[string]any)
				resp := map[string]any{"subtype": "success", "request_id": v["request_id"]}
				if req["subtype"] == "apply_flag_settings" {
					resp = map[string]any{"subtype": "error", "request_id": v["request_id"], "error": "Unsupported control request subtype: apply_flag_settings"}
				}
				send(t, h, map[string]any{"type": "control_response", "response": resp})
			case "user":
				send(t, h, map[string]any{"type": "system", "subtype": "init", "session_id": "s1"})
				result(t, h)
			}
		}
	})
	e, rec := p.engine(t)
	settings := filepath.Join(t.TempDir(), "settings.json")
	require.NoError(t, os.WriteFile(settings, []byte(`{"permissions":{"allow":["Bash(a)"]}}`), 0o600))
	opts := agentboot.ExecutionOptions{Model: "m", SettingsPath: settings}
	require.True(t, e.Start("id", t.TempDir(), "hello", false, func(context.Context) agentboot.ExecutionOptions { return opts }))
	next(t, p.in)
	rec.wait(t)

	require.NoError(t, os.WriteFile(settings, []byte(`{"permissions":{"allow":["Bash(b)"]}}`), 0o600))
	got, err := e.RefreshConfig("id", opts)
	require.NoError(t, err)
	assert.Equal(t, ConfigApplied, got)
	assert.Equal(t, ProcessIdle, e.State("id").Process, "a refused rule layer must not close the process")
	assert.Len(t, p.factory.Starts(), 1)
}

// resultError is the result line the CLI sends after an interrupt: the turn
// ended because it was stopped, so its result is an error the engine expects.
func resultError(t *testing.T, h *process.FakeHandle) {
	t.Helper()
	send(t, h, map[string]any{
		"type": "result", "subtype": "error_during_execution", "is_error": true,
		"result": "interrupted", "session_id": "s1",
	})
}

// A host's stop is an interrupt control: the turn ends with the agent's own
// result, and the process and its background work stay for the next turn.
func TestEngine_InterruptTurnEndsTheTurnAndKeepsTheProcess(t *testing.T) {
	gotControl := make(chan map[string]any, 1)
	p := newLiveProc(t, func(h *process.FakeHandle, dec *json.Decoder, in chan map[string]any) {
		read(dec, in) // turn one
		send(t, h, map[string]any{"type": "system", "subtype": "init", "session_id": "s1"})
		gotControl <- read(dec, in) // the interrupt
		resultError(t, h)           // the CLI's answer to it

		read(dec, in) // turn two on the same process
		send(t, h, map[string]any{"type": "system", "subtype": "init", "session_id": "s1"})
		result(t, h)

		read(dec, in) // stdin closes on shutdown
		h.FinishOutput()
		h.SignalExit(nil)
	})
	e, rec := p.engine(t)
	require.True(t, e.Start("id", t.TempDir(), "first", false, nil))
	next(t, p.in)

	ended, err := e.InterruptTurn(context.Background(), "id")
	require.NoError(t, err)
	assert.True(t, ended)

	ctl := <-gotControl
	assert.Equal(t, "control_request", ctl["type"])
	assert.Equal(t, map[string]any{"subtype": "interrupt"}, ctl["request"])

	end := rec.wait(t)
	assert.True(t, end.Stopped, "the turn reads as stopped")
	assert.NoError(t, end.Err, "a stopped turn is not a failure")
	assert.Equal(t, ProcessIdle, e.State("id").Process, "the process stays up, idle")
	assert.Len(t, p.factory.Starts(), 1)

	// The next turn is the same process: it never had to resume.
	require.True(t, e.Start("id", t.TempDir(), "second", true, nil))
	next(t, p.in)
	end = rec.wait(t)
	assert.False(t, end.Stopped)
	assert.NoError(t, end.Err)
	assert.Len(t, p.factory.Starts(), 1)
}

// Nothing to stop: no turn in flight is not an error.
func TestEngine_InterruptTurnWithoutATurn(t *testing.T) {
	e := New(Config{Store: newMemStore()})
	ended, err := e.InterruptTurn(context.Background(), "id")
	require.NoError(t, err)
	assert.False(t, ended)
}

// A configuration change reaches a resident process through the live
// controls; only a launch-time change (here env) needs a new process.
func TestEngine_RefreshConfigAppliesLiveAndRestartsWhenIdle(t *testing.T) {
	var mu sync.Mutex
	var controls []string
	p := newLiveProc(t, func(h *process.FakeHandle, dec *json.Decoder, in chan map[string]any) {
		for {
			v := read(dec, in)
			if v == nil {
				h.FinishOutput()
				h.SignalExit(nil)
				return
			}
			switch v["type"] {
			case "control_request":
				sub, _ := v["request"].(map[string]any)["subtype"].(string)
				mu.Lock()
				controls = append(controls, sub)
				mu.Unlock()
				send(t, h, map[string]any{"type": "control_response", "response": map[string]any{"subtype": "success", "request_id": v["request_id"]}})
			case "user":
				send(t, h, map[string]any{"type": "system", "subtype": "init", "session_id": "s1"})
				result(t, h)
			}
		}
	})
	e, rec := p.engine(t)
	settings := filepath.Join(t.TempDir(), "settings.json")
	require.NoError(t, os.WriteFile(settings, []byte(`{"permissions":{"allow":["Bash(a)"]}}`), 0o600))

	first := agentboot.ExecutionOptions{Model: "m1", PermissionMode: "default", SettingsPath: settings}
	require.True(t, e.Start("id", t.TempDir(), "hello", false, func(context.Context) agentboot.ExecutionOptions { return first }))
	next(t, p.in)
	rec.wait(t)

	// Model, mode and rules changed: all three are pushed to the same process.
	require.NoError(t, os.WriteFile(settings, []byte(`{"permissions":{"allow":["Bash(b)"]}}`), 0o600))
	changed := agentboot.ExecutionOptions{Model: "m2", PermissionMode: "plan", SettingsPath: settings}
	got, err := e.RefreshConfig("id", changed)
	require.NoError(t, err)
	assert.Equal(t, ConfigApplied, got)
	assert.Len(t, p.factory.Starts(), 1, "a live change must not restart the process")
	mu.Lock()
	assert.Equal(t, []string{"apply_flag_settings", "set_model", "set_permission_mode"}, controls)
	mu.Unlock()
	assert.Equal(t, "m2", e.State("id").Model)
	assert.Equal(t, "plan", e.State("id").Mode)

	// Unchanged configuration: nothing is sent.
	mu.Lock()
	controls = nil
	mu.Unlock()
	got, err = e.RefreshConfig("id", changed)
	require.NoError(t, err)
	assert.Equal(t, ConfigUnchanged, got)
	mu.Lock()
	assert.Empty(t, controls)
	mu.Unlock()

	// A launch-time change (env) closes an idle process with no background
	// work; the next turn opens a fresh one.
	withEnv := changed
	withEnv.Env = []string{"TINGLY_TEST=1"}
	got, err = e.RefreshConfig("id", withEnv)
	require.NoError(t, err)
	assert.Equal(t, ConfigRestarted, got)
	assert.Equal(t, ProcessNone, e.State("id").Process)
	assert.Len(t, p.factory.Starts(), 1)

	require.True(t, e.Start("id", t.TempDir(), "again", true, func(context.Context) agentboot.ExecutionOptions { return withEnv }))
	next(t, p.in)
	end := rec.wait(t)
	assert.NoError(t, end.Err)
	assert.Len(t, p.factory.Starts(), 2)
}

// A launch-time change waits when a turn runs or background work is live:
// closing now would end that work. The next turn restarts as usual.
func TestEngine_RefreshConfigDefersARestartThatWouldLoseWork(t *testing.T) {
	held := make(chan struct{})
	p := newLiveProc(t, func(h *process.FakeHandle, dec *json.Decoder, in chan map[string]any) {
		for {
			v := read(dec, in)
			if v == nil {
				h.FinishOutput()
				h.SignalExit(nil)
				return
			}
			switch v["type"] {
			case "control_request":
				send(t, h, map[string]any{"type": "control_response", "response": map[string]any{"subtype": "success", "request_id": v["request_id"]}})
			case "user":
				send(t, h, map[string]any{"type": "system", "subtype": "init", "session_id": "s1"})
				send(t, h, map[string]any{
					"type": "system", "subtype": "background_tasks_changed",
					"tasks": []any{map[string]any{"task_id": "t1", "task_type": "local_bash", "description": "build"}},
				})
				<-held
				result(t, h)
			}
		}
	})
	e, rec := p.engine(t)
	base := agentboot.ExecutionOptions{Model: "m"}
	require.True(t, e.Start("id", t.TempDir(), "hello", false, func(context.Context) agentboot.ExecutionOptions { return base }))
	next(t, p.in)

	// A background task is running while the turn is in flight: a launch-time
	// change cannot restart the process now.
	eventually(t, "the background task never showed", func() bool { return len(e.State("id").Tasks) == 1 })
	changed := base
	changed.Env = []string{"TINGLY_TEST=1"}
	got, err := e.RefreshConfig("id", changed)
	require.NoError(t, err)
	assert.Equal(t, ConfigRestartPending, got)
	assert.Equal(t, ProcessRunning, e.State("id").Process)
	assert.Len(t, p.factory.Starts(), 1)

	close(held)
	end := rec.wait(t)
	assert.NoError(t, end.Err)

	// With the turn over but the task still live, it still waits.
	got, err = e.RefreshConfig("id", changed)
	require.NoError(t, err)
	assert.Equal(t, ConfigRestartPending, got)
	assert.Len(t, p.factory.Starts(), 1)
}
