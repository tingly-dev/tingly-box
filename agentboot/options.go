package agentboot

import (
	"io"
	"time"

	"github.com/tingly-dev/tingly-box/agentboot/process"
)

// SessionCloseTimeout bounds how long callers wait for a process or
// [PersistentSession] to close gracefully before giving up (the underlying
// Close is still best-effort past this point, not aborted). Shared so every
// close-with-a-deadline call site uses the same budget instead of an
// independent copy of the same literal.
const SessionCloseTimeout = 15 * time.Second

// ResolveTimeout applies [ExecutionOptions.Timeout]'s documented semantics —
// zero uses defaultTimeout, a negative value disables the timeout, a positive
// value is used as-is — and returns the resolved duration. A returned value
// of zero or less means "no timeout"; callers only wrap ctx in
// context.WithTimeout when it is positive.
func ResolveTimeout(timeout, defaultTimeout time.Duration) time.Duration {
	if timeout == 0 {
		return defaultTimeout
	}
	return timeout
}

// OutputFormat defines agent output format.
type OutputFormat string

const (
	OutputFormatText       OutputFormat = "text"
	OutputFormatStreamJSON OutputFormat = "stream-json"
)

// String returns the string representation of OutputFormat.
func (f OutputFormat) String() string {
	return string(f)
}

// ExecutionContext carries provider-neutral metadata for one execution.
// Transports may use Metadata to annotate interactive control events.
type ExecutionContext struct {
	SessionID string
	Metadata  map[string]string
}

// ExecutionOptions controls agent execution.
type ExecutionOptions struct {
	ProjectPath string
	// Sandbox, if non-nil, confines the agent process to the paths it lists
	// (process.Sandbox); the process is not started without it.
	Sandbox      *process.Sandbox
	OutputFormat OutputFormat
	// Timeout overrides the Runner default. Zero uses the configured default;
	// a negative value explicitly disables the default timeout.
	Timeout time.Duration
	Env     []string
	// Entrypoint is how the session reports it was started
	// (CLAUDE_CODE_ENTRYPOINT for Claude Code). Empty leaves the CLI's own
	// default, which for headless launches is "sdk-cli": such sessions are
	// hidden from the interactive /resume picker. Set it when a person is
	// meant to pick the session up in a terminal later; any value other
	// than "cli" or "sdk-*" does. An Env entry for the same variable wins.
	Entrypoint string
	// SessionID is the session ID to use or resume
	// If Resume is true, --resume <session_id> is used to continue an existing session
	// If Resume is false, --session-id <session_id> is used to create a new session with specific ID
	SessionID string
	// Resume indicates whether to resume an existing session (true) or create a new one (false)
	Resume bool
	// ForkFrom starts SessionID as a fork of another session: a new session
	// whose conversation is a copy of ForkFrom's, which is only read (Claude
	// Code: --resume <ForkFrom> --fork-session --session-id <SessionID>).
	// Resume is ignored. ForkAt, when set, is the message the copy ends with
	// (a message id of ForkFrom's), so turns ForkFrom took after it stay out
	// (Claude Code: --resume-session-at). Set them on the fork's first launch
	// only: afterwards SessionID exists and resumes as any session.
	ForkFrom string
	ForkAt   string
	// ResumeInterruptedTurn asks the agent, on a resumed session, to continue
	// the turn its previous process left unfinished instead of waiting for a
	// new message: the prompt is empty and the agent replays the interrupted
	// turn itself, so the host never re-sends it (Claude Code:
	// CLAUDE_CODE_RESUME_INTERRUPTED_TURN). An agent that cannot ignores it.
	ResumeInterruptedTurn bool
	// NoInitialTurn opens a persistent session without submitting a first
	// turn: the process starts (resuming SessionID when Resume is set) and
	// waits for input. Only meaningful with Open and an empty prompt; the
	// session starts Idle instead of Running.
	NoInitialTurn bool
	// ControlMetadata is passed to the per-execution transport through
	// ExecutionContext. Keys and values are provider/integration-defined.
	ControlMetadata map[string]string

	// Model selection (per-execution override)
	Model         string
	FallbackModel string
	// Effort is the Claude Code reasoning effort for this execution.
	Effort string

	// Execution control
	MaxTurns int

	// Tool filtering (per-execution override)
	AllowedTools    []string
	DisallowedTools []string

	// Tools, when not empty, names the only built-in tools that exist in the
	// run (Claude Code's --tools). AllowedTools only skips the prompt for
	// what it names; it takes nothing away.
	Tools []string
	// SafeMode starts without the user's and project's own customizations,
	// hooks, plugins and MCP servers among them (Claude Code's --safe-mode).
	// It keeps the allow rules of their settings files: SettingSources is
	// what leaves those out.
	SafeMode bool
	// SettingSources, when not nil, names the settings files to load (Claude
	// Code's --setting-sources). Empty loads none, so no user or project
	// permission rule or hook applies; SettingsPath still does, and the host
	// supplies what else it needs (Env, Model). Nil keeps the CLI's default.
	SettingSources *string

	// ToolsOff turns groups of the agent's own tools off, in order (after
	// DisallowedTools, which names the agent's tools directly).
	ToolsOff []ToolGroup
	// HostToolsAllowed are host tool servers (MCP) whose tools run without
	// an approval prompt.
	HostToolsAllowed []string
	// EagerHostTools loads the host's tools with the session's first model
	// request instead of leaving the model to discover them (Claude Code
	// otherwise defers MCP tools behind its tool search, which small or
	// compatible models may never call).
	EagerHostTools bool

	// MCP servers (per-execution override)
	MCPServers map[string]interface{}
	// MCPConfigPath is an additional Claude MCP config file, useful for
	// credentials that must not appear in process arguments.
	MCPConfigPath   string
	StrictMcpConfig bool

	// AdditionalMCPConfigPaths are loaded after MCPConfigPath.
	AdditionalMCPConfigPaths []string

	// System prompts (per-execution override)
	CustomSystemPrompt string
	AppendSystemPrompt string

	// OutputStyle is how the agent should write its messages, above all the
	// last one of a turn (length, structure, tone), as instructions. Empty
	// leaves the agent's own way. The adapter decides where it goes: Claude
	// Code puts it at the end of the system prompt (projects/.design/output-style.md).
	OutputStyle string

	// Permission mode (per-execution override)
	PermissionMode string

	// PromptSuggestions asks the agent to predict the user's next prompt after
	// each turn (Claude Code's --prompt-suggestions, stream-json only). An
	// agent that cannot leaves it out.
	PromptSuggestions bool

	// Settings path (per-execution override)
	SettingsPath string

	// AddDirs are directories the agent works in besides its working
	// directory, read at launch (Claude Code's --add-dir). Unlike
	// permissions.additionalDirectories in the settings file, which only
	// widens the file tools' reach, Claude Code also loads the skills in
	// each one's .claude/skills.
	AddDirs []string

	// PermissionPromptTool specifies the tool for permission prompts (e.g., "stdio")
	// When set to "stdio", permission requests are sent via stdin/stdout for callback handling
	PermissionPromptTool string

	// Stderr, if set, receives the agent process's stderr for this execution
	// (see process.LaunchSpec.Stderr). nil keeps the factory default.
	Stderr io.Writer

	// Store, if set, receives session lifecycle events driven by the runner.
	// When non-nil and SessionID is non-empty the runner calls:
	//   SetRunning  — after the process starts successfully
	//   SetFailed   — if the process fails to start or Wait returns an error
	//   SetCompleted — if Wait returns without error
	Store LifecycleStore
}
