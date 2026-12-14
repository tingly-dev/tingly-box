package agentboot

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/tingly-dev/tingly-box/agentboot/transcript"
)

// StreamEvent is the sum type of events flowing on [ExecutionHandle.Events].
// Callers type-switch to specific event types.
//
// The interface is sealed (its sentinel method is unexported) so that
// agentboot owns the closed set of event types that runners may emit.
type StreamEvent interface {
	isStreamEvent()
}

// MessageEvent wraps a streamable agent message after the per-agent
// accumulator has consumed the raw event. The concrete type of Raw
// is agent-specific (e.g. *claude.AssistantMessage, *claude.ToolUseMessage);
// consumers type-switch.
//
// In addition to emitting MessageEvents, the runner appends the raw
// underlying common.Event values to [Result.Events] for callers that
// prefer the aggregated form returned from [ExecutionHandle.Wait].
type MessageEvent struct {
	Raw any
}

func (MessageEvent) isStreamEvent() {}

// ErrorEvent reports an error noticed while consuming the execution stream.
// It may be recoverable, or it may be a tail notification of the fatal error
// that [ExecutionHandle.Wait] returns. Wait is the authoritative outcome.
type ErrorEvent struct {
	Err error
}

func (ErrorEvent) isStreamEvent() {}

// TurnCompleteEvent marks the end of one turn on a [PersistentSession].
// Unlike [ExecutionHandle], whose Events channel closes when its single turn
// ends, a PersistentSession's channel stays open across turns —
// TurnCompleteEvent is the per-turn boundary signal that ExecutionHandle
// gets for free from the channel closing. Result carries that turn's
// events/duration/error, scoped to just that turn (not the whole session).
// TurnStartEvent marks a turn the agent started by itself, with no Send —
// Claude Code reacting to a background task that finished after the turn
// that started it. Its events, approvals and TurnCompleteEvent follow like
// any turn's. Turns started by Send are not announced (the caller knows).
type TurnStartEvent struct {
	Unsolicited bool
}

func (TurnStartEvent) isStreamEvent() {}

type TurnCompleteEvent struct {
	Result *Result
}

func (TurnCompleteEvent) isStreamEvent() {}

// SessionStateEvent reports a [PersistentSession] lifecycle transition to
// Terminated — a graceful Close or an unexpected process exit/protocol
// error. Reason is human-readable context. It is not emitted for the
// routine Running<->Idle transitions between turns; TurnCompleteEvent
// already conveys those.
type SessionStateEvent struct {
	State  SessionState
	Reason string
	// Closed: the host ended the process (Close); false when the process
	// ended by itself (a crash, or a protocol error).
	Closed bool
	// DuringTurn: a turn was in flight when the process ended (or when Close
	// was called); that turn reports its own end.
	DuringTurn bool
}

func (SessionStateEvent) isStreamEvent() {}

// The optional event kinds, named by their transcript kind.
const (
	EventCompact          = transcript.KindCompact
	EventPromptSuggestion = transcript.KindPromptSuggestion
)

// Transcriber is implemented by an [Agent] that can turn its own messages
// (the values it emits as [MessageEvent].Raw) into agent-neutral transcript
// entries. Optional: a host such as the engine asks for it through
// [AgentService.NewTranscript], and an agent without it gives
// [ErrTranscriptUnsupported].
type Transcriber interface {
	NewTranscript() Transcript
}

// Transcript turns one agent process's messages into transcript entries. It
// keeps state across that process's turns (dedupe, the turn's usage tally),
// so a host makes one per process and calls it from the reader of that
// process's events, never concurrently.
type Transcript interface {
	// Entries converts one MessageEvent.Raw value. hostCompaction says the
	// turn is a compaction the host asked for, whose agent-written text
	// belongs to the compact entry, not to the conversation.
	Entries(raw any, hostCompaction bool) []transcript.Entry
	// InitMode reports the permission mode the agent says a session runs in,
	// when raw is the agent's announcement of the session (ok false
	// otherwise). An agent may run a requested mode it cannot have as another
	// one without an error; this is the only sign.
	InitMode(raw any) (mode string, ok bool)
}

// ErrTranscriptUnsupported is returned by [AgentService.NewTranscript] for an
// agent that does not implement [Transcriber].
var ErrTranscriptUnsupported = errors.New("agentboot: agent cannot produce transcript entries")

// NewTranscript returns a transcript for one process of the agent of
// agentType (the default when empty); ErrTranscriptUnsupported if that agent
// cannot make one.
func (s *AgentService) NewTranscript(agentType AgentType) (Transcript, error) {
	agent, err := s.resolveAgent(agentType)
	if err != nil {
		return nil, err
	}
	t, ok := agent.(Transcriber)
	if !ok {
		return nil, ErrTranscriptUnsupported
	}
	return t.NewTranscript(), nil
}

// CompactEntry renders a CompactEvent as a transcript entry. Content is a
// one-line text for hosts that only print it; Payload is the event.
func CompactEntry(ev CompactEvent) transcript.Entry {
	payload, _ := json.Marshal(ev)
	var text string
	switch ev.Phase {
	case CompactStarted:
		text = "compacting the conversation"
	case CompactFailed:
		text = "could not compact"
		if ev.Reason != "" {
			text += ": " + ev.Reason
		}
	default:
		text = "compacted the conversation"
		if ev.Result.Reported.Tokens {
			text = fmt.Sprintf("compacted the conversation: %d → %d tokens", ev.Result.TokensBefore, ev.Result.TokensAfter)
		}
	}
	return transcript.Entry{Kind: transcript.KindCompact, Content: text, Payload: payload, Timestamp: time.Now()}
}
