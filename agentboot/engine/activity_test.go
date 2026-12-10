package engine

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/tingly-dev/tingly-box/agentboot"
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

type slowHost struct{ answer chan bool }

func (h slowHost) OnApproval(context.Context, agentboot.ApprovalRequestEvent) (agentboot.ApprovalResponse, error) {
	return agentboot.ApprovalResponse{Approved: <-h.answer}, nil
}
func (h slowHost) OnAsk(context.Context, agentboot.AskRequestEvent) (agentboot.AskResponse, error) {
	return agentboot.AskResponse{}, nil
}

// A host prompter (Projects) holds the approval itself; the turn is waiting
// on the user then, not silent.
func TestTurnIdle_HostPrompterWaitIsNotSilence(t *testing.T) {
	host := slowHost{answer: make(chan bool)}
	rec := recorder{ends: make(chan TurnEnd, 4)}
	a := &enginetest.Agent{Script: func(turn *enginetest.Turn) error {
		resp, err := turn.Approve("r1", "Bash", map[string]any{"command": "ls"})
		if err != nil {
			return err
		}
		if !resp.Approved {
			return errors.New("denied")
		}
		return nil
	}}
	e := New(Config{Agent: a.Service(), Store: newMemStore(), TurnIdleTimeout: 100 * time.Millisecond,
		Prompter:  func(string) agentboot.Prompter { return host },
		OnTurnEnd: func(_ string, end TurnEnd) { rec.ends <- end }})
	t.Cleanup(func() { e.Shutdown(context.Background()) })
	e.Start("s1", t.TempDir(), "go", false, nil)
	time.Sleep(500 * time.Millisecond)
	if !e.Busy("s1") {
		t.Fatal("turn waiting on the host's approval was cancelled")
	}
	host.answer <- true
	if end := rec.wait(t); end.Err != nil {
		t.Fatalf("turn: %+v", end)
	}
}

// Answering a long-held approval is activity at the moment the wait stops
// counting: the idle watchdog must never see a gap with neither, or the turn
// is cancelled right after the user answers.
func TestTurnIdle_AnswerIsActivityWhenTheWaitEnds(t *testing.T) {
	const limit = 100 * time.Millisecond
	e := New(Config{Store: newMemStore(), TurnIdleTimeout: limit})
	// The wait started long ago.
	e.TouchAt("s1", time.Now().Add(-time.Hour))
	var idleAtRelease bool
	e.promptReleased = func(id string) { idleAtRelease = e.idle(id, limit) }

	host := slowHost{answer: make(chan bool, 1)}
	host.answer <- true
	p := countingPrompter{e: e, id: "s1", inner: host}
	if _, err := p.OnApproval(context.Background(), agentboot.ApprovalRequestEvent{}); err != nil {
		t.Fatal(err)
	}
	if idleAtRelease {
		t.Fatal("the watchdog saw the session idle the moment the answer arrived")
	}
}
