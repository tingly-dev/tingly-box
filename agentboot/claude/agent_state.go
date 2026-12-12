package claude

import (
	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/agentboot/protocol"
)

// Claude Code's own account of its state. agentboot only compares it with
// the state it infers and logs where they differ (agentboot/agent_state.go,
// .design/agentboot-primitives.md §9). Verified against CLI 2.1.337 (see
// ref/live-control.md, "A held process as a server").
const (
	// envEmitSessionStateEvents, set to "1", makes the CLI emit
	// system/session_state_changed. It changes nothing else; older CLIs
	// ignore it.
	envEmitSessionStateEvents = "CLAUDE_CODE_EMIT_SESSION_STATE_EVENTS"

	// systemSubtypeSessionStateChanged carries "state": "running" when a turn
	// starts (before its system/init), "requires_action" while a can_use_tool
	// request waits (before the request), "idle" after the turn's result.
	systemSubtypeSessionStateChanged = "session_state_changed"

	// controlRequestSubtypeInitialize is the SDK's handshake. Answered at any
	// time, before the first turn too, with session_state, pid,
	// claude_code_version, the current permission mode, models and commands.
	controlRequestSubtypeInitialize = "initialize"
)

// claudeState maps the CLI's state names onto a session's.
func claudeState(name string) (state agentboot.SessionState, awaiting, ok bool) {
	switch name {
	case "idle":
		return agentboot.SessionStateIdle, false, true
	case "running":
		return agentboot.SessionStateRunning, false, true
	case "requires_action":
		return agentboot.SessionStateRunning, true, true
	}
	return "", false, false
}

// AgentState reports whether ev is the CLI's system/session_state_changed
// and, if so, the state it names. An unknown state name is still the CLI's
// report (ok), mapped to no state, so it is never mistaken for turn output.
func (t *Transport) AgentState(ev protocol.Event) (agentboot.SessionState, bool, bool) {
	if ev.Type != SDKSystemMessage {
		return "", false, false
	}
	if subtype, _ := ev.Data["subtype"].(string); subtype != systemSubtypeSessionStateChanged {
		return "", false, false
	}
	name, _ := ev.Data["state"].(string)
	state, awaiting, _ := claudeState(name)
	return state, awaiting, true
}

// EncodeHandshake is the initialize control request.
func (t *Transport) EncodeHandshake(reqID string) any {
	return map[string]any{
		"type":       ControlMsgTypeRequest,
		"request_id": reqID,
		"request":    map[string]any{"subtype": controlRequestSubtypeInitialize},
	}
}

// HandshakeState reads session_state from initialize's answer, with the
// process's pid, version and permission mode for the log.
func (t *Transport) HandshakeState(body map[string]any) (agentboot.SessionState, map[string]any, bool) {
	name, _ := body["session_state"].(string)
	state, _, ok := claudeState(name)
	if !ok {
		return "", nil, false
	}
	info := map[string]any{}
	for _, k := range []string{"pid", "claude_code_version", "current_permission_mode"} {
		if v, ok := body[k]; ok {
			info[k] = v
		}
	}
	return state, info, true
}
