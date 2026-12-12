package engine

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/agentboot/pool"
	"github.com/tingly-dev/tingly-box/agentboot/process"
)

// serveTurns is a held process that answers every message with one turn,
// until its stdin closes; then it exits cleanly.
func serveTurns(t *testing.T) func(h *process.FakeHandle, dec *json.Decoder, in chan map[string]any) {
	return func(h *process.FakeHandle, dec *json.Decoder, in chan map[string]any) {
		for read(dec, in) != nil {
			send(t, h, map[string]any{"type": "system", "subtype": "init", "session_id": "s1"})
			result(t, h)
		}
		h.FinishOutput()
		h.SignalExit(nil)
	}
}

func (m *memStore) systemNotes(id string) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []string
	for _, e := range m.entries[id] {
		if e.Kind == KindSystem {
			out = append(out, e.Content)
		}
	}
	return out
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal(what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func modelLaunch(model, mode string) Launch {
	return func(context.Context) agentboot.ExecutionOptions {
		return agentboot.ExecutionOptions{Model: model, PermissionMode: mode}
	}
}

// Open warms a session: its process is up and idle, holds the launch's mode
// and model, and the next message runs on it without a second launch.
func TestOpen_WarmsTheSessionForItsNextMessage(t *testing.T) {
	p := newLiveProc(t, serveTurns(t))
	e, rec := p.engine(t)
	require.NoError(t, e.Open(context.Background(), "id", t.TempDir(), false, modelLaunch("m1", "plan")))
	s := e.State("id")
	assert.Equal(t, ProcessIdle, s.Process)
	assert.Equal(t, "plan", s.Mode)
	assert.Equal(t, "m1", s.Model)
	assert.False(t, s.Busy)

	require.NoError(t, e.Open(context.Background(), "id", t.TempDir(), false, modelLaunch("m1", "plan")), "opening an open session is a no-op")
	require.True(t, e.Start("id", t.TempDir(), "hello", false, modelLaunch("m1", "plan")))
	assert.Equal(t, "user", next(t, p.in)["type"])
	rec.wait(t)
	assert.Len(t, p.factory.Starts(), 1, "the warm process took the message")
	assert.Equal(t, ProcessIdle, e.State("id").Process)
}

func TestOpen_WithoutAPoolHasNothingToHold(t *testing.T) {
	p := newLiveProc(t, serveTurns(t))
	e, _ := p.engineWith(t, nil)
	assert.ErrorIs(t, e.Open(context.Background(), "id", t.TempDir(), false, nil), ErrNoPool)
	assert.Empty(t, p.factory.Starts())
}

// Without a pool a turn runs one-shot, and State says so while it runs.
func TestState_OneShotTurn(t *testing.T) {
	release := make(chan struct{})
	p := newLiveProc(t, func(h *process.FakeHandle, dec *json.Decoder, in chan map[string]any) {
		read(dec, in)
		send(t, h, map[string]any{"type": "system", "subtype": "init", "session_id": "s1"})
		<-release
		result(t, h)
		h.FinishOutput()
		h.SignalExit(nil)
	})
	e, rec := p.engineWith(t, nil)
	require.True(t, e.Start("id", t.TempDir(), "hello", false, nil))
	next(t, p.in)
	eventually(t, "the turn never read as one-shot", func() bool { return e.State("id").OneShot })
	assert.Equal(t, ProcessNone, e.State("id").Process, "a one-shot process is not held")
	close(release)
	rec.wait(t)
	assert.False(t, e.State("id").OneShot)
}

// A process the pool closes after it sat idle leaves a note; the session
// reads as having no process, and the next message starts one.
func TestProcessClosedWhileIdleLeavesANote(t *testing.T) {
	p := newLiveProc(t, serveTurns(t))
	e, rec := p.engineWith(t, pool.New(pool.Config{IdleTimeout: 50 * time.Millisecond, SweepInterval: 10 * time.Millisecond}))
	require.True(t, e.Start("id", t.TempDir(), "hello", false, nil))
	rec.wait(t)
	eventually(t, "the idle process was never closed", func() bool { return e.State("id").Process == ProcessNone })
	eventually(t, "no note for the idle close", func() bool {
		return slicesContain(p.store.systemNotes("id"), ProcessClosedIdleNote)
	})
}

// A process that exits by itself between turns leaves a note with why.
func TestProcessExitBetweenTurnsLeavesANote(t *testing.T) {
	p := newLiveProc(t, func(h *process.FakeHandle, dec *json.Decoder, in chan map[string]any) {
		read(dec, in)
		send(t, h, map[string]any{"type": "system", "subtype": "init", "session_id": "s1"})
		result(t, h)
		time.Sleep(20 * time.Millisecond)
		h.FinishOutput()
		h.SignalExit(errors.New("exit status 3"))
	})
	e, rec := p.engine(t)
	require.True(t, e.Start("id", t.TempDir(), "hello", false, nil))
	rec.wait(t)
	eventually(t, "no note for the exit", func() bool {
		for _, n := range p.store.systemNotes("id") {
			if strings.HasPrefix(n, "Claude's process exited between turns") && strings.Contains(n, "exit status 3") {
				return true
			}
		}
		return false
	})
	assert.Equal(t, ProcessNone, e.State("id").Process)
}

// The engine's own closes (Evict, Restart) are the host's doing: no note.
func TestEngineClosesLeaveNoNote(t *testing.T) {
	for name, closeIt := range map[string]func(e *Engine){
		"evict":   func(e *Engine) { e.Evict("id") },
		"restart": func(e *Engine) { require.NoError(t, e.Restart("id")) },
		"release": func(e *Engine) { require.NoError(t, e.Release("id")) },
	} {
		t.Run(name, func(t *testing.T) {
			p := newLiveProc(t, serveTurns(t))
			e, rec := p.engine(t)
			require.True(t, e.Start("id", t.TempDir(), "hello", false, nil))
			rec.wait(t)
			res, ok := e.residentFor("id")
			require.True(t, ok)
			closeIt(e)
			<-res.c.Done()
			assert.Equal(t, ProcessNone, e.State("id").Process)
			for _, n := range p.store.systemNotes("id") {
				assert.NotContains(t, n, "Claude's process", "the engine's own close was noted")
			}
		})
	}
}

func slicesContain(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// A process that exits cleanly by itself between turns gets the note
// without a reason: "closed" is no reason to show.
func TestProcessCleanExitBetweenTurnsNoteHasNoReason(t *testing.T) {
	p := newLiveProc(t, func(h *process.FakeHandle, dec *json.Decoder, in chan map[string]any) {
		read(dec, in)
		send(t, h, map[string]any{"type": "system", "subtype": "init", "session_id": "s1"})
		result(t, h)
		time.Sleep(20 * time.Millisecond)
		h.FinishOutput()
		h.SignalExit(nil)
	})
	e, rec := p.engine(t)
	require.True(t, e.Start("id", t.TempDir(), "hello", false, nil))
	rec.wait(t)
	want := ProcessExitedNote + "; the next message resumes the conversation"
	eventually(t, "no note for the clean exit", func() bool {
		return slicesContain(p.store.systemNotes("id"), want)
	})
}

// A process warmed for a session that never ran has no conversation to
// resume: when the pool closes it idle, nothing is noted.
func TestWarmedUnusedProcessClosedIdleLeavesNoNote(t *testing.T) {
	p := newLiveProc(t, serveTurns(t))
	e, _ := p.engineWith(t, pool.New(pool.Config{IdleTimeout: 50 * time.Millisecond, SweepInterval: 10 * time.Millisecond}))
	require.NoError(t, e.Open(context.Background(), "id", t.TempDir(), false, nil))
	eventually(t, "the idle process was never closed", func() bool { return e.State("id").Process == ProcessNone })
	time.Sleep(20 * time.Millisecond)
	assert.Empty(t, p.store.systemNotes("id"))
}

// A warmed process that resumes an earlier conversation is noted as usual.
func TestWarmedResumedProcessClosedIdleLeavesANote(t *testing.T) {
	p := newLiveProc(t, serveTurns(t))
	e, _ := p.engineWith(t, pool.New(pool.Config{IdleTimeout: 50 * time.Millisecond, SweepInterval: 10 * time.Millisecond}))
	require.NoError(t, e.Open(context.Background(), "id", t.TempDir(), true, nil))
	eventually(t, "no note for the idle close", func() bool {
		return slicesContain(p.store.systemNotes("id"), ProcessClosedIdleNote)
	})
}
