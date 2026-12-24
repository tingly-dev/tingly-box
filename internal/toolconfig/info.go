package toolconfig

import "github.com/tingly-dev/tingly-box/internal/typ"

// Display paths shared by apply reporting and backup restoration.
const (
	claudeSettingsDisplayPath   = "~/.claude/settings.json"
	claudeOnboardingDisplayPath = "~/.claude.json"
	codexConfigPath             = "~/.codex/config.toml"
	codexAuthPath               = "~/.codex/auth.json"
	openCodeConfigPath          = "~/.config/opencode/opencode.json"
	dshSettingsPath             = "$DSH_HOME/settings.yaml"
	dshCredentialsPath          = "$DSH_HOME/.credentials.yaml"
)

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

	// Scenario is the corresponding routing rule scenario
	Scenario typ.RuleScenario

	// DefaultModel seeds the routing rule when the CLI supplies a provider.
	DefaultModel string `json:"-"`
}

// ListAgentInfo returns information about all supported agent types
func ListAgentInfo() []AgentInfo {
	return []AgentInfo{
		{
			Type:        AgentTypeClaudeCode,
			Name:        "Claude Code",
			Description: "Claude Code CLI agent (@cc)",
			ConfigFiles: []string{
				claudeSettingsDisplayPath,
				claudeOnboardingDisplayPath,
			},
			Scenario: typ.ScenarioClaudeCode, DefaultModel: "cc",
		},
		{
			Type:        AgentTypeOpenCode,
			Name:        "OpenCode",
			Description: "OpenCode IDE extension",
			ConfigFiles: []string{
				openCodeConfigPath,
			},
			Scenario: typ.ScenarioOpenCode, DefaultModel: "tingly-opencode",
		},
		{
			Type:        AgentTypeCodex,
			Name:        "Codex",
			Description: "OpenAI Codex CLI",
			ConfigFiles: []string{
				codexConfigPath,
				codexAuthPath,
			},
			Scenario: typ.ScenarioCodex, DefaultModel: "tingly-codex",
		},
		{
			Type:        AgentTypeDsh,
			Name:        "DeepSeek Harness",
			Description: "DeepSeek Harness CLI (dsh)",
			ConfigFiles: []string{
				dshSettingsPath,
				dshCredentialsPath,
			},
			Scenario: typ.ScenarioDsh, DefaultModel: "tingly-dsh",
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
