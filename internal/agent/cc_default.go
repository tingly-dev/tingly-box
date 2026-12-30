package agent

import (
	"fmt"

	serverconfig "github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// ClaudeCodeDefaultEnv is the env (sorted KEY=VALUE) that points Claude Code
// at the local gateway's claude_code scenario for the connection default (no
// named profile): the AgentConfigDefault preset against cfg.LocalBaseURL()
// and the model token.
func ClaudeCodeDefaultEnv(cfg *serverconfig.Config) ([]string, error) {
	resolved, err := ResolveAgentConfig(cfg, AgentConfigRequest{
		Preset:       AgentConfigDefault,
		ScenarioPath: string(typ.ScenarioClaudeCode),
		BaseURL:      cfg.LocalBaseURL(),
		APIKey:       cfg.GetModelToken(),
	})
	if err != nil {
		return nil, fmt.Errorf("build claude code env: %w", err)
	}
	return resolved.EnvList(), nil
}

// ClaudeCodeDefaultModel is the request model the main claude_code scenario's
// default tier resolves to (ANTHROPIC_MODEL before Omit).
func ClaudeCodeDefaultModel(cfg *serverconfig.Config) string {
	return defaultModelFor(cfg, string(typ.ScenarioClaudeCode), false)
}
