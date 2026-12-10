package agentboot

import (
	"context"
	"slices"

	"github.com/tingly-dev/tingly-box/agentboot/transcript"
)

// Kinds of control and event (.design/agentboot-primitives.md §4). A new
// feature like /btw is one more kind, not a new primitive. Some kinds every
// agent must take (interrupt); the rest are optional, and an agent's
// [Support] lists the optional ones it has.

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

// The optional event kinds, named by their transcript kind.
const (
	EventCompact          = transcript.KindCompact
	EventPromptSuggestion = transcript.KindPromptSuggestion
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
