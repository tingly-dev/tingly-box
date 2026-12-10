package agentboot

import (
	"errors"
	"fmt"
)

// SessionConfig is what a host grants a session beyond its working directory,
// in agent-neutral terms (.design/agentboot-primitives.md §2, "会话"). The
// agent's adapter writes it in the agent's own form (Claude Code: a settings
// file) through [ConfigRenderer]; the host only says what to allow.
type SessionConfig struct {
	// Base is an agent-native config file to build on (a profile's), "" for
	// none. Its own entries stay and come first.
	Base string
	// MemoryDir is where the agent keeps its own memory.
	MemoryDir string
	// Directories the agent may reach besides its working directory.
	Directories []string
	// Shared directories the agent may read and write without asking, in
	// every permission mode.
	Shared []SharedDir
	// Readable roots the agent may read without asking.
	Readable []string
	// Allow, Ask and Deny are permission rules in the "Tool(pattern)" form,
	// naming the agent's own tools; an adapter maps them to its agent.
	Allow, Ask, Deny []string
	// Isolated closes the agent's own channel between sessions: no other
	// session can start a turn here or be listed, and a message out may only
	// continue one of the session's own subagents (the host's tools are the
	// channel instead).
	Isolated bool
	// HostTools are host tool servers (MCP) whose tools run without asking.
	HostTools []string
	// Granted are what a person allowed on a permission card, in order.
	Granted []Grant
}

// SharedDir is a directory a session may write to freely. About says what
// it is and Writes why writing there is fine: the agent's own safety review
// (Claude Code's auto-mode classifier) reads both.
type SharedDir struct {
	Path, About, Writes string
}

// Grant is one thing a person allowed: an exact shell command line, or a
// permission rule.
type Grant struct {
	Command string
	Rule    string
}

// ConfigRenderer is implemented by an [Agent] that turns a [SessionConfig]
// into the config file its sessions read. Optional.
type ConfigRenderer interface {
	RenderSessionConfig(c SessionConfig) ([]byte, error)
}

// ErrConfigUnsupported is returned by [AgentService.RenderSessionConfig] for
// an agent without a [ConfigRenderer].
var ErrConfigUnsupported = errors.New("agentboot: agent cannot write a session config")

// RenderSessionConfig renders c for the agent of agentType (the default when
// empty); the host writes the bytes where the session's launch will find
// them (ExecutionOptions.SettingsPath).
func (s *AgentService) RenderSessionConfig(agentType AgentType, c SessionConfig) ([]byte, error) {
	agent, err := s.resolveAgent(agentType)
	if err != nil {
		return nil, err
	}
	r, ok := agent.(ConfigRenderer)
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrConfigUnsupported, agent.Type())
	}
	return r.RenderSessionConfig(c)
}

// SessionState is the lifecycle state of a [PersistentSession].
type SessionState string

const (
	// SessionStateIdle: no turn is in flight; Send is ready to accept one.
	SessionStateIdle SessionState = "idle"
	// SessionStateRunning: a turn is in flight (Open's first prompt, or a
	// call to Send).
	SessionStateRunning SessionState = "running"
	// SessionStateClosing: Close has been called; the underlying process is
	// shutting down.
	SessionStateClosing SessionState = "closing"
	// SessionStateTerminated: the process has exited, whether from a
	// graceful Close or an unexpected crash. Events() has closed.
	SessionStateTerminated SessionState = "terminated"
)

// LifecycleStore receives session lifecycle transitions from the agentboot runner.
// remote/session.Manager implements this interface; the interface lives here
// so the runner has no dependency on the bot or remote layers.
//
// The runner calls:
//   - SetRunning after the process starts successfully
//   - SetFailed if the process fails to start or Wait returns an error
//   - SetCompleted if Wait returns without error
type LifecycleStore interface {
	SetRunning(id string) bool
	SetCompleted(id, response string) bool
	SetFailed(id, errMsg string) bool
}
