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

// ToolGroup names a group of an agent's own tools a host can turn off
// (ExecutionOptions.ToolsOff); the adapter knows which tools are in it.
type ToolGroup string

const (
	ToolShell        ToolGroup = "shell"         // run commands
	ToolFiles        ToolGroup = "files"         // write and edit files
	ToolSearch       ToolGroup = "search"        // find files and text
	ToolSubagents    ToolGroup = "subagents"     // start subagents
	ToolWeb          ToolGroup = "web"           // fetch and search the web
	ToolNotebook     ToolGroup = "notebook"      // edit notebooks
	ToolAskUser      ToolGroup = "ask_user"      // ask the user a question of its own
	ToolCrossSession ToolGroup = "cross_session" // message or list other sessions
	ToolScheduling   ToolGroup = "scheduling"    // the agent's own schedulers
)
