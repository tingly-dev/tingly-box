package agentboot

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tingly-dev/tingly-box/agentboot/process"
	"github.com/tingly-dev/tingly-box/agentboot/protocol"
)

// Sentinel errors returned by [PersistentSession.Send] / [PersistentSession.Respond].
var (
	// ErrTurnInFlight is returned by Send when a previous turn hasn't
	// reached its terminal event yet.
	ErrTurnInFlight = errors.New("agentboot: a turn is already in flight on this session")

	// ErrSessionClosed is returned by Send/Respond once Close has been
	// called or the underlying process has terminated.
	ErrSessionClosed = errors.New("agentboot: persistent session closed")

	// ErrNoTurnInFlight is returned by Inject when the session is Idle:
	// there is no turn to join, so the message is a new turn for Send.
	ErrNoTurnInFlight = errors.New("agentboot: no turn in flight to inject into")
)

// ControlTimeout bounds how long [PersistentSession.SetModel] and
// [PersistentSession.SetPermissionMode] wait for the agent's answer.
const ControlTimeout = 10 * time.Second

// SideQuestionTimeout bounds a side question: its answer is a model call,
// which a long context can take a while to produce.
const SideQuestionTimeout = 2 * time.Minute

// PersistentSession is a long-lived, multi-turn counterpart to
// [ExecutionHandle]: one underlying agent process stays alive across
// multiple Send calls instead of exiting after a single turn. See
// .design/agentboot-runtime.md §1 for the design this implements.
//
// Lifecycle:
//  1. [Runner.Open] starts the process, submits its prompt as the first
//     turn, and returns a PersistentSession already in the Running state.
//  2. Events() delivers MessageEvent/ApprovalRequestEvent/AskRequestEvent
//     for the in-flight turn, exactly like ExecutionHandle, followed by
//     exactly one TurnCompleteEvent when that turn's terminal result
//     arrives. The session returns to Idle — Events() stays open.
//  3. Send submits the next user turn from Idle, moving back to Running.
//  4. Close ends the session: stdin is closed, a grace period lets the
//     process exit on its own, then it is killed if it hasn't. A final
//     SessionStateEvent{Terminated} is emitted and Events() closes. An
//     unexpected process exit or protocol error reaches the same terminal
//     state and event without a Close call.
//
// Concurrency:
//   - Events() may be consumed by exactly one goroutine.
//   - Send / Respond / Close / Status are safe to call concurrently from
//     any goroutine. Send while a turn is in flight returns
//     ErrTurnInFlight; any call after Close/termination returns
//     ErrSessionClosed.
type PersistentSession interface {
	// Send submits the next user turn on the session's single running
	// process. Returns ErrTurnInFlight if a turn is already running, or
	// ErrSessionClosed once Close has been called or the process has
	// terminated.
	Send(ctx context.Context, prompt string) error

	// Events is the ordered, agent-neutral stream for the session's whole
	// lifetime: the [ExecutionHandle] StreamEvent set, plus
	// TurnCompleteEvent and SessionStateEvent.
	Events() <-chan StreamEvent

	// Inject adds a user message to the turn in flight without ending it:
	// the agent queues it and takes it up at its next step (for Claude Code,
	// after the current tool call), so it shapes the rest of this turn. The
	// turn still ends with one TurnCompleteEvent. Returns ErrNoTurnInFlight
	// when Idle (use Send) and ErrSessionClosed once closed. Returning means
	// the message was written, not that the agent has read it yet; the
	// agent's own replay of the user message is the sign it was taken up.
	Inject(ctx context.Context, prompt string) error

	// SetModel switches the model of the running process without a restart.
	// It applies from the next turn and waits for the agent's answer
	// (ControlTimeout); a refusal is a *[ControlRejectedError]. An empty
	// model resets to the agent's default. Returns ErrControlUnsupported if
	// the agent cannot do this live, in which case the caller restarts it.
	SetModel(ctx context.Context, model string) error

	// SetPermissionMode switches the permission mode like SetModel does.
	SetPermissionMode(ctx context.Context, mode string) error

	// ApplySettings layers settings over the running process like SetModel
	// switches its model: permission rules take effect from the next tool
	// call, with no restart (see [ApplySettingsRequest] for how keys merge).
	ApplySettings(ctx context.Context, settings map[string]any) error

	// Respond answers a pending ApprovalRequestEvent/AskRequestEvent from
	// the in-flight turn, exactly like [ExecutionHandle.Respond].
	Respond(reqID string, resp ControlResponse) error

	// Status reports the session's current lifecycle state.
	Status() SessionState

	// Interrupt stops the in-flight turn without ending the process: the
	// turn ends with its TurnCompleteEvent (an error result) and the session
	// returns to Idle, ready for the next Send; background work keeps
	// running. A no-op when no turn is in flight. Returns
	// ErrControlUnsupported if the agent has no interrupt, in which case
	// only Close stops the turn.
	Interrupt(ctx context.Context) error

	// StopTask stops one background task by the id the agent reported for
	// it; the agent reports the outcome through its own events. Returns
	// ErrControlUnsupported if the agent has no such request.
	StopTask(ctx context.Context, taskID string) error

	// Close asks the current turn (if any) to finish, then shuts the
	// underlying process down: close stdin, wait a grace period, then Kill
	// if it hasn't exited. Idempotent; safe to call from any state. Blocks
	// until the process has been reaped or ctx is canceled.
	Close(ctx context.Context) error
}

// sessionReasonClosed is the terminate reason for a session ended by an
// explicit Close — not a process failure.
const sessionReasonClosed = "closed"

// persistentSession is the concrete PersistentSession returned by Runner.Open.
type persistentSession struct {
	agentType AgentType
	runCtx    context.Context
	cancel    context.CancelFunc

	events chan StreamEvent

	mu           sync.Mutex
	state        SessionState
	pendingInput map[string]map[string]any
	turnStart    time.Time
	turnEvents   []protocol.Event

	transport AgentTransport
	encoder   *protocol.Encoder
	proc      process.Handle

	shutdownGracePeriod time.Duration
	// stderr keeps the end of the process's stderr for the reason a crash
	// gives (nil for a session not started by Runner.Open).
	stderr       *stderrTail
	shutdownOnce sync.Once
	shutdownWG   sync.WaitGroup

	terminateOnce sync.Once
	done          chan struct{}

	controlSeq atomic.Uint64
	// controlWaiters holds the callers of Control waiting for their answer,
	// by request id; the pump delivers each answer.
	controlWaiters map[string]chan controlAnswer

	// sessionID names the session in logs.
	sessionID string
	// closeRequested: Close was called; closedInTurn: a turn was in flight
	// then. Guarded by mu; reported by the terminal SessionStateEvent.
	closeRequested, closedInTurn bool
	// The agent's own state reports, compared with state (agent_state.go).
	// Guarded by mu. agentSawTurn: the agent has reported running since the
	// last Send, so it has read that turn's message.
	agentCheck                *agentStateCheck
	agentSawTurn              bool
	agentAgree, agentDisagree int
	// idle measures the agent's idle report against the turn's result
	// (idle_watch.go). Guarded by mu.
	idle idleWatch
	// injectedInTurn: a message was written into the turn in flight;
	// unsettled is open from such a turn's result until the agent reports
	// idle or opens a turn of its own (settle.go). Guarded by mu.
	injectedInTurn bool
	unsettled      chan struct{}
	// agentTurns counts the turns the agent opened by itself, as the pump
	// read them (settle.go). Guarded by mu.
	agentTurns uint64
}

// controlAnswer is the agent's answer to a control request: the body of a
// success, or the error of a refusal.
type controlAnswer struct {
	body map[string]any
	err  error
}

func (s *persistentSession) Events() <-chan StreamEvent { return s.events }

func (s *persistentSession) Status() SessionState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

// TurnOutputSeen reports whether the turn in flight — or the turn that was
// in flight when the session terminated, whose completeTurn never ran — has
// produced any output events. A terminated session reporting false failed
// strictly pre-output, so re-running its prompt is safe (see
// [PreOutputFailure]).
func (s *persistentSession) TurnOutputSeen() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.turnEvents) > 0
}

// Send encodes and writes the next turn directly onto the shared encoder.
// The first turn is instead submitted by Runner.Open via the driver's
// InitialInput channel; Send handles every turn after that.
func (s *persistentSession) Send(_ context.Context, prompt string) error {
	s.mu.Lock()
	switch s.state {
	case SessionStateIdle:
		s.state = SessionStateRunning
		s.turnStart = time.Now()
		s.turnEvents = nil
		s.agentSawTurn = false
		s.injectedInTurn = false
		s.idle.turnStart()
	case SessionStateRunning:
		s.mu.Unlock()
		return ErrTurnInFlight
	default: // Closing or Terminated
		s.mu.Unlock()
		return ErrSessionClosed
	}
	s.mu.Unlock()

	msg := s.transport.EncodeUserMessage(prompt)
	if err := s.encoder.Encode(msg); err != nil {
		// The write failed (most likely the process already exited); let
		// the pump's terminate() path be the authority on the session's
		// final state instead of asserting Idle here.
		return fmt.Errorf("agentboot: send turn: %w", err)
	}
	return nil
}

func (s *persistentSession) Inject(_ context.Context, prompt string) error {
	s.mu.Lock()
	state := s.state
	s.mu.Unlock()
	switch state {
	case SessionStateRunning:
	case SessionStateIdle:
		return ErrNoTurnInFlight
	default:
		return ErrSessionClosed
	}
	enc, ok := s.transport.(MidTurnInputEncoder)
	if !ok {
		return ErrInjectUnsupported
	}
	// A turn that ends between the check and the write leaves the message
	// to start a turn of the agent's own; the pump tracks that like any
	// unsolicited turn, so nothing is lost.
	if err := s.encoder.Encode(enc.EncodeMidTurnMessage(prompt)); err != nil {
		return fmt.Errorf("agentboot: inject message: %w", err)
	}
	s.mu.Lock()
	s.noteInjectedLocked()
	s.mu.Unlock()
	return nil
}

// CanInject reports whether the session's agent takes messages mid-turn,
// whether or not a turn is running now.
func (s *persistentSession) CanInject() bool {
	_, ok := s.transport.(MidTurnInputEncoder)
	return ok
}

func (s *persistentSession) SetModel(ctx context.Context, model string) error {
	return s.control(ctx, SetModelRequest{Model: model})
}

func (s *persistentSession) SetPermissionMode(ctx context.Context, mode string) error {
	return s.control(ctx, SetPermissionModeRequest{Mode: mode})
}

func (s *persistentSession) ApplySettings(ctx context.Context, settings map[string]any) error {
	return s.control(ctx, ApplySettingsRequest{Settings: settings})
}

func (s *persistentSession) Respond(reqID string, resp ControlResponse) error {
	s.mu.Lock()
	if s.state == SessionStateClosing || s.state == SessionStateTerminated {
		s.mu.Unlock()
		return ErrSessionClosed
	}
	input, ok := s.pendingInput[reqID]
	if !ok {
		s.mu.Unlock()
		return ErrUnknownRequestID
	}
	delete(s.pendingInput, reqID)
	s.mu.Unlock()

	wire := s.transport.EncodeControlResponse(reqID, resp, input)
	if wire == nil {
		return errors.New("agentboot: transport produced nil control response")
	}
	return s.encoder.Encode(wire)
}

func (s *persistentSession) Interrupt(_ context.Context) error {
	s.mu.Lock()
	state := s.state
	s.mu.Unlock()
	switch state {
	case SessionStateRunning:
		return s.sendControl(InterruptRequest{})
	case SessionStateIdle:
		return nil
	default:
		return ErrSessionClosed
	}
}

func (s *persistentSession) StopTask(_ context.Context, taskID string) error {
	if taskID == "" {
		return errors.New("agentboot: StopTask needs a task id")
	}
	if st := s.Status(); st == SessionStateClosing || st == SessionStateTerminated {
		return ErrSessionClosed
	}
	return s.sendControl(StopTaskRequest{TaskID: taskID})
}

// sendControl writes a host-initiated control request. Its acknowledgement
// isn't awaited: the agent reports the effect through its ordinary events
// (the interrupted turn's result, a task's final notification).
func (s *persistentSession) sendControl(req ControlRequest) error {
	enc, ok := s.transport.(ControlRequestEncoder)
	if !ok {
		return ErrControlUnsupported
	}
	wire := enc.EncodeControlRequest(fmt.Sprintf("agentboot_ctl_%d", s.controlSeq.Add(1)), req)
	if wire == nil {
		return ErrControlUnsupported
	}
	if err := s.encoder.Encode(wire); err != nil {
		return fmt.Errorf("agentboot: send control request: %w", err)
	}
	return nil
}

// control writes req and waits for the agent's answer.
func (s *persistentSession) control(ctx context.Context, req ControlRequest) error {
	_, err := s.controlBody(ctx, req)
	return err
}

// controlBody is control that also returns the body of the agent's success
// answer, for the requests that ask a question.
func (s *persistentSession) controlBody(ctx context.Context, req ControlRequest) (map[string]any, error) {
	return s.controlBodyTimeout(ctx, req, ControlTimeout)
}

// controlBodyTimeout is controlBody with an explicit deadline: a query whose
// answer is a model call (a side question) needs longer than a settings
// change. When the caller gives up, the agent is told to drop the request
// too, so a closed side question stops working.
func (s *persistentSession) controlBodyTimeout(ctx context.Context, req ControlRequest, timeout time.Duration) (map[string]any, error) {
	if _, ok := s.transport.(ControlResponseDecoder); !ok {
		return nil, ErrControlUnsupported
	}
	enc, ok := s.transport.(ControlRequestEncoder)
	if !ok {
		return nil, ErrControlUnsupported
	}
	if st := s.Status(); st == SessionStateClosing || st == SessionStateTerminated {
		return nil, ErrSessionClosed
	}
	reqID := fmt.Sprintf("agentboot_ctl_%d", s.controlSeq.Add(1))
	wire := enc.EncodeControlRequest(reqID, req)
	if wire == nil {
		return nil, ErrControlUnsupported
	}
	answer, err := s.startControl(reqID, wire)
	if err != nil {
		return nil, err
	}
	return s.awaitControl(ctx, reqID, answer, timeout)
}

// startControl registers a waiter for reqID's answer and writes the request.
func (s *persistentSession) startControl(reqID string, wire any) (chan controlAnswer, error) {
	answer := make(chan controlAnswer, 1)
	s.mu.Lock()
	if s.controlWaiters == nil {
		s.controlWaiters = make(map[string]chan controlAnswer)
	}
	s.controlWaiters[reqID] = answer
	s.mu.Unlock()
	if err := s.encoder.Encode(wire); err != nil {
		s.forgetControl(reqID)
		return nil, fmt.Errorf("agentboot: send control request: %w", err)
	}
	return answer, nil
}

func (s *persistentSession) forgetControl(reqID string) {
	s.mu.Lock()
	delete(s.controlWaiters, reqID)
	s.mu.Unlock()
}

// awaitControl waits for the answer startControl registered. When the caller
// gives up, the agent is told to drop the request too.
func (s *persistentSession) awaitControl(ctx context.Context, reqID string, answer chan controlAnswer, timeout time.Duration) (map[string]any, error) {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case a := <-answer:
		return a.body, a.err
	case <-ctx.Done():
		s.forgetControl(reqID)
		s.cancelControl(reqID)
		return nil, ctx.Err()
	case <-timer.C:
		s.forgetControl(reqID)
		s.cancelControl(reqID)
		return nil, fmt.Errorf("agentboot: no answer to control request within %s", timeout)
	case <-s.done:
		s.forgetControl(reqID)
		return nil, ErrSessionClosed
	}
}

// cancelControl withdraws reqID from the agent, when the transport can tell
// it. Best effort: the caller has already stopped waiting.
func (s *persistentSession) cancelControl(reqID string) {
	enc, ok := s.transport.(ControlCancelRequestEncoder)
	if !ok {
		return
	}
	wire := enc.EncodeControlCancelRequest(reqID)
	if wire == nil {
		return
	}
	_ = s.encoder.Encode(wire)
}

// SideQuestion asks the process a one-off question with the conversation's
// context. No turn is started and nothing goes into the transcript; asking
// while a turn runs does not disturb it. Implements
// [SideQuestionProvider].
func (s *persistentSession) SideQuestion(ctx context.Context, question string) (SideQuestionAnswer, error) {
	if strings.TrimSpace(question) == "" {
		return SideQuestionAnswer{}, ErrSideQuestionEmpty
	}
	reader, ok := s.transport.(SideQuestionReader)
	if !ok {
		return SideQuestionAnswer{}, ErrSideQuestionUnsupported
	}
	body, err := s.controlBodyTimeout(ctx, SideQuestionRequest{Question: question}, SideQuestionTimeout)
	if err != nil {
		if errors.Is(err, ErrControlUnsupported) {
			return SideQuestionAnswer{}, ErrSideQuestionUnsupported
		}
		return SideQuestionAnswer{}, err
	}
	return reader.DecodeSideQuestion(body)
}

// ContextUsage asks the process for its context size. It is not part of
// [PersistentSession]; hosts reach it through [ContextUsageProvider].
func (s *persistentSession) ContextUsage(ctx context.Context) (ContextUsage, error) {
	reader, ok := s.transport.(ContextUsageReader)
	if !ok {
		return ContextUsage{}, ErrContextUnsupported
	}
	body, err := s.controlBody(ctx, ContextUsageRequest{})
	if err != nil {
		if errors.Is(err, ErrControlUnsupported) {
			return ContextUsage{}, ErrContextUnsupported
		}
		return ContextUsage{}, err
	}
	return reader.DecodeContextUsage(body)
}

// answerControl hands the agent's answer to the Control caller waiting for
// it. Answers nobody waits for (Interrupt, StopTask) are dropped.
func (s *persistentSession) answerControl(reqID string, body map[string]any, err error) {
	s.mu.Lock()
	ch := s.controlWaiters[reqID]
	delete(s.controlWaiters, reqID)
	s.mu.Unlock()
	if ch != nil {
		ch <- controlAnswer{body: body, err: err}
	}
}

func (s *persistentSession) Close(ctx context.Context) error {
	s.mu.Lock()
	if s.state != SessionStateTerminated {
		if !s.closeRequested {
			s.closedInTurn = s.state == SessionStateRunning
		}
		s.closeRequested = true
		s.state = SessionStateClosing
	}
	s.mu.Unlock()

	s.shutdown()

	select {
	case <-s.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// shutdown closes stdin and arms the grace-period Kill escalation, exactly
// like Runner.Execute's shutdownGracefully. Idempotent — safe to call from
// Close and from terminate (an unprompted process exit still needs the
// input side closed/reaped).
func (s *persistentSession) shutdown() {
	s.shutdownOnce.Do(func() {
		s.shutdownWG.Add(2)
		go func() {
			defer s.shutdownWG.Done()
			_ = s.encoder.Close()
		}()
		go func() {
			defer s.shutdownWG.Done()
			timer := time.NewTimer(s.shutdownGracePeriod)
			defer timer.Stop()
			select {
			case <-s.proc.Done():
			case <-timer.C:
				_ = s.proc.Kill()
			}
		}()
	})
}

// completeTurn closes out the in-flight turn: builds its scoped Result,
// returns the session to Idle, and emits TurnCompleteEvent. Called from the
// pump goroutine only.
func (s *persistentSession) completeTurn(turnErr *ResultError) {
	s.mu.Lock()
	events := append([]protocol.Event(nil), s.turnEvents...)
	duration := time.Since(s.turnStart)
	s.turnEvents = nil
	if s.state == SessionStateRunning {
		s.state = SessionStateIdle
	}
	s.unsettleLocked()
	s.idle.result(time.Now())
	s.mu.Unlock()

	result := &Result{
		Format:   OutputFormatStreamJSON,
		Events:   events,
		Duration: duration,
		Metadata: map[string]any{},
	}
	if turnErr != nil {
		result.Error = turnErr.Error()
	}
	s.emit(TurnCompleteEvent{Result: result})
}

// emitMessages sends a turn's terminal event on as messages, ahead of the
// TurnCompleteEvent: it is the turn's result, which carries the usage the
// per-call events do not (output tokens, cache counts) and which a consumer
// reading messages would otherwise never see.
func (s *persistentSession) emitMessages(ev protocol.Event) int {
	msgs := s.transport.AccumulateMessage(ev)
	for _, m := range msgs {
		s.emit(MessageEvent{Raw: m})
	}
	return len(msgs)
}

// emit pushes a stream event, registering/cleaning up control-request
// pending state exactly like runnerHandle.emit — see its doc comment.
func (s *persistentSession) emit(ev StreamEvent) {
	var pendingID string
	switch e := ev.(type) {
	case ApprovalRequestEvent:
		pendingID = e.ID
	case AskRequestEvent:
		pendingID = e.ID
	}

	select {
	case s.events <- ev:
	case <-s.runCtx.Done():
		if pendingID != "" {
			s.mu.Lock()
			delete(s.pendingInput, pendingID)
			s.mu.Unlock()
		}
	}
}

// pump is the session's single reader goroutine: it classifies every
// decoded event for the process's whole lifetime (not just one turn) and
// drives turn/session state accordingly. It runs until decoderEvents
// closes, then finalizes via terminate.
func (s *persistentSession) pump(decoderEvents <-chan protocol.Event, decoderErr func() error) {
	detector, _ := s.transport.(TurnStartDetector)
	responses, _ := s.transport.(ControlResponseDecoder)
	bodies, _ := s.transport.(ControlResponseBodyDecoder)
	progress, _ := s.transport.(ControlProgressDetector)
	states, _ := s.transport.(agentStateReader)
	for ev := range decoderEvents {
		if states != nil {
			if state, awaiting, ok := states.AgentState(ev); ok {
				// Observed only: it belongs to no turn and is not emitted.
				s.noteAgentState(state, awaiting)
				continue
			}
		}
		if responses != nil {
			if reqID, err, ok := responses.DecodeControlResponse(ev); ok {
				var body map[string]any
				if bodies != nil && err == nil {
					body = bodies.ControlResponseBody(ev)
				}
				s.answerControl(reqID, body, err)
				continue
			}
		}
		if progress != nil && progress.IsControlProgress(ev) {
			// Progress of a host-initiated control request (a side question)
			// belongs to no turn: it must not count as turn output.
			continue
		}
		s.mu.Lock()
		// A turn opening while Idle wasn't started by Send: the agent began
		// it itself. Track it like any turn, so Send refuses to interleave
		// with it and its TurnCompleteEvent has a turn to close.
		wasIdle := s.state == SessionStateIdle
		unsolicited := detector != nil && wasIdle && detector.IsTurnStart(ev)
		if states != nil {
			s.idle.event(wasIdle && unsolicited)
		}
		if unsolicited {
			s.state = SessionStateRunning
			s.turnStart = time.Now()
			s.turnEvents = nil
			s.injectedInTurn = false
			s.agentTurns++
			s.settleLocked()
		}
		s.turnEvents = append(s.turnEvents, ev)
		s.mu.Unlock()
		if unsolicited {
			s.emit(TurnStartEvent{Unsolicited: true})
		}

		kind, parsed := s.transport.Classify(ev)

		switch kind {
		case EventKindIgnore:
			// Drop.

		case EventKindMessage:
			if n := s.emitMessages(ev); n > 0 && wasIdle && !unsolicited && states != nil {
				// Output while the session read as idle: background work.
				// An event the agent sends that the session emits nothing
				// for (bookkeeping such as command_lifecycle) is not.
				s.mu.Lock()
				s.idle.output()
				s.mu.Unlock()
			}

		case EventKindControl:
			if parsed != nil {
				var reqID string
				var input map[string]any
				switch p := parsed.(type) {
				case ApprovalRequestEvent:
					reqID, input = p.ID, p.Input
				case AskRequestEvent:
					reqID, input = p.ID, p.Input
				}
				if reqID != "" {
					s.mu.Lock()
					s.pendingInput[reqID] = input
					s.mu.Unlock()
				}
				s.emit(parsed)
			}

		case EventKindTerminalSuccess:
			s.emitMessages(ev)
			s.completeTurn(nil)

		case EventKindTerminalError:
			s.emitMessages(ev)
			s.completeTurn(resultErrorFromEvent(s.agentType, ev))
		}
		if states != nil {
			s.resolveAgentState()
		}
	}

	s.terminate(decoderErr())
}

// terminate is the session's single finalization path, reached whether the
// process exited because of a Close call, a crash, or a fatal protocol
// error. Idempotent.
func (s *persistentSession) terminate(streamErr error) {
	s.terminateOnce.Do(func() {
		fatalDecode := streamErr != nil &&
			!errors.Is(streamErr, context.Canceled) &&
			!errors.Is(streamErr, context.DeadlineExceeded)
		if fatalDecode {
			_ = s.proc.Kill()
		}

		s.shutdown()
		waitErr := s.proc.Wait()
		s.shutdownWG.Wait()

		reason := sessionReasonClosed
		switch {
		case fatalDecode:
			reason = fmt.Sprintf("protocol error: %v", streamErr)
		case waitErr != nil:
			reason = fmt.Sprintf("process exited: %v", waitErr)
			if s.stderr != nil && s.Status() != SessionStateClosing {
				if e := stderrExcerpt(s.stderr.String()); e != "" {
					reason += "; stderr: " + e
				}
			}
		}

		s.mu.Lock()
		closed := s.closeRequested
		duringTurn := s.state == SessionStateRunning || (closed && s.closedInTurn)
		s.idle.exit()
		s.settleLocked()
		s.state = SessionStateTerminated
		s.mu.Unlock()
		s.logAgentStateTally()

		// Emit the terminal event, then close, while runCtx is still live —
		// emit's cancellation-safety select would otherwise race the send
		// against runCtx.Done() and could drop this event. cancel() only
		// releases decode/kill-watcher goroutines that are already inert by
		// this point (the process has exited), so deferring it here costs
		// nothing.
		s.emit(SessionStateEvent{State: SessionStateTerminated, Reason: reason, Closed: closed, DuringTurn: duringTurn})
		close(s.events)
		close(s.done)
		s.cancel()
	})
}
