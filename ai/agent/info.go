package agent

// AgentInfo provides information about an agent type
type AgentInfo struct {
	// Type is the agent type
	Type AgentType

	// Name is the display name
	Name string

	// Description is a brief description
	Description string

	// ConfigFiles lists the configuration files this agent uses
	ConfigFiles []string
}

// ListAgentInfo returns information about all supported agent types
func ListAgentInfo() []AgentInfo {
	return []AgentInfo{
		{
			Type:        AgentTypeClaudeCode,
			Name:        "Claude Code",
			Description: "Claude Code CLI",
			ConfigFiles: []string{
				"~/.claude/settings.json",
				"~/.claude.json",
			},
		},
		{
			Type:        AgentTypeOpenCode,
			Name:        "OpenCode",
			Description: "OpenCode coding agent",
			ConfigFiles: []string{
				"~/.config/opencode/opencode.json",
			},
		},
		{
			Type:        AgentTypeCodex,
			Name:        "Codex",
			Description: "OpenAI Codex CLI",
			ConfigFiles: []string{
				"~/.codex/config.toml",
				"~/.codex/auth.json",
			},
		},
		{
			Type:        AgentTypeDsh,
			Name:        "DeepSeek Harness",
			Description: "DeepSeek Harness CLI (dsh)",
			ConfigFiles: []string{
				"$DSH_HOME/settings.yaml",
				"$DSH_HOME/.credentials.yaml",
			},
		},
	}
}

// GetAgentInfo returns information about a specific agent type
func GetAgentInfo(agentType AgentType) (AgentInfo, bool) {
	for _, info := range ListAgentInfo() {
		if info.Type == agentType {
			return info, true
		}
	}
	return AgentInfo{}, false
}
