package agent

// AgentType represents the type of AI agent to configure
type AgentType string

const (
	// AgentTypeClaudeCode represents Claude Code agent
	AgentTypeClaudeCode AgentType = "claude-code"

	// AgentTypeOpenCode represents the OpenCode coding agent
	AgentTypeOpenCode AgentType = "opencode"

	// AgentTypeCodex represents the OpenAI Codex CLI
	AgentTypeCodex AgentType = "codex"

	// AgentTypeDsh represents the DeepSeek Harness CLI
	AgentTypeDsh AgentType = "dsh"
)

// String returns the string representation of AgentType
func (at AgentType) String() string {
	return string(at)
}

// IsValid checks if the AgentType is valid
func (at AgentType) IsValid() bool {
	switch at {
	case AgentTypeClaudeCode, AgentTypeOpenCode, AgentTypeCodex, AgentTypeDsh:
		return true
	default:
		return false
	}
}
