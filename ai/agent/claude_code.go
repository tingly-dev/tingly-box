package agent

import "fmt"

// ClaudeCodeConfig is Claude Code's entry in the registry. Its settings are
// built and written by tingly-box itself (internal/agent
// ApplyMainClaudeCodeSettings, shared by the Web UI and the CLI), so only
// restoring from backup lives here.
type ClaudeCodeConfig struct{}

// Apply is not used: tingly-box applies Claude Code through
// internal/agent.ApplyMainClaudeCodeSettings.
func (c *ClaudeCodeConfig) Apply(any) (*ApplyAgentResult, error) {
	return nil, fmt.Errorf("claude code settings are applied by tingly-box's internal/agent")
}

// Restore restores Claude Code configuration from backup
func (c *ClaudeCodeConfig) Restore() (*RestoreAgentResult, error) {
	return RestoreAgent(AgentTypeClaudeCode)
}
