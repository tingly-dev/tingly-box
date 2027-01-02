package typ

import "encoding/json"

// ClaudeCodeSafeguard is one entry of the Claude Code `safeguards` request
// member, which asks the server to review tool use in auto mode (paired beta
// dangerous-tool-use-2026-09-03). Claude Code 2.1.358 sends
// {"type":"dangerous_tool_use","classifier_context":{...}}; older clients sent
// {"type":"auto_mode"} with no context.
type ClaudeCodeSafeguard struct {
	Type              string          `json:"type"`
	ClassifierContext json.RawMessage `json:"classifier_context,omitempty"`
}

// Safeguard types Claude Code has sent.
const (
	SafeguardTypeDangerousToolUse = "dangerous_tool_use"
	SafeguardTypeAutoMode         = "auto_mode" // before 2.1.358
)

// Safeguards decodes the inbound `safeguards` member carried in BodyExtras.
// It reflects the client request, not the upstream one: the member is kept
// here whether or not the upstream receives it, so the gateway can judge tool
// use itself. Unknown types are kept. Decoded on each call (the value can be
// tens of KB); nil when absent or malformed.
func (h ClaudeCodeClientHints) Safeguards() []ClaudeCodeSafeguard {
	raw := h.BodyExtras["safeguards"]
	if len(raw) == 0 {
		return nil
	}
	var out []ClaudeCodeSafeguard
	if json.Unmarshal(raw, &out) != nil || len(out) == 0 {
		return nil
	}
	return out
}
