package engine

import (
	"context"

	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/agentboot"
)

// ConfigRefresh says what [Engine.RefreshConfig] did to a session.
type ConfigRefresh string

const (
	// ConfigNoProcess: the session has no resident process, so the next turn
	// (or Open) starts one with the new configuration; nothing to change.
	ConfigNoProcess ConfigRefresh = "no-process"
	// ConfigUnchanged: the process already runs the configuration it was given.
	ConfigUnchanged ConfigRefresh = "unchanged"
	// ConfigApplied: the changes a live control can carry (model, permission
	// mode, permission rules) were pushed; the process stays up.
	ConfigApplied ConfigRefresh = "applied"
	// ConfigRestartPending: a launch-time setting changed, or a control was
	// refused, and the process cannot be restarted now without losing work
	// (a turn is in flight, or background tasks run). The next turn restarts
	// it as usual, resuming the same conversation.
	ConfigRestartPending ConfigRefresh = "restart-pending"
	// ConfigRestarted: the process was idle with no background work, so it was
	// closed now; its next turn opens a fresh process with --resume.
	ConfigRestarted ConfigRefresh = "restarted"
)

// RefreshConfig brings session id's resident process to the configuration in
// opts without starting a turn. It is the "follow the configuration" path: a
// host that notices its agent configuration changed (a profile, the gateway
// or an applied Claude Code setting) calls it for each resident session,
// instead of waiting for that session's next turn.
//
// The live controls apply to every state: permission rules take effect from
// the process's next tool call, the permission mode immediately, the model
// from the next turn. A change only a fresh process can pick up (env, MCP,
// the rest of the settings file, the system prompt, sandbox) closes the
// process only when nothing would be lost — it is idle, with no background
// task; otherwise the next turn's launch-signature check restarts it.
//
// A backend that does not carry a control refuses it (the same capability
// table [agentboot.Support] reports), and that is treated as "only a restart
// can apply it" rather than retried.
func (e *Engine) RefreshConfig(id string, opts agentboot.ExecutionOptions) (ConfigRefresh, error) {
	res, ok := e.residentFor(id)
	if !ok {
		return ConfigNoProcess, nil
	}
	e.mu.Lock()
	have := res.launch
	e.mu.Unlock()

	want := launchState{
		sig:   launchSignature(opts),
		model: opts.Model,
		mode:  opts.PermissionMode,
		live:  liveSettings(opts),
	}
	if have.sig == want.sig && have.model == want.model && have.mode == want.mode && have.live == want.live {
		return ConfigUnchanged, nil
	}

	restart, rulesRefused := e.applyLaunchLive(id, res.c, have, want)
	if !restart && have.sig == want.sig {
		// A refused permission-rule push is not a restart reason: the process
		// keeps running, the rules wait for its next natural start and the
		// next turn tries again (message-channel.md).
		if rulesRefused {
			logrus.WithField("session_id", id).Info("engine: permission rules not applied live; they wait for the process's next start")
		}
		return ConfigApplied, nil
	}

	// A launch-time setting changed, or a control the process needs refused:
	// only a new process picks it up. Close this one now if that costs no
	// work; otherwise leave it and let the next turn's signature check do it.
	e.mu.Lock()
	busy := e.restarting[id] || e.runs[id] != nil || e.starting[id] > 0 ||
		e.opening[id] || e.settling[id] > 0 || len(e.live[id]) > 0
	if busy {
		e.mu.Unlock()
		return ConfigRestartPending, nil
	}
	e.restarting[id] = true
	resident := e.residents[id]
	e.markClosedByEngine(id)
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		delete(e.restarting, id)
		e.mu.Unlock()
	}()

	if resident != nil {
		ctx, cancel := context.WithTimeout(context.Background(), agentboot.SessionCloseTimeout)
		defer cancel()
		resident.cancel()
		if err := resident.c.Session().Close(ctx); err != nil {
			return ConfigRestartPending, err
		}
		select {
		case <-resident.c.Done():
		case <-ctx.Done():
			return ConfigRestartPending, ctx.Err()
		}
	}
	if e.pool != nil {
		e.pool.Remove(id)
	}
	e.forgetLaunch(id)
	return ConfigRestarted, nil
}

// turnStopped reports whether session id's in-flight turn was stopped by
// [Engine.InterruptTurn] (or another caller that set the run's stopped flag).
func (e *Engine) turnStopped(sessionID string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	r := e.runs[sessionID]
	return r != nil && r.stopped.Load()
}

// InterruptTurn stops session id's in-flight turn with the agent's interrupt
// control and waits, up to ctx, for the turn to end. The process and its
// background tasks stay; a turn that has not ended when ctx expires keeps
// ending in the background. It never closes the process — that is what
// [Engine.Restart] is for.
//
// It reports whether a turn was ended before ctx; false also means there was
// no turn in flight. Canceling a one-shot turn (a process of its own, no
// resident to interrupt) still cancels it, since that process lives with its
// turn.
func (e *Engine) InterruptTurn(ctx context.Context, id string) (bool, error) {
	done, ok := e.BeginInterrupt(id)
	if !ok {
		return false, nil
	}
	select {
	case <-done:
		return true, nil
	case <-ctx.Done():
		return false, nil
	}
}

// BeginInterrupt asks session id's in-flight turn to end and returns a
// channel closed when it has. The ask itself is synchronous — the agent gets
// the interrupt (or a one-shot turn is canceled) before this returns — so a
// caller that only has an async completion channel still sees the stop take
// effect at once. A session with no turn in flight reports false and a nil
// channel.
func (e *Engine) BeginInterrupt(id string) (<-chan struct{}, bool) {
	e.mu.Lock()
	r, ok := e.runs[id]
	w := e.waiting[id]
	e.mu.Unlock()
	if !ok {
		return nil, false
	}
	r.stopped.Store(true)
	if w != nil {
		w.stopped.Store(true)
	}
	res, resident := e.residentFor(id)
	if resident && res.c.Session().Status() == agentboot.SessionStateRunning {
		// The agent ends the turn itself and reports the result; anything the
		// process holds — background tasks, subagents — survives.
		if err := res.c.Interrupt(context.Background()); err == nil {
			if w != nil {
				w.cancel()
			}
			return r.done, true
		}
	}
	// Either the process has no turn in flight yet (the message is still being
	// launched, so Interrupt would be a no-op) or the agent refused it: cancel
	// the turn. A turn not yet sent aborts on the way in; a resident that is
	// just getting its prompt then takes the conductor's interrupt, and a
	// one-shot process exits with its turn. The resident process itself is
	// never closed here.
	r.cancel()
	if w != nil {
		w.cancel()
	}
	return r.done, true
}
