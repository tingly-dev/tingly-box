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

// ParseAutoModeSafeguards decodes a raw `safeguards` value. Entries of an
// unrecognised type are kept (a newer client may send one), so this view matches
// what a first-party upstream receives. It returns nil when the value is empty
// or malformed.
func ParseAutoModeSafeguards(raw json.RawMessage) []AutoModeSafeguard {
	var all []AutoModeSafeguard
	if len(raw) == 0 || json.Unmarshal(raw, &all) != nil || len(all) == 0 {
		return nil
	}
	return all
}

// WithAutoModeSafeguards attaches the raw inbound `safeguards` value; empty is
// not attached. It is kept raw and decoded only in GetAutoModeSafeguards, so
// requests nobody inspects pay no decode (the value can be tens of KB). It stays
// in the context whether or not the upstream receives the field, so the gateway
// can run its own review from classifier_context.
func WithAutoModeSafeguards(ctx context.Context, raw json.RawMessage) context.Context {
	if len(raw) == 0 {
		return ctx
	}
	return context.WithValue(ctx, AutoModeSafeguardsKey, raw)
}

// GetAutoModeSafeguards returns the inbound auto-mode safeguards, or nil.
func GetAutoModeSafeguards(ctx context.Context) []AutoModeSafeguard {
	if ctx == nil {
		return nil
	}
	raw, _ := ctx.Value(AutoModeSafeguardsKey).(json.RawMessage)
	return ParseAutoModeSafeguards(raw)
}
