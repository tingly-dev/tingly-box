package engine

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/tingly-dev/tingly-box/agentboot"
)

// Start claims session id for one turn, records prompt as the user's
// message, marks the session running and runs the turn in the background in
// dir. resume continues the Claude session id (false only on its first
// turn). launch builds the turn's options once the turn starts.
//
// Returns false, recording nothing, if the session already has a turn in
// flight: the claim is atomic, so of two requests for one session arriving
// together exactly one wins.
func (e *Engine) Start(id, dir, prompt string, resume bool, launch Launch) bool {
	_, ok := e.begin(context.Background(), id, dir, prompt, resume, launch, nil)
	return ok
}

// Retry re-runs a failed turn without adding anything to the transcript.
// How it relaunches depends on the failed turn (settleTurn/markTurnOutput):
// output seen means staged work reached the CLI's transcript, so the
// relaunch resumes the same Claude session with
// CLAUDE_CODE_RESUME_INTERRUPTED_TURN and an empty prompt — the CLI replays
// the interrupted turn itself, exactly like the automatic mid-turn recovery.
// No output means the prompt never reached Claude, so the recorded prompt is
// sent again as a fresh turn. It returns false when the session is busy or
// has no failed turn to retry; like Start, the claim is atomic.
func (e *Engine) Retry(id, dir string, launch Launch) bool {
	e.mu.Lock()
	if _, busy := e.runs[id]; busy {
		e.mu.Unlock()
		return false
	}
	failed, ok := e.lastTurn[id]
	if !ok || !failed.failed {
		e.mu.Unlock()
		return false
	}
	delete(e.lastTurn, id)
	turnCtx, cancel := e.turnContext(context.Background(), id)
	done := make(chan struct{})
	e.runs[id] = &run{cancel: cancel, done: done}
	e.mu.Unlock()

	prompt, resume := "", true
	if !failed.outputSeen {
		prompt, resume = failed.prompt, false
	} else if launch != nil {
		base := launch
		launch = func(ctx context.Context) agentboot.ExecutionOptions {
			opts := base(ctx)
			opts.ResumeInterruptedTurn = true
			return opts
		}
	}
	e.store.SetRunning(id)

	go e.runTurn(turnCtx, id, dir, prompt, resume, launch, cancel, done)
	return true
}

// ErrNotInjectable: Inject has nothing to join (no turn in flight on a live
// process), so the message is a new turn for Start.
var ErrNotInjectable = errors.New("no running turn to add the message to")

// ErrAgentReadsBetweenTurns is ErrNotInjectable for a turn that does run, on
// an agent that cannot take input while it works: the host can tell its user
// why the message waits for the next turn.
var ErrAgentReadsBetweenTurns = fmt.Errorf("%w: the agent reads messages only between turns", ErrNotInjectable)

// Inject adds prompt to the turn id has in flight, without ending it:
// Claude takes it up at its next step. The message is recorded as the
// user's. Returns ErrNotInjectable when there is no such turn, for the caller
// to Start one instead.
func (e *Engine) Inject(id, prompt string) error {
	e.mu.Lock()
	_, running := e.runs[id]
	restarting := e.restarting[id]
	e.mu.Unlock()
	res, ok := e.residentFor(id)
	if !running || restarting || !ok {
		return ErrNotInjectable
	}
	ctx, cancel := context.WithTimeout(context.Background(), liveControlTimeout)
	defer cancel()
	if err := res.c.Inject(ctx, prompt); err != nil {
		if errors.Is(err, agentboot.ErrInjectUnsupported) {
			return ErrAgentReadsBetweenTurns
		}
		if errors.Is(err, agentboot.ErrNoTurnInFlight) || errors.Is(err, agentboot.ErrSessionClosed) {
			return ErrNotInjectable
		}
		return err
	}
	e.Touch(id)
	e.store.Append(id, Entry{Role: "user", Content: prompt, Timestamp: time.Now()})
	return nil
}
