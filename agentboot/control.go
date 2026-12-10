package agentboot

import (
	"context"
	"errors"
	"fmt"
	"slices"
)

// Control is the backend-neutral surface Projects (and any other host) uses
// to steer a running agent session: interrupt, stop a task, change the model,
// permission mode or settings, compact, read the context size, ask a side
// question. A backend implements the pieces it has as optional capabilities
// on its [AgentTransport]; a missing one makes the call return the matching
// Err…Unsupported. Nothing here names a particular agent's wire format.
//
// Kinds of control and event (.design/agentboot-primitives.md §4). A new
// feature like /btw is one more kind, not a new primitive. Some kinds every
// agent must take (interrupt); the rest are optional, and an agent's
// [Support] lists the optional ones it has.

// CompactTrigger says who started a compaction.
type CompactTrigger string

const (
	CompactManual CompactTrigger = "manual"
	CompactAuto   CompactTrigger = "auto"
)

// TokenUsage is a token count in the four buckets agents bill by.
type TokenUsage struct {
	Input      int64 `json:"input"`
	Output     int64 `json:"output"`
	CacheRead  int64 `json:"cache_read"`
	CacheWrite int64 `json:"cache_write"`
}

// CompactReported says which optional figures of a [CompactResult] the
// backend actually reported, so a zero can be told from "unknown".
type CompactReported struct {
	Tokens  bool `json:"tokens"`
	Summary bool `json:"summary"`
	Usage   bool `json:"usage"`
}

// CompactResult is what a finished compaction reports.
type CompactResult struct {
	Trigger      CompactTrigger  `json:"trigger,omitempty"`
	TokensBefore int64           `json:"tokens_before,omitempty"`
	TokensAfter  int64           `json:"tokens_after,omitempty"`
	DurationMS   int64           `json:"duration_ms,omitempty"`
	Summary      string          `json:"summary,omitempty"` // the summary text, when the backend exposes it
	Usage        *TokenUsage     `json:"usage,omitempty"`   // what the compaction call itself spent, when reported
	Reported     CompactReported `json:"reported"`
}

// Compact phases.
const (
	CompactStarted = "started"
	CompactDone    = "done"
	CompactFailed  = "failed"
)

// CompactEvent is the neutral event for a compaction, whether a host asked
// for it or the agent started it itself. A backend's transport emits it as a
// [MessageEvent].Raw value. Result is set when Phase is CompactDone, Reason
// when it is CompactFailed.
type CompactEvent struct {
	Phase  string        `json:"phase"`
	Result CompactResult `json:"result"`
	Reason string        `json:"reason,omitempty"`
}

// ContextUsage is how full the session's context is right now.
type ContextUsage struct {
	Used          int64 `json:"used"`
	Max           int64 `json:"max"`
	AutoCompactAt int64 `json:"auto_compact_at,omitempty"` // 0: the backend has no automatic compaction
}

var (
	// ErrCompactUnsupported: the session's backend cannot compact.
	ErrCompactUnsupported = errors.New("agentboot: agent does not support compaction")
	// ErrContextUnsupported: the session's backend cannot report context usage.
	ErrContextUnsupported = errors.New("agentboot: agent cannot report context usage")
	// ErrNoProcess: the session has no live process to ask.
	ErrNoProcess = errors.New("agentboot: session has no live process")
)

// CompactFailedError is the backend declining to compact ("Not enough
// messages to compact.").
type CompactFailedError struct{ Reason string }

func (e *CompactFailedError) Error() string {
	if e.Reason == "" {
		return "agentboot: compaction failed"
	}
	return fmt.Sprintf("agentboot: compaction failed: %s", e.Reason)
}

// Compactor is implemented by an [Agent] that can compact its conversation on
// request. Optional. The compaction itself is an ordinary turn: the host sends
// CompactPrompt as the turn's prompt, and the agent's transport reports the
// outcome as [CompactEvent] messages (also for compactions the agent starts on
// its own).
type Compactor interface {
	// CompactPrompt is the user message that makes the agent compact; the
	// optional instructions steer the summary.
	CompactPrompt(instructions string) string
}

// ContextUsageReader is implemented by transports whose agent answers a
// query for its context size. Optional. The query is a [ContextUsageRequest]
// control request, encoded by the transport's [ControlRequestEncoder].
type ContextUsageReader interface {
	// DecodeContextUsage reads the agent's answer body.
	DecodeContextUsage(body map[string]any) (ContextUsage, error)
}

// ContextUsageRequest asks the running process for its context size.
type ContextUsageRequest struct{}

func (ContextUsageRequest) isControlRequest() {}

// SideQuestionAnswer is the answer to a [SideQuestionRequest].
type SideQuestionAnswer struct {
	// Response is the answer text.
	Response string `json:"response"`
	// Synthetic is set when the agent could not answer directly (it tried to
	// call a tool, say) and the text is the CLI's placeholder instead.
	Synthetic bool `json:"synthetic,omitempty"`
}

// SideQuestionRequest asks the running process a one-off question with the
// conversation's context, without starting a turn. Nothing is appended to the
// conversation, no tools run, and the agent's prompt cache is reused: it is
// the backend's own side-question path (Claude Code's "side_question").
type SideQuestionRequest struct{ Question string }

func (SideQuestionRequest) isControlRequest() {}

// SideQuestionProvider is implemented by sessions that can ask a side
// question. Optional: a session whose agent has no such control request
// returns [ErrSideQuestionUnsupported].
type SideQuestionProvider interface {
	SideQuestion(ctx context.Context, question string) (SideQuestionAnswer, error)
}

// SideQuestionReader is implemented by transports whose agent answers a side
// question. Optional. It goes with [ControlRequestEncoder] and
// [ControlResponseBodyDecoder].
type SideQuestionReader interface {
	// DecodeSideQuestion reads the agent's answer body.
	DecodeSideQuestion(body map[string]any) (SideQuestionAnswer, error)
}

// ControlCancelRequestEncoder is implemented by transports that can withdraw
// one of the host's own in-flight control requests. Optional: when absent, a
// canceled query is simply abandoned (the agent may still finish it).
type ControlCancelRequestEncoder interface {
	// EncodeControlCancelRequest returns the wire value that tells the agent
	// the answer to request reqID is no longer wanted.
	EncodeControlCancelRequest(reqID string) any
}

var (
	// ErrSideQuestionUnsupported: the session's backend has no side question.
	ErrSideQuestionUnsupported = errors.New("agentboot: agent does not support side questions")
	// ErrSideQuestionEmpty: the question is empty.
	ErrSideQuestionEmpty = errors.New("agentboot: side question is empty")
)

// ControlKind names a kind of control: something the host asks a running
// session to do that does not enter the conversation.
type ControlKind string

const (
	ControlInterrupt         ControlKind = "interrupt"
	ControlStopTask          ControlKind = "stop_task"
	ControlSetModel          ControlKind = "set_model"
	ControlSetPermissionMode ControlKind = "set_permission_mode"
	ControlApplySettings     ControlKind = "apply_settings"
	ControlContextUsage      ControlKind = "context_usage"
	ControlSideQuestion      ControlKind = "side_question"
	// ControlCompact is a control that takes a turn of its own.
	ControlCompact ControlKind = "compact"
)

// Support is what an agent offers beyond the core: the optional controls it
// takes, whether a message can join a running turn (Insert), and the optional
// events it emits. Hosts read it to offer or hide what depends on them (a
// /btw command, a "suggest the next prompt" switch) instead of finding out
// from an Err…Unsupported.
type Support struct {
	Controls []ControlKind
	Insert   bool
	Events   []string
}

// Has reports whether the agent takes control k.
func (s Support) Has(k ControlKind) bool { return slices.Contains(s.Controls, k) }

// Emits reports whether the agent emits the optional event kind.
func (s Support) Emits(kind string) bool { return slices.Contains(s.Events, kind) }

func (s *Support) addControl(k ControlKind) {
	if !s.Has(k) {
		s.Controls = append(s.Controls, k)
	}
}

func (s *Support) addEvent(kind string) {
	if !s.Emits(kind) {
		s.Events = append(s.Events, kind)
	}
}

// Supporter is implemented by an [Agent] that reports its own [Support].
// Optional: [AgentService.Support] derives it from the agent's capability
// interfaces otherwise. The context bounds any probe of the agent's binary.
type Supporter interface {
	Support(ctx context.Context) Support
}

// TransportSupport derives the controls a transport can carry from the
// optional interfaces it implements. Encoding is pure, so each control
// request is tried once with a throwaway id.
func TransportSupport(t AgentTransport) Support {
	var s Support
	enc, _ := t.(ControlRequestEncoder)
	can := func(req ControlRequest) bool { return enc != nil && enc.EncodeControlRequest("support", req) != nil }
	// Controls a caller waits on need the agent's answer read back.
	_, answers := t.(ControlResponseDecoder)
	if can(InterruptRequest{}) {
		s.addControl(ControlInterrupt)
	}
	if can(StopTaskRequest{}) {
		s.addControl(ControlStopTask)
	}
	if answers {
		if can(SetModelRequest{}) {
			s.addControl(ControlSetModel)
		}
		if can(SetPermissionModeRequest{}) {
			s.addControl(ControlSetPermissionMode)
		}
		if can(ApplySettingsRequest{}) {
			s.addControl(ControlApplySettings)
		}
		if _, ok := t.(ContextUsageReader); ok && can(ContextUsageRequest{}) {
			s.addControl(ControlContextUsage)
		}
		if _, ok := t.(SideQuestionReader); ok && can(SideQuestionRequest{}) {
			s.addControl(ControlSideQuestion)
		}
	}
	if _, ok := t.(MidTurnInputEncoder); ok {
		s.Insert = true
	}
	return s
}

// AgentCapabilities adds what an agent itself declares (compaction) to s.
func AgentCapabilities(a Agent, s Support) Support {
	if _, ok := a.(Compactor); ok {
		s.addControl(ControlCompact)
		s.addEvent(EventCompact)
	}
	return s
}

// WithEvent returns s with the optional event kind added.
func (s Support) WithEvent(kind string) Support {
	s.Events = slices.Clone(s.Events)
	s.addEvent(kind)
	return s
}

// Support reports what the agent of agentType (the default when empty)
// offers beyond the core: its own report when it is a [Supporter], else
// what its capability interfaces say.
func (s *AgentService) Support(ctx context.Context, agentType AgentType) (Support, error) {
	agent, err := s.resolveAgent(agentType)
	if err != nil {
		return Support{}, err
	}
	if sp, ok := agent.(Supporter); ok {
		return sp.Support(ctx), nil
	}
	return AgentCapabilities(agent, Support{}), nil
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
