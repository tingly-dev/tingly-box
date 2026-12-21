package agentboot

import "context"

// ApprovalRequestEvent is emitted when the agent requests permission to use
// a tool. Callers must call [ExecutionHandle.Respond] with [ApprovalResponse]
// to unblock the agent.
type ApprovalRequestEvent struct {
	ID        string
	AgentType AgentType
	ToolName  string
	Input     map[string]any
	Reason    string

	SessionID string
	ChatID    string
	Platform  string
	BotUUID   string
}

func (ApprovalRequestEvent) isStreamEvent() {}

// AskRequestEvent is emitted for AskUserQuestion-style interactive prompts.
// Callers respond via [ExecutionHandle.Respond] with [AskResponse].
type AskRequestEvent struct {
	ID        string
	AgentType AgentType
	Type      string
	ToolName  string
	Input     map[string]any
	CallID    string
	Message   string
	Reason    string

	SessionID string
	ChatID    string
	Platform  string
	BotUUID   string
}

func (AskRequestEvent) isStreamEvent() {}

// ApprovalResponse responds to an [ApprovalRequestEvent].
type ApprovalResponse struct {
	Approved     bool
	UpdatedInput map[string]any
	Reason       string
	// AddDirectories grants the agent access to these directories for the
	// rest of the session, together with this approval. It is the only way
	// to widen a live session's accessible directories: there is no
	// standalone request for it.
	AddDirectories []string
}

// AskResponse responds to an [AskRequestEvent].
type AskResponse struct {
	Approved     bool
	UpdatedInput map[string]any
	Reason       string
	Response     string
	Selection    map[string]any
}

// Prompter is the consumer-supplied callback the bot layer (or any
// caller of [RunWithPrompter]) provides to satisfy approval and ask
// requests during agent execution.
//
// Contract:
//
//   - Timeout / cancellation. The caller's ctx carries the deadline.
//     On ctx.Done() the Prompter MUST return promptly with
//     Approved=false (i.e., default-deny). Implementations are free to
//     enforce an additional internal timeout (IMPrompter uses 5min by
//     default) but ctx is authoritative.
//
//   - AlwaysAllow caching. If the user previously approved a tool with
//     "remember", subsequent OnApproval calls for the same tool MUST
//     short-circuit to Approved=true without prompting again. The
//     Prompter owns this cache; executors do not maintain per-tool
//     allowlists.
//
//   - No partial failures. On internal error the Prompter returns the
//     error AND a deny result (Approved=false), so [RunWithPrompter]
//     always has a safe response to send to the agent.
//
// The Prompter consumes the stream event types ([ApprovalRequestEvent],
// [AskRequestEvent]) directly and returns the matching control responses,
// so there is no intermediate request/result representation.
//
// Implementation: IMPrompter (production).
type Prompter interface {
	OnApproval(ctx context.Context, req ApprovalRequestEvent) (ApprovalResponse, error)
	OnAsk(ctx context.Context, req AskRequestEvent) (AskResponse, error)
}
