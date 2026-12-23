package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/agentboot"
)

// maxPreOutputRetries bounds the automatic relaunch of a first turn that
// failed strictly pre-output; preOutputPause is the fixed wait between
// attempts. Pre-output failures are launch flakes and startup crashes, not
// sustained outages, so a short fixed pause beats a backoff curve.
const (
	maxPreOutputRetries = 2
	preOutputPause      = 500 * time.Millisecond
)

// retryPause waits preOutputPause unless ctx ends first. It reports false
// when the context was canceled — the caller should give up rather than
// start another attempt.
func retryPause(ctx context.Context) bool {
	timer := time.NewTimer(preOutputPause)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// begin claims the session and starts its turn. A non-nil capture makes it a
// compaction (Compact): the prompt is the backend's compaction request, which
// is not recorded as the user's message and is not offered to Retry.
func (e *Engine) begin(ctx context.Context, id, dir, prompt string, resume bool, launch Launch, capture *compactCapture) (*run, bool) {
	turnCtx, cancel := e.turnContext(context.Background(), id)
	done := make(chan struct{})

	e.mu.Lock()
	// A side question may be opening this session's process without a turn.
	// Let it finish (it is short) so the turn joins that process instead of
	// starting a second one on the same session.
	e.waitWhileLocked(func() bool { return e.opening[id] }, 3*time.Second)
	// A configuration refresh may be closing this session's idle process. Let
	// it finish (its close is bounded by the session's grace period) so the
	// message starts on the fresh process instead of being refused as "not
	// sent" with nothing left to wake its queue after the restart.
	e.waitWhileLocked(func() bool { return e.restarting[id] }, agentboot.SessionCloseTimeout+5*time.Second)
	if _, busy := e.runs[id]; busy || e.restarting[id] || ctx.Err() != nil {
		e.mu.Unlock()
		cancel()
		return nil, false
	}
	r := &run{cancel: cancel, done: done, compact: capture}
	e.runs[id] = r
	e.mu.Unlock()

	// Only the winner of the claim records the message, and the session
	// reads as running before this returns: the caller re-reads it right
	// away, and a status still showing the previous turn's outcome would
	// tell the page there is nothing to poll for.
	if capture == nil {
		e.store.Append(id, Entry{Role: "user", Content: prompt, Timestamp: time.Now()})
	}
	e.store.SetRunning(id)
	if capture == nil {
		e.mu.Lock()
		e.lastTurn[id] = lastTurn{prompt: prompt}
		e.mu.Unlock()
	}

	go e.runTurn(turnCtx, id, dir, prompt, resume, launch, cancel, done)
	return r, true
}

// waitWhileLocked holds e.mu and waits until cond is false or limit passes,
// releasing the lock between polls. The caller must hold e.mu on entry and
// gets it back on return.
func (e *Engine) waitWhileLocked(cond func() bool, limit time.Duration) {
	deadline := time.Now().Add(limit)
	for cond() && time.Now().Before(deadline) {
		e.mu.Unlock()
		time.Sleep(10 * time.Millisecond)
		e.mu.Lock()
	}
}

func (e *Engine) runTurn(ctx context.Context, sessionID, projectPath, prompt string, resume bool, launch Launch, cancel context.CancelFunc, done chan struct{}) {
	var end TurnEnd
	defer func() {
		e.mu.Lock()
		if r := e.runs[sessionID]; r != nil && r.done == done {
			r.end = end
		}
		next := e.releaseRun(sessionID)
		e.startSettling(sessionID)
		e.mu.Unlock()
		cancel()
		close(done)
		e.turnEnded(sessionID, end)
		if next != nil {
			e.takeOver(sessionID, next)
		}
		e.finishSettling(sessionID)
	}()

	var opts agentboot.ExecutionOptions
	if launch != nil {
		opts = launch(ctx)
	}
	opts.SessionID = sessionID
	opts.Resume = resume
	opts.PermissionPromptTool = "stdio"

	prompter := e.prompterFor(sessionID, opts.PermissionMode)

	var werr error
	if e.pool != nil {
		var handled bool
		werr, handled = e.runPersistentTurn(ctx, sessionID, projectPath, prompt, opts, prompter)
		if handled && opts.Resume && prompt != "" && ctx.Err() == nil && missingConversation(werr, sessionID) {
			// The session to resume does not exist (never written, deleted,
			// or from another machine). Nothing ran, so start a fresh
			// session with the same prompt instead of failing the thread.
			// An empty prompt means the turn was a recovery launch that had
			// nothing to replay; there is nothing to start fresh with.
			e.Evict(sessionID)
			e.appendSystem(sessionID, "the Claude session to resume no longer exists; starting a new one")
			opts.Resume = false
			werr, handled = e.runPersistentTurn(ctx, sessionID, projectPath, prompt, opts, prompter)
		}
		if handled {
			if errors.Is(werr, errCanceledBeforeLaunch) {
				end.NotStarted, werr = true, ctx.Err()
			}
			if errors.Is(werr, agentboot.ErrTurnInFlight) {
				end.NotSent, werr = true, nil
			}
			end.Err, end.Stopped = e.finishTurn(ctx, sessionID, werr, nil)
			e.settleTurn(sessionID, prompt, end.Err)
			return
		}
		// The fallback started no process either: fall through to the
		// one-shot path, which can still take the prompt.
	}
	if ctx.Err() != nil {
		end.NotStarted = true
		end.Err, end.Stopped = e.finishTurn(ctx, sessionID, ctx.Err(), nil)
		return
	}

	e.mu.Lock()
	if r := e.runs[sessionID]; r != nil && r.done == done {
		r.oneShot.Store(true)
	}
	e.mu.Unlock()
	settled := &settleStore{LifecycleStore: e.store}
	opts.Store = settled
	conv := e.newTranscript()
	sink := func(raw any) { e.record(sessionID, conv, raw) }
	res, werr := e.agent.Run(ctx, agentboot.RunRequest{ProjectPath: projectPath, Prompt: prompt, Opts: opts}, prompter, sink)
	if opts.Resume && prompt != "" && ctx.Err() == nil && missingConversation(werr, sessionID) {
		// See the persistent path above: a resume of a session that is not
		// there reached nothing, so launch it fresh instead of failing.
		e.appendSystem(sessionID, "the Claude session to resume no longer exists; starting a new one")
		opts.Resume = false
		settled = &settleStore{LifecycleStore: e.store}
		opts.Store = settled
		conv = e.newTranscript()
		res, werr = e.agent.Run(ctx, agentboot.RunRequest{ProjectPath: projectPath, Prompt: prompt, Opts: opts}, prompter, sink)
	}
	// A one-shot process exits with its turn, and its background tasks
	// with it.
	e.clearTasks(sessionID)
	end.Err, end.Stopped = e.finishTurn(ctx, sessionID, werr, settled)
	e.settleTurn(sessionID, prompt, end.Err)
	if end.Err != nil {
		// The host may retry this turn: whether output was seen decides
		// between resuming the interrupted turn and re-sending the prompt.
		e.markTurnOutput(sessionID, outputSeen(res))
	}
}

// lastTurn remembers a session's most recent turn for Retry: the prompt it
// ran ("" for a recovery launch), whether it ended in failure, and whether
// the agent produced any output before failing.
type lastTurn struct {
	prompt     string
	failed     bool
	outputSeen bool
}

// settleTurn records the outcome of a turn: a failure arms Retry, a clean
// turn clears the record — there is nothing to retry.
func (e *Engine) settleTurn(id, prompt string, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err == nil {
		delete(e.lastTurn, id)
		return
	}
	if lt, ok := e.lastTurn[id]; ok {
		lt.prompt, lt.failed = prompt, true
		e.lastTurn[id] = lt
	}
}

// markTurnOutput notes whether the failed turn produced any output, the
// gate that decides how Retry relaunches.
func (e *Engine) markTurnOutput(id string, seen bool) {
	e.mu.Lock()
	if lt, ok := e.lastTurn[id]; ok {
		lt.outputSeen = seen
		e.lastTurn[id] = lt
	}
	e.mu.Unlock()
}

// settleStore notes whether the runner recorded a one-shot turn's outcome.
type settleStore struct {
	agentboot.LifecycleStore
	done atomic.Bool
}

func (s *settleStore) SetCompleted(id, response string) bool {
	s.done.Store(true)
	return s.LifecycleStore.SetCompleted(id, response)
}

func (s *settleStore) SetFailed(id, errMsg string) bool {
	s.done.Store(true)
	return s.LifecycleStore.SetFailed(id, errMsg)
}

var errCanceledBeforeLaunch = errors.New("turn canceled before launch")

// missingConversation reports whether err is Claude Code saying the session it
// was told to resume does not exist. The match is deliberately the CLI's exact
// wording and names this session: a loose "session not found" also appears in
// unrelated errors (an OAuth or MCP session, say), whose turn may already have
// had side effects. A turn that could not load this session reached nothing,
// so relaunching it without resume is safe and is the only way a thread whose
// first session was never written can recover.
func missingConversation(err error, sessionID string) bool {
	if err == nil || sessionID == "" {
		return false
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "no conversation found") && strings.Contains(s, strings.ToLower(sessionID))
}

// outputSeen reports whether a one-shot turn produced any stream event before
// failing.
func outputSeen(res *agentboot.Result) bool {
	return res != nil && len(res.Events) > 0
}

// runPersistentTurn drives one turn through a long-lived Claude Code process
// kept in e.pool (.design/agentboot-runtime.md §1): Open-or-Acquire-then-Send,
// with the fallback contract below.
//
// handled=false means nothing was sent to any process yet (Open or the
// pool's own bookkeeping failed before a turn started), so the caller must
// fall back to a fresh one-shot AgentService.Run. handled=true means this
// function drove the turn to completion or failure itself — the caller must
// not retry it one-shot even on error, since side effects may already have
// happened.
//
// Unlike the one-shot path, ExecutionOptions.Store isn't consulted here (the
// persistent path has no Runner-owned lifecycle hook to attach it to), so
// session status transitions are driven directly.
func (e *Engine) runPersistentTurn(ctx context.Context, sessionID, projectPath, prompt string, opts agentboot.ExecutionOptions, prompter agentboot.Prompter) (werr error, handled bool) {
	if ctx.Err() != nil {
		return errCanceledBeforeLaunch, true
	}
	sig := launchSignature(opts)
	want := newLaunchState(opts)
	persistentSession, found := e.pool.Acquire(sessionID)
	res, conducted := e.residentFor(sessionID)
	if found && (!conducted || res.c.Session() != persistentSession) {
		// A pooled process nothing reads from can't be driven safely.
		e.Evict(sessionID)
		found = false
	}
	if found {
		if persistentSession.Status() == agentboot.SessionStateClosing {
			return agentboot.ErrSessionClosed, true
		}
		e.mu.Lock()
		have := res.launch
		e.mu.Unlock()
		if have.sig != sig || !e.applyLive(sessionID, res.c, have, want) {
			// Gateway or profile settings changed since this process
			// started, or a model / permission mode change could not be
			// applied to it live; restart it (Open resumes the same Claude
			// session via opts.Resume).
			e.Evict(sessionID)
			found = false
		}
	}

	if ctx.Err() != nil {
		return errCanceledBeforeLaunch, true
	}
	e.store.SetRunning(sessionID)
	if !found {
		// A first turn that failed strictly pre-output (launch flake,
		// startup crash, network error before the agent produced anything)
		// is safe to relaunch: no output was streamed, no tool ran, and
		// with no output there is no Claude session id to resume — each
		// attempt is a fresh launch of the same prompt. Bounded retries
		// with a short fixed pause. A retry that also fails returns the
		// final error with handled=true (the turn ran on a persistent
		// process) — never falling through to a one-shot re-run; see
		// .design/agentboot-runtime.md §1.
		for attempt := 0; ; attempt++ {
			res, werr = e.openPersistentTurn(ctx, sessionID, projectPath, prompt, opts, want, prompter)
			if werr == nil || ctx.Err() != nil || attempt >= maxPreOutputRetries ||
				!agentboot.PreOutputFailure(werr) || (res != nil && res.c.TurnOutputSeen()) {
				break
			}
			logrus.WithError(werr).Warnf("engine: pre-output failure on session %s's first turn (attempt %d), relaunching", sessionID, attempt+1)
			e.Evict(sessionID)
			e.store.SetRunning(sessionID)
			if !retryPause(ctx) {
				break
			}
		}
		if res == nil {
			// No process ever started (or the pool refused it): the
			// existing fallback contract applies — nothing was sent, so a
			// one-shot turn can still take the message.
			return nil, false
		}
	} else {
		e.mu.Lock()
		res.conversation = true
		e.mu.Unlock()
		_, werr = res.c.RunTurn(ctx, prompt, prompter)
		switch {
		case errors.Is(werr, agentboot.ErrTurnInFlight):
			// Claude started a turn of its own (a background task just
			// finished) a moment before this message; that turn owns the
			// session now.
			// Not a failure of this session: the note says what happened,
			// and the status stays with the turn that is running.
			e.appendSystem(sessionID, NotSentNote)
			return werr, true
		case errors.Is(werr, agentboot.ErrSessionClosed):
			// The process ended before the message reached it: nothing was
			// sent, so a one-shot turn can still take it.
			e.pool.Remove(sessionID)
			return nil, false
		}
	}

	if werr != nil && res.c.Session().Status() == agentboot.SessionStateTerminated {
		// A crash mid-turn: drop the pool's stale bookkeeping now rather
		// than waiting for the next Acquire to self-heal it.
		e.pool.Remove(sessionID)

		// The crash happened with staged work on disk (any output seen
		// means the session reached the transcript): recover it naturally
		// instead of failing the turn. --resume replays the interrupted
		// turn from the transcript — the user's message is never re-sent
		// — and interrupted tool calls are not re-run (CLI-guaranteed).
		// One attempt only: a recovery that also fails surfaces the error.
		if ctx.Err() == nil && agentboot.PreOutputFailure(werr) && res.c.TurnOutputSeen() {
			logrus.WithError(werr).Warnf("engine: session %s crashed mid-turn, resuming the interrupted turn", sessionID)
			recRes, recErr := e.recoverInterruptedTurn(ctx, sessionID, projectPath, opts, want, prompter)
			if recErr == nil {
				werr = nil
				res = recRes
			} else {
				werr = recErr
			}
		}
	} else if werr == nil || res.c.Session().Status() != agentboot.SessionStateTerminated {
		// Not a mid-turn crash (clean turn, or a ResultError on a live
		// session): the session stays pooled — count the activity.
		e.pool.Touch(sessionID)
	}
	if werr == nil {
		e.store.SetCompleted(sessionID, "")
	} else {
		e.store.SetFailed(sessionID, werr.Error())
		// The host may retry this turn: whether output was seen decides
		// between resuming the interrupted turn and re-sending the prompt.
		e.markTurnOutput(sessionID, res.c.TurnOutputSeen())
	}
	return werr, true
}

// recoverInterruptedTurn relaunches a persistent process that crashed
// mid-turn, recovering the interrupted turn instead of failing it. The
// relaunch resumes the same Claude session (the engine pins the Claude
// session id to the engine's own at first launch, so --resume <sessionID>
// finds it) with CLAUDE_CODE_RESUME_INTERRUPTED_TURN set: the CLI replays
// the interrupted turn's prompt from its transcript — the host's prompt is
// empty, injecting no message — and continues it without re-running
// interrupted tool calls.
func (e *Engine) recoverInterruptedTurn(ctx context.Context, sessionID, projectPath string, opts agentboot.ExecutionOptions, want launchState, prompter agentboot.Prompter) (*resident, error) {
	e.Evict(sessionID)
	e.store.SetRunning(sessionID)

	recOpts := opts
	recOpts.Resume = true
	recOpts.ResumeInterruptedTurn = true
	recWant := newLaunchState(recOpts)
	return e.openPersistentTurn(ctx, sessionID, projectPath, "", recOpts, recWant, prompter)
}

// finishTurn applies the two corrections both the one-shot and persistent
// paths need. First, a turn ended by our own Stop is not a failure. The CLI
// process (or, for a persistent session, the whole session —
// RunTurnWithPrompter closes it on ctx cancellation) was stopped from
// outside its own logic, and the session stays resumable. Whichever path
// just ran already recorded the "context canceled" failure, so it is
// corrected here rather than left to read as a real error. Second, a
// one-shot turn that failed before its process started is recorded as
// failed: settled says whether the runner recorded an outcome (nil on the
// persistent path, which always records its own). It returns the turn's
// failure, or stopped for a turn the user stopped.
func (e *Engine) finishTurn(ctx context.Context, sessionID string, werr error, settled *settleStore) (err error, stopped bool) {
	if werr == nil {
		return nil, false
	}
	if e.turnStopped(sessionID) {
		// InterruptTurn asked the agent to stop, so the CLI ends the turn with
		// its own error result; the error is expected, not a failure.
		e.store.SetInterrupted(sessionID)
		e.appendSystem(sessionID, "interrupted; send a message to resume")
		return nil, true
	}
	if context.Cause(ctx) == errTurnIdle {
		werr = errTurnIdle
	} else if ctx.Err() == context.Canceled {
		e.store.SetInterrupted(sessionID)
		e.appendSystem(sessionID, "interrupted; send a message to resume")
		return nil, true
	}
	// The runner records the outcome of any turn whose process started.
	// Unrecorded here means it failed before that (CLI not found, launch
	// spec, transport), which nothing has recorded or shown yet.
	if settled != nil && !settled.done.Load() {
		e.store.SetFailed(sessionID, werr.Error())
		e.appendError(sessionID, werr.Error())
	}
	return werr, false
}

// openPersistentTurn starts a fresh persistent process for sessionID's first
// turn (prompt submitted via Open's InitialInput), registers it with the pool
// and the launch bookkeeping, and awaits the turn. A nil resident means
// nothing was sent — the caller falls back to a one-shot turn.
func (e *Engine) openPersistentTurn(ctx context.Context, sessionID, projectPath, prompt string, opts agentboot.ExecutionOptions, want launchState, prompter agentboot.Prompter) (*resident, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Claim the pool's room first. A process launched without it would be
	// closed again after it had taken the prompt, and with it the session
	// id: the one-shot fallback launching that id next is refused by the
	// CLI ("Session ID … is already in use", exit 1).
	started := e.beginStarting(sessionID)
	if rerr := e.pool.Reserve(ctx, sessionID); rerr != nil {
		started()
		logrus.WithError(rerr).Warnf("engine: no room in the process pool for session %s; running its turn one-shot", sessionID)
		return nil, rerr
	}
	res, err := e.startResident(ctx, sessionID, projectPath, prompt, opts, want)
	started()
	if err != nil {
		return nil, err
	}
	// Restart may have canceled this turn before the resident was registered.
	if ctx.Err() != nil {
		res.cancel()
		closeCtx, cancel := context.WithTimeout(context.Background(), agentboot.SessionCloseTimeout)
		defer cancel()
		_ = res.c.Session().Close(closeCtx)
		<-res.c.Done()
		return res, ctx.Err()
	}
	_, werr := res.c.Await(ctx, prompter)
	return res, werr
}

// launchState is what a resident process runs with: sig is what only a
// restart changes (launchSignature), model, mode and live are what a live
// control request changes.
type launchState struct {
	sig, model, mode string
	// live is the permission rules of the settings file (liveSettings) the
	// process has been given: read at its start, then pushed by applyLive.
	live string
	// refused is the mode and model ("mode\x00model") Claude Code said it
	// cannot run, whose fallback mode the process is in meanwhile. It is
	// asked for again only when the model changes.
	refused string
}

// newLaunchState is the state a process launched with opts runs with, the
// same value a turn compares before it starts one.
func newLaunchState(opts agentboot.ExecutionOptions) launchState {
	return launchState{
		sig:   launchSignature(opts),
		model: opts.Model,
		mode:  opts.PermissionMode,
		live:  liveSettings(opts),
	}
}

// liveControlTimeout bounds applyLive; a process that does not answer in
// this time is restarted instead.
const liveControlTimeout = 5 * time.Second

// liveController is the part of a resident process applyLive drives.
type liveController interface {
	SetModel(ctx context.Context, model string) error
	SetPermissionMode(ctx context.Context, mode string) error
	ApplySettings(ctx context.Context, settings map[string]any) error
}

// applyLive brings res's model and permission mode to want without a
// restart. It reports false if a model or mode change could not be applied,
// in which case the caller restarts the process, which picks them up at
// launch. Permission rules never restart it: a change the process refuses
// waits for its next start, and is tried again with the next turn.
func (e *Engine) applyLive(sessionID string, res liveController, have, want launchState) bool {
	restart, _ := e.applyLaunchLive(sessionID, res, have, want)
	return !restart
}

// applyLaunchLive is applyLive for callers that also need to know whether the
// permission-rule layer was refused: restart says a model or mode change
// could not be applied live (only a new process can), rulesRefused says the
// process declined the layer for permissions / autoMode (it stays, and its
// next start reads them from the settings file instead).
func (e *Engine) applyLaunchLive(sessionID string, res liveController, have, want launchState) (restart, rulesRefused bool) {
	if have.model == want.model && have.mode == want.mode && have.live == want.live {
		return false, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), liveControlTimeout)
	defer cancel()
	if have.live != want.live {
		if err := res.ApplySettings(ctx, liveDelta(have.live, want.live)); err != nil {
			logrus.WithError(err).WithField("session_id", sessionID).Warn("engine: permission rules not applied to the running process; they take effect when it next starts")
			rulesRefused = true
		} else {
			have.live = want.live
			e.setLaunch(sessionID, have)
		}
	}
	if have.model != want.model {
		if err := res.SetModel(ctx, want.model); err != nil {
			logrus.WithError(err).WithField("session_id", sessionID).Warn("engine: model not changed live; the process has to restart")
			return true, rulesRefused
		}
		have.model = want.model
		e.setLaunch(sessionID, have)
	}
	if have.mode != want.mode {
		// An empty mode means the launch default, which a live process
		// cannot be told to go back to by name.
		if want.mode == "" {
			return true, rulesRefused
		}
		if have.refused == refusal(want) {
			return false, rulesRefused
		}
		if err := res.SetPermissionMode(ctx, want.mode); err != nil {
			// A mode this model cannot have is no reason to restart: the
			// restart would come up in default mode, and end the process's
			// background tasks.
			if !modeUnavailable(err) || !e.fallBack(sessionID, res, have, want) {
				logrus.WithError(err).WithField("session_id", sessionID).Warn("engine: permission mode not changed live; the process has to restart")
				return true, rulesRefused
			}
			return false, rulesRefused
		}
		have.mode = want.mode
		e.setLaunch(sessionID, have)
	}
	return false, rulesRefused
}

// modeFallback is the mode a thread runs in when the one it asked for cannot
// be had. Claude Code's own answer to an auto mode the model does not have
// is default mode, which asks for every edit; acceptEdits is the closest
// mode that does not.
var modeFallback = map[string]string{"auto": "acceptEdits"}

func refusal(st launchState) string { return st.mode + "\x00" + st.model }

// modeUnavailable reports whether err is Claude Code saying the mode cannot
// be had on this process ("auto mode unavailable for this model").
func modeUnavailable(err error) bool {
	var rejected *agentboot.ControlRejectedError
	return errors.As(err, &rejected) && strings.Contains(rejected.Message, "unavailable")
}

// fallBack moves res from the mode want asked for to its fallback and
// remembers that, so the thread's transcript says why it prompts more than
// its setting suggests. It reports false if there is no fallback or it could
// not be set.
func (e *Engine) fallBack(sessionID string, res liveController, have, want launchState) bool {
	fb, ok := modeFallback[want.mode]
	if !ok {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), liveControlTimeout)
	defer cancel()
	if err := res.SetPermissionMode(ctx, fb); err != nil {
		return false
	}
	have.mode, have.refused = fb, refusal(want)
	e.setLaunch(sessionID, have)
	note := want.mode + " mode is not available here (the model does not support it, or settings turn it off)"
	if want.model != "" {
		note = want.mode + " mode is not available here (model " + want.model + " does not support it, or settings turn it off)"
	}
	e.appendSystem(sessionID, note+": running in "+fb+" instead")
	return true
}

// checkInitMode compares the mode a turn's init message reports with the one
// the process was asked for. Claude Code starts an auto mode it cannot have
// in default mode without a word; it is moved to the fallback mode.
func (e *Engine) checkInitMode(sessionID string, conv agentboot.Transcript, raw any) {
	got, ok := conv.InitMode(raw)
	if !ok {
		return
	}
	e.mu.Lock()
	r := e.residents[sessionID]
	var have launchState
	if r != nil {
		have = r.launch
	}
	e.mu.Unlock()
	if r == nil || got != "default" || have.refused != "" || modeFallback[have.mode] == "" {
		return
	}
	// A control request waits for the reader this is called from.
	go e.fallBack(sessionID, r.c, have, have)
}

// setLaunch records st as what sessionID's resident process runs with. A
// session with no resident has nothing to record it on: its next process
// starts from its own launch options.
func (e *Engine) setLaunch(sessionID string, st launchState) {
	e.mu.Lock()
	if r := e.residents[sessionID]; r != nil {
		r.launch = st
	}
	e.mu.Unlock()
}

// forgetLaunch drops what sessionID's resident process was recorded to run
// with, once the engine has closed it: if its reader has not yet let it go,
// a late line must not act on the settings of a process that is gone.
func (e *Engine) forgetLaunch(sessionID string) {
	e.setLaunch(sessionID, launchState{})
}

// liveSettingsKeys are the top-level settings keys a running process takes
// without a restart, through an apply_flag_settings control request: the
// permission rules. The rest of a settings file (env, model, hooks, ...) is
// read once when the process starts.
var liveSettingsKeys = []string{"permissions", "autoMode"}

// splitSettings reads the settings file at path and separates the permission
// rules a running process takes live from the rest. rest is what only a
// restart changes: the file's other keys as canonical JSON, or its raw bytes
// when it is not a JSON object (nil if it cannot be read). live is the rules as
// canonical JSON, "" if there are none.
func splitSettings(path string) (rest []byte, live string) {
	if path == "" {
		return nil, ""
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, ""
	}
	var doc map[string]json.RawMessage
	if json.Unmarshal(raw, &doc) != nil {
		return raw, ""
	}
	rules := map[string]json.RawMessage{}
	for _, k := range liveSettingsKeys {
		if v, ok := doc[k]; ok {
			rules[k] = v
			delete(doc, k)
		}
	}
	rest, _ = json.Marshal(doc)
	if len(rules) > 0 {
		b, _ := json.Marshal(rules)
		live = string(b)
	}
	return rest, live
}

// liveSettings is the permission rules of opts' settings file, as a running
// process takes them live ("" if there are none). The process reads the file
// only at its start, so this is what it has been given once it started, and
// what applyLive pushes when it changes.
func liveSettings(opts agentboot.ExecutionOptions) string {
	_, live := splitSettings(opts.SettingsPath)
	return live
}

// refreshLive is RefreshSettings for the process ctl controls.
func (e *Engine) refreshLive(ctx context.Context, id string, ctl liveController, path string) error {
	e.mu.Lock()
	var have launchState
	r, known := e.residents[id]
	if known {
		have = r.launch
	}
	e.mu.Unlock()
	want := liveSettings(agentboot.ExecutionOptions{SettingsPath: path})
	if !known || have.live == want {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, liveControlTimeout)
	defer cancel()
	if err := ctl.ApplySettings(ctx, liveDelta(have.live, want)); err != nil {
		return err
	}
	have.live = want
	e.setLaunch(id, have)
	return nil
}

// liveDelta is the settings to send to take a process from have to want
// (both from liveSettings). A key replaces what was sent for it before, and a
// key that is gone is sent empty. The process keeps the rules it started
// with underneath, so a rule that was in its file at start cannot be taken
// back before it restarts.
func liveDelta(have, want string) map[string]any {
	parse := func(s string) map[string]json.RawMessage {
		m := map[string]json.RawMessage{}
		_ = json.Unmarshal([]byte(s), &m)
		return m
	}
	h, w := parse(have), parse(want)
	out := map[string]any{}
	for k, v := range w {
		out[k] = v
	}
	for k := range h {
		if _, still := w[k]; !still {
			out[k] = map[string]any{}
		}
	}
	return out
}

// launchSignature captures the launch-time settings a persistent process
// cannot change once started. Model, permission mode and the settings file's
// permission rules are not in it: they are changed live (applyLive), and a
// change to them must never restart a process that may be running background
// tasks. Env is sorted because hosts often build it from a map. A settings
// file keeps its path when its content is edited (a profile, say), so the
// rest of its content is part of the signature, not just the path.
func launchSignature(opts agentboot.ExecutionOptions) string {
	env := append([]string(nil), opts.Env...)
	sort.Strings(env)
	settings := opts.SettingsPath
	if rest, _ := splitSettings(settings); rest != nil {
		sum := sha256.Sum256(rest)
		settings += "@" + hex.EncodeToString(sum[:])
	}
	mcpConfig, _ := json.Marshal(opts.MCPServers)
	if opts.MCPConfigPath != "" {
		if b, err := os.ReadFile(opts.MCPConfigPath); err == nil {
			mcpConfig = append(mcpConfig, b...)
		}
	}
	for _, path := range opts.AdditionalMCPConfigPaths {
		mcpConfig = append(mcpConfig, 0)
		mcpConfig = append(mcpConfig, path...)
		if b, err := os.ReadFile(path); err == nil {
			sum := sha256.Sum256(b)
			mcpConfig = append(mcpConfig, sum[:]...)
		}
	}
	mcpHash := sha256.Sum256(mcpConfig)
	// A changed sandbox (turned on or off, other mounts) needs a new process.
	sandbox, _ := json.Marshal(opts.Sandbox)
	suggest := ""
	if opts.PromptSuggestions {
		suggest = "suggest"
	}
	// A recovery launch differs from an ordinary one, as it did when the
	// request travelled in Env: the next ordinary turn relaunches.
	if opts.ResumeInterruptedTurn {
		suggest += "\x00resume-interrupted"
	}
	// Launch-time, as it was when it travelled in Env (ENABLE_TOOL_SEARCH).
	if opts.EagerHostTools {
		suggest += "\x00eager-host-tools"
	}
	// Extra directories are read at launch (their skills load then). None
	// keeps the signature a process started before they existed.
	if len(opts.AddDirs) > 0 {
		suggest += "\x00add-dirs\x00" + strings.Join(opts.AddDirs, "\x00")
	}
	// A replaced system prompt is read once, at launch. Only a host that sets
	// one on purpose (the Projects coordinator, edited by the user) has one,
	// and it stays the same from turn to turn.
	// The output style ends the system prompt, so it is read at launch too;
	// none keeps the signature a process started before it had.
	promptText := opts.CustomSystemPrompt
	if opts.OutputStyle != "" {
		promptText += "\x00" + opts.OutputStyle
	}
	prompt := sha256.Sum256([]byte(promptText))
	return opts.Entrypoint + "\x00" + suggest + "\x00" + settings + "\x00" + opts.Effort + "\x00" + strings.Join(env, "\x00") + "\x00" + hex.EncodeToString(mcpHash[:]) + "\x00" + string(sandbox) + "\x00" + hex.EncodeToString(prompt[:])
}
