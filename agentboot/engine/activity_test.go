package engine

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/tingly-dev/tingly-box/agentboot/engine/enginetest"
)

func idleEngine(t *testing.T, limit time.Duration, script func(*enginetest.Turn) error) (*Engine, recorder) {
	t.Helper()
	rec := recorder{ends: make(chan TurnEnd, 4)}
	a := &enginetest.Agent{Script: script}
	e := New(Config{Agent: a.Service(), Store: newMemStore(), TurnIdleTimeout: limit,
		OnTurnEnd: func(_ string, end TurnEnd) { rec.ends <- end }})
	t.Cleanup(func() { e.Shutdown(context.Background()) })
	return e, rec
}

// A turn that keeps showing signs of life runs past the idle window: the
// limit is silence, not wall clock.
func TestTurnIdle_ActiveTurnOutlivesTheWindow(t *testing.T) {
	e, rec := idleEngine(t, 200*time.Millisecond, func(turn *enginetest.Turn) error {
		for i := 0; i < 12; i++ { // 600ms in total, three windows
			turn.Say("working", 1, 1)
			time.Sleep(50 * time.Millisecond)
		}
		return nil
	})
	e.Start("s1", t.TempDir(), "go", false, nil)
	if end := rec.wait(t); end.Err != nil || end.Stopped {
		t.Fatalf("active turn was cut off: %+v", end)
	}
}

// A turn silent for a whole window is given up on, as a failure (not as a
// user's stop).
func TestTurnIdle_SilentTurnFails(t *testing.T) {
	e, rec := idleEngine(t, 150*time.Millisecond, func(turn *enginetest.Turn) error {
		<-turn.Ctx.Done()
		return turn.Ctx.Err()
	})
	e.Start("s1", t.TempDir(), "go", false, nil)
	end := rec.wait(t)
	if !errors.Is(end.Err, errTurnIdle) || end.Stopped {
		t.Fatalf("silent turn: %+v, want errTurnIdle", end)
	}
}

// A turn waiting for the user's answer is not silent.
func TestTurnIdle_WaitingForApprovalIsNotSilence(t *testing.T) {
	e, rec := idleEngine(t, 100*time.Millisecond, func(turn *enginetest.Turn) error {
		resp, err := turn.Approve("r1", "Bash", map[string]any{"command": "ls"})
		if err != nil {
			return err
		}
		if !resp.Approved {
			return errors.New("denied")
		}
		return nil
	})
	e.Start("s1", t.TempDir(), "go", false, nil)
	deadline := time.Now().Add(3 * time.Second)
	for !e.AwaitingInput("s1") && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(400 * time.Millisecond) // four windows
	if !e.Busy("s1") {
		t.Fatal("turn waiting for approval was cancelled")
	}
	if err := e.Respond("s1", "r1", true, ""); err != nil {
		t.Fatal(err)
	}
	if end := rec.wait(t); end.Err != nil {
		t.Fatalf("turn: %+v", end)
	}
}
