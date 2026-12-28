package typ

import (
	"context"
	"encoding/json"
)

// AutoModeSafeguard is one entry of the Claude Code `safeguards` request field
// that asks the server to review tool use (auto mode). Claude Code 2.1.358
// sends {"type":"dangerous_tool_use","classifier_context":{...}} (beta
// dangerous-tool-use-2026-09-03); older clients send {"type":"auto_mode"} with
// no context.
type AutoModeSafeguard struct {
	Type              string          `json:"type"`
	ClassifierContext json.RawMessage `json:"classifier_context,omitempty"`
}

// Safeguard types Claude Code sends.
const (
	SafeguardDangerousToolUse = "dangerous_tool_use" // current shape
	SafeguardAutoMode         = "auto_mode"          // legacy shape
)

// AutoModeSafeguardsKey is the context key for the inbound safeguards.
const AutoModeSafeguardsKey contextKey = "auto_mode_safeguards"

// ParseAutoModeSafeguards decodes a raw `safeguards` value, keeping only
// recognised entries. It returns nil when the value is empty or malformed.
func ParseAutoModeSafeguards(raw json.RawMessage) []AutoModeSafeguard {
	var all []AutoModeSafeguard
	if len(raw) == 0 || json.Unmarshal(raw, &all) != nil {
		return nil
	}
	var out []AutoModeSafeguard
	for _, s := range all {
		if s.Type == SafeguardDangerousToolUse || s.Type == SafeguardAutoMode {
			out = append(out, s)
		}
	}
	return out
}

// WithAutoModeSafeguards attaches the inbound safeguards; empty is not attached.
// They stay in the context whether or not the upstream receives the field, so
// the gateway can run its own review from classifier_context.
func WithAutoModeSafeguards(ctx context.Context, s []AutoModeSafeguard) context.Context {
	if len(s) == 0 {
		return ctx
	}
	return context.WithValue(ctx, AutoModeSafeguardsKey, s)
}

// GetAutoModeSafeguards returns the inbound auto-mode safeguards, or nil.
func GetAutoModeSafeguards(ctx context.Context) []AutoModeSafeguard {
	if ctx == nil {
		return nil
	}
	s, _ := ctx.Value(AutoModeSafeguardsKey).([]AutoModeSafeguard)
	return s
}
