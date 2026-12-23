package engine

import (
	"context"
	"errors"
	"sync"

	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/agentboot/pool"
)

// compactCapture collects what the backend reports about the compaction a
// Compact call started.
type compactCapture struct {
	mu     sync.Mutex
	events []agentboot.CompactEvent
}

func (c *compactCapture) add(ev agentboot.CompactEvent) {
	c.mu.Lock()
	c.events = append(c.events, ev)
	c.mu.Unlock()
}

// outcome reads the finished turn's compaction events.
func (c *compactCapture) outcome() (agentboot.CompactResult, error, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, ev := range c.events {
		switch ev.Phase {
		case agentboot.CompactFailed:
			return agentboot.CompactResult{}, &agentboot.CompactFailedError{Reason: ev.Reason}, true
		case agentboot.CompactDone:
			return ev.Result, nil, true
		}
	}
	return agentboot.CompactResult{}, nil, false
}

// Compact compacts session id's conversation and returns what the backend
// reports of it. It claims the session like Start does (ErrBusy if a turn is
// in flight), runs the compaction as one turn in dir through the same
// process the session's other turns use, records the outcome as KindCompact
// entries and returns when the turn ends. Cancelling ctx stops it. The
// session must already have a conversation to resume.
//
// Errors: [agentboot.ErrCompactUnsupported] (the backend cannot compact),
// *[agentboot.CompactFailedError] (it declined), the turn's own failure,
// ErrBusy (a turn was running: nothing was started) or ErrNotSent (the agent
// began a turn first; OnTurnEnd reported it with NotSent).
func (e *Engine) Compact(ctx context.Context, id, dir, instructions string, launch Launch) (agentboot.CompactResult, error) {
	prompt, err := e.agent.CompactPrompt("", instructions)
	if err != nil {
		return agentboot.CompactResult{}, err
	}
	capture := &compactCapture{}
	r, ok := e.begin(ctx, id, dir, prompt, true, launch, capture)
	if !ok {
		return agentboot.CompactResult{}, ErrBusy
	}
	select {
	case <-r.done:
	case <-ctx.Done():
		e.Stop(id)
		<-r.done
	}
	e.mu.Lock()
	end := r.end
	e.mu.Unlock()
	switch {
	case end.Err != nil:
		return agentboot.CompactResult{}, end.Err
	case end.NotSent:
		return agentboot.CompactResult{}, ErrNotSent
	case end.Stopped:
		return agentboot.CompactResult{}, context.Canceled
	}
	res, err, reported := capture.outcome()
	if !reported {
		return agentboot.CompactResult{}, errors.New("engine: the turn ended without a compaction outcome")
	}
	return res, err
}

// ContextUsage asks session id's live process how full its context is.
// A session with no process returns [agentboot.ErrNoProcess]; the host then
// falls back to the figure its last turn recorded.
func (e *Engine) ContextUsage(ctx context.Context, id string) (agentboot.ContextUsage, error) {
	res, ok := e.residentFor(id)
	if !ok {
		return agentboot.ContextUsage{}, agentboot.ErrNoProcess
	}
	ctx, cancel := context.WithTimeout(ctx, liveControlTimeout)
	defer cancel()
	return res.c.ContextUsage(ctx)
}

// SideQuestion asks session id's conversation a one-off question off the
// record: no turn is started, nothing goes into the transcript, no tool runs
// and the session's prompt cache is reused. It may be called while a turn
// runs and does not disturb it.
//
// The session's process is normally resident. When it is not — evicted after
// going idle, or gone after a host restart — and resume is set, a process is
// opened for the session (--resume) without a turn and left resident, so the
// next message reuses it. dir and launch build that process exactly as a turn
// would. A session that has never run returns [agentboot.ErrNoProcess];
// canceling ctx withdraws the question from the agent.
func (e *Engine) SideQuestion(ctx context.Context, id, dir, question string, resume bool, launch Launch) (agentboot.SideQuestionAnswer, error) {
	if res, ok := e.residentFor(id); ok {
		return res.c.SideQuestion(ctx, question)
	}
	if !resume || e.pool == nil {
		return agentboot.SideQuestionAnswer{}, agentboot.ErrNoProcess
	}
	// Opening a process only to learn the agent has no side question would
	// cost a launch: ask what it declares first.
	if !e.Support(ctx).Has(agentboot.ControlSideQuestion) {
		return agentboot.SideQuestionAnswer{}, agentboot.ErrSideQuestionUnsupported
	}

	res, err := e.openIdle(ctx, id, dir, resume, launch)
	if errors.Is(err, ErrBusy) {
		// A turn is starting its own process; its resident will appear, but
		// this call must not race it. The host can ask again in a moment.
		return agentboot.SideQuestionAnswer{}, agentboot.ErrNoProcess
	}
	if err != nil {
		return agentboot.SideQuestionAnswer{}, err
	}
	return res.c.SideQuestion(ctx, question)
}

// openIdle returns id's resident process, opening one without a turn when
// there is none (Open, SideQuestion). ErrBusy: a turn is starting its own.
// The caller has checked that there is a pool.
func (e *Engine) openIdle(ctx context.Context, id, dir string, resume bool, launch Launch) (*resident, error) {
	e.sideMu.Lock()
	defer e.sideMu.Unlock()
	if res, ok := e.residentFor(id); ok {
		return res, nil
	}
	e.mu.Lock()
	if e.runs[id] != nil || e.restarting[id] {
		e.mu.Unlock()
		return nil, ErrBusy
	}
	e.opening[id] = true
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		delete(e.opening, id)
		e.mu.Unlock()
	}()

	var opts agentboot.ExecutionOptions
	if launch != nil {
		opts = launch(ctx)
	}
	want := newLaunchState(opts)
	return e.openResident(ctx, id, dir, resume, opts, want)
}

// openResident starts a persistent process for session id without submitting
// a turn, registers it with the pool and returns its conductor. The session
// is Idle: a later message joins it as a normal turn.
func (e *Engine) openResident(ctx context.Context, id, dir string, resume bool, opts agentboot.ExecutionOptions, want launchState) (*resident, error) {
	opts.SessionID = id
	opts.Resume = resume
	opts.NoInitialTurn = true
	opts.PermissionPromptTool = "stdio"
	// Claim the pool's room before launching, as openPersistentTurn does.
	defer e.beginStarting(id)()
	if rerr := e.pool.Reserve(ctx, id); rerr != nil {
		if errors.Is(rerr, pool.ErrKeyAlreadyOpen) {
			// Another opener got there first; use its process.
			if res, ok := e.residentFor(id); ok {
				return res, nil
			}
		}
		return nil, rerr
	}
	res, err := e.startResident(ctx, id, dir, "", opts, want)
	if errors.Is(err, pool.ErrKeyAlreadyOpen) {
		// Another opener won the race; use its process.
		if res, ok := e.residentFor(id); ok {
			return res, nil
		}
	}
	return res, err
}

// Stop cancels id's in-flight turn, if any, and returns a channel closed
// once it has exited. The session stays resumable. Returns false if there
// was no turn to stop.
func (e *Engine) Stop(id string) (<-chan struct{}, bool) {
	r, w := e.claimStop(id)
	if r == nil {
		return nil, false
	}
	r.cancel()
	if w != nil {
		// Claude's own turn waiting to take the run over is stopped too.
		w.cancel()
	}
	if r.unsolicited || w != nil {
		if res, ok := e.residentFor(id); ok {
			ctx, cancel := context.WithTimeout(context.Background(), agentboot.SessionCloseTimeout)
			defer cancel()
			_ = res.c.Interrupt(ctx)
		}
	}
	return r.done, true
}

// claimStop marks id's in-flight run — and the agent's own turn waiting to
// take it over — as stopped, returning them; nil when there is no turn.
func (e *Engine) claimStop(id string) (*run, *run) {
	e.mu.Lock()
	defer e.mu.Unlock()
	r := e.runs[id]
	if r == nil {
		return nil, nil
	}
	r.stopped.Store(true)
	w := e.waiting[id]
	if w != nil {
		w.stopped.Store(true)
	}
	return r, w
}

// StopTask stops one of id's background tasks. Claude Code reports the
// outcome through its own events (the task's "stopped" notification).
func (e *Engine) StopTask(ctx context.Context, id, taskID string) error {
	if !e.isLive(id, taskID) {
		return ErrTaskNotRunning
	}
	res, ok := e.residentFor(id)
	if !ok {
		return ErrTaskNotRunning
	}
	return res.c.StopTask(ctx, taskID)
}

// RefreshSettings sends session id's resident process the live part (the
// permission rules) of the settings file at path now, as the next turn would,
// so a rule added mid-turn holds from the process's next tool call. Nothing is
// sent when no process is resident or nothing changed; on an error the next
// turn sends it as usual.
func (e *Engine) RefreshSettings(ctx context.Context, id, path string) error {
	res, ok := e.residentFor(id)
	if !ok {
		return nil
	}
	return e.refreshLive(ctx, id, res.c, path)
}

// Support reports what the engine's agent offers beyond the core (its
// optional controls and events); empty when it cannot say.
func (e *Engine) Support(ctx context.Context) agentboot.Support {
	if e.agent == nil {
		return agentboot.Support{}
	}
	s, err := e.agent.Support(ctx, "")
	if err != nil {
		return agentboot.Support{}
	}
	return s
}
