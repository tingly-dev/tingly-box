package autoclassify

import (
	"context"
	"encoding/json"
)

// Server-side review (`safeguard_results`) — NOT implemented on purpose.
//
// Claude Code 2.1.358 sends `safeguards:[{"type":"dangerous_tool_use",
// "classifier_context":{…}}]` and expects `safeguard_results` in the reply
// (final message_delta when streaming, top level otherwise). The entry schema
// is not public: the client ships as bytecode, where only the field name and
// verdict strings survive ("needs_user_approval", "Not flagged by the
// server-side auto mode classifier", "unsupported"), and two guessed shapes
// were rejected by the client (still `server_no_result`). Shipping a guess
// would either be ignored or, worse, be read as an allow.
//
// To implement: capture one real session against api.anthropic.com through a
// logging proxy (auto mode on, one allowed and one blocked Bash call) and
// record the `safeguards` request field and the `safeguard_results` of the
// reply. That needs real Anthropic credentials, so it has to be approved by
// the user first. Then implement SafeguardResults below, and gate it behind a
// config flag that is off by default.

// ClassifierContextSource yields the `classifier_context` that the request-side
// beta handling strips from the `safeguards` field, from the request context.
type ClassifierContextSource interface {
	ClassifierContext(ctx context.Context) (json.RawMessage, bool)
}

// ToolUse is one tool_use block of the model's answer to be judged.
type ToolUse struct {
	ID    string
	Name  string
	Input json.RawMessage
}

// Judge scores one tool_use (0–100, >50 = block) with a configured model. On
// any error callers must treat the call as needing confirmation.
type Judge interface {
	Judge(ctx context.Context, classifierContext json.RawMessage, tu ToolUse) (Verdict, error)
}

// SafeguardResults builds the wire `safeguard_results` value for the verdicts,
// keyed by tool_use ID. It returns ok=false until the schema is confirmed.
func SafeguardResults(map[string]Verdict) (json.RawMessage, bool) { return nil, false }
