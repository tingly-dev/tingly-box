package agentboot

import (
	"context"
	"errors"

	"github.com/tingly-dev/tingly-box/agentboot/protocol"
)

// AgentTransportFactory creates the protocol state for one execution.
//
// A transport may contain mutable, execution-scoped state such as message
// accumulators and routing metadata. Runner therefore calls the factory once
// per Execute instead of sharing a transport across concurrent executions.
type AgentTransportFactory func() AgentTransport

// EventKind is the classification result returned by [AgentTransport.Classify].
type EventKind int

const (
	// EventKindIgnore: the event is fully consumed by the transport (e.g.
	// internal-only system pings); the runner does not emit anything.
	EventKindIgnore EventKind = iota

	// EventKindMessage: a streamable agent message. The runner calls
	// [AgentTransport.AccumulateMessage] and emits a [MessageEvent] for each
	// rich message returned.
	EventKindMessage

	// EventKindControl: an interactive control request (permission/ask).
	// The corresponding parsed [StreamEvent] is returned alongside this
	// kind by Classify; the runner emits it on the handle and waits for a
	// response via [ExecutionHandle.Respond].
	EventKindControl

	// EventKindTerminalSuccess: the agent emitted a successful terminal
	// event. The runner records success and stops processing further events.
	EventKindTerminalSuccess

	// EventKindTerminalError: the agent emitted a failed terminal event.
	// The runner records failure and stops processing further events.
	EventKindTerminalError
)

// AgentTransport is the per-agent protocol parser. It is pure: it consumes
// [protocol.Event] values and produces classifications and encoded responses,
// but performs no IO and owns no goroutines.
//
// Each agent type (Claude, Codex, …) provides its own AgentTransport.
type AgentTransport interface {
	// Classify reports the kind of the event. For control events it also
	// returns the parsed StreamEvent (ApprovalRequestEvent or
	// AskRequestEvent) ready to emit on the handle.
	//
	// Execution context metadata can be stamped onto the StreamEvent during
	// Classify.
	Classify(ev protocol.Event) (kind EventKind, parsed StreamEvent)

	// AccumulateMessage feeds the event to the per-agent message accumulator
	// and returns 0+ rich message values to emit as [MessageEvent.Raw]. The
	// concrete type of each value is agent-specific (e.g.
	// *claude.AssistantMessage). The runner does not introspect them.
	AccumulateMessage(ev protocol.Event) []any

	// EncodeControlResponse converts a [ControlResponse] into the wire value
	// sent to the agent process's stdin via [protocol.Encoder].
	//
	// originalInput is the Input field of the corresponding
	// ApprovalRequestEvent / AskRequestEvent; some agents (e.g. claude) use
	// it when constructing the "allow" reply if the response did not supply
	// an UpdatedInput.
	EncodeControlResponse(reqID string, resp ControlResponse, originalInput map[string]any) any

	// EncodeUserMessage converts a plain-text user turn into the wire value
	// sent to the agent process's stdin via [protocol.Encoder]. Used by
	// [PersistentSession.Send] for every turn after the first — the first
	// turn is still delivered via the driver's InitialInput channel, exactly
	// as for a one-shot Execute.
	EncodeUserMessage(prompt string) any

	// SetExecutionContext injects provider-neutral per-execution metadata.
	SetExecutionContext(context ExecutionContext)
}

// ControlRequest is a host-initiated request to a running agent process —
// the reverse direction of ApprovalRequestEvent/AskRequestEvent.
type ControlRequest interface{ isControlRequest() }

// InterruptRequest stops the in-flight turn. The process stays alive and
// takes the next turn normally; background work it started keeps running.
type InterruptRequest struct{}

// StopTaskRequest stops one background task (a backgrounded shell command
// or subagent) by the id the agent reported for it.
type StopTaskRequest struct{ TaskID string }

// SetModelRequest switches the model of the running process. Takes effect
// from the next turn; an empty Model resets to the agent's default.
type SetModelRequest struct{ Model string }

// SetPermissionModeRequest switches the permission mode of the running process.
type SetPermissionModeRequest struct{ Mode string }

// ApplySettingsRequest layers settings (permission rules, say) over those the
// running process started with. Each top-level key replaces what an earlier
// request set for that key; the process's own start-up settings stay under it.
type ApplySettingsRequest struct{ Settings map[string]any }

func (InterruptRequest) isControlRequest()         {}
func (StopTaskRequest) isControlRequest()          {}
func (SetModelRequest) isControlRequest()          {}
func (SetPermissionModeRequest) isControlRequest() {}
func (ApplySettingsRequest) isControlRequest()     {}

// ControlRejectedError is the agent's error answer to a control request.
type ControlRejectedError struct{ Message string }

func (e *ControlRejectedError) Error() string {
	return "agentboot: agent rejected control request: " + e.Message
}

// ErrControlUnsupported is returned for a [ControlRequest] the session's
// agent transport can't encode.
var ErrControlUnsupported = errors.New("agentboot: agent does not support this control request")

// ControlRequestEncoder is implemented by transports whose agent accepts
// host-initiated control requests on stdin. Optional: sessions whose
// transport lacks it return ErrControlUnsupported.
type ControlRequestEncoder interface {
	// EncodeControlRequest returns the wire value for req, or nil if the
	// agent has no such request.
	EncodeControlRequest(reqID string, req ControlRequest) any
}

// ErrInjectUnsupported is returned by [PersistentSession.Inject] when the
// session's agent cannot take a user message while a turn runs; the message
// is then for the next turn.
var ErrInjectUnsupported = errors.New("agentboot: agent cannot take a message while a turn runs")

// MidTurnInputEncoder is implemented by transports whose agent reads a user
// message written to stdin while a turn is running, at its next step (Claude
// Code's stream-json input does: the message joins the next model request,
// after the running tool call returns). Optional: without it
// [PersistentSession.Inject] returns [ErrInjectUnsupported] and hosts fall
// back to sending the message as the next turn.
type MidTurnInputEncoder interface {
	// EncodeMidTurnMessage returns the wire value for a user message written
	// during a turn.
	EncodeMidTurnMessage(prompt string) any
}

// ContentEncoder is implemented by transports whose agent takes a user message
// as content blocks (text plus images). Optional: without it a message with
// [ExecutionOptions.Content] falls back to its plain text.
type ContentEncoder interface {
	// EncodeUserContent returns the wire value for a user turn carrying blocks.
	EncodeUserContent(prompt string, content []ContentBlock) any
}

// ControlResponseDecoder is implemented by transports whose agent answers a
// host-initiated control request with a response event. Optional: without
// it, [PersistentSession.SetModel] and friends return ErrControlUnsupported.
type ControlResponseDecoder interface {
	// DecodeControlResponse reports whether ev answers a control request
	// and, if so, which one (reqID) and whether the agent rejected it
	// (non-nil err, a *[ControlRejectedError]).
	DecodeControlResponse(ev protocol.Event) (reqID string, err error, ok bool)
}

// ControlResponseBodyDecoder is implemented by transports whose control
// answers carry data (a context-usage query). Optional, alongside
// [ControlResponseDecoder]: without it a success answer has no body.
type ControlResponseBodyDecoder interface {
	// ControlResponseBody returns the body of a success answer ev, nil if
	// it has none.
	ControlResponseBody(ev protocol.Event) map[string]any
}

// ContextUsageProvider is implemented by sessions that can report their
// context size ([ContextUsageReader] on the transport does the decoding).
// The persistent session returned by Runner.Open implements it.
type ContextUsageProvider interface {
	ContextUsage(ctx context.Context) (ContextUsage, error)
}

// ControlProgressDetector is implemented by transports whose agent reports
// progress for a host-initiated control request (a side question's "started"
// / "api retry", say). Optional: such an event belongs to no turn, so the
// session drops it before turn accounting and does not emit it as a message.
type ControlProgressDetector interface {
	IsControlProgress(ev protocol.Event) bool
}

// TurnStartDetector is implemented by transports that can tell which event
// opens a turn. A persistent agent can start a turn of its own — Claude Code
// does when a background task finishes after the turn that started it — and
// the session only recognizes such a turn through this. Optional.
type TurnStartDetector interface {
	IsTurnStart(ev protocol.Event) bool
}
