package tbclient

import (
	"context"
	"fmt"
	"path/filepath"

	tbagent "github.com/tingly-dev/tingly-box/internal/agent"
	serverconfig "github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// TBClient defines the interface for remote control interactions with the
// tingly-box server. Both an in-memory implementation (TBClientImpl, for
// in-process use) and an HTTP implementation (HTTPTBClient, for
// out-of-process use) satisfy this interface.
type TBClient interface {
	// GetClaudeCodeEnv returns the environment variables (KEY=VALUE) that point
	// the Claude Code CLI at the tingly-box gateway's claude_code scenario.
	GetClaudeCodeEnv(ctx context.Context) ([]string, error)

	// GetClaudeCodeSettingsPathForProfile materializes a Claude Code profile's
	// settings.json and returns its path for the --settings CLI flag.
	// Returns ("", nil) for an empty profileID.
	GetClaudeCodeSettingsPathForProfile(ctx context.Context, profileID string) (string, error)

	// GetHTTPEndpointForScenario returns HTTP endpoint configuration for a scenario.
	GetHTTPEndpointForScenario(ctx context.Context, scenario typ.RuleScenario) (*HTTPEndpointConfig, error)

	// GetDataDir returns the data directory path for storing sessions and other data.
	GetDataDir() string
}

// HTTPEndpointConfig represents HTTP endpoint configuration for a scenario.
type HTTPEndpointConfig struct {
	BaseURL string
	APIKey  string
}

// ---------------------------------------------------------------------------
// TBClientImpl — in-memory implementation (same-process)
// ---------------------------------------------------------------------------

// TBClientImpl implements TBClient via direct in-memory config access.
// Use this when the consumer runs in the same process as the server.
type TBClientImpl struct {
	config *serverconfig.Config
}

// NewTBClient creates a new in-memory TB client instance.
func NewTBClient(cfg *serverconfig.Config) *TBClientImpl {
	return &TBClientImpl{config: cfg}
}

// GetClaudeCodeEnv builds the env vars needed to route the Claude Code CLI
// through the local tingly-box gateway for the connection default (no named
// profile). It runs the shared agent config resolver in its ProjectDefault
// preset: tb's canonical defaults, then the user's main Claude Code settings
// key-for-key (including unknown keys), then rule-derived model slots and the
// server connection values. Basing it on the layered resolver also carries the
// settings env into a sandboxed thread, whose HOME cannot read settings.json.
func (c *TBClientImpl) GetClaudeCodeEnv(ctx context.Context) ([]string, error) {
	port := c.config.GetServerPort()
	if port == 0 {
		port = 12580
	}
	host := c.config.GetServerHost()
	baseURL := fmt.Sprintf("http://%s:%d", host, port)

	resolved, err := tbagent.ResolveAgentConfig(c.config, tbagent.AgentConfigRequest{
		Preset:       tbagent.AgentConfigProjectDefault,
		ScenarioPath: string(typ.ScenarioClaudeCode),
		BaseURL:      baseURL,
		APIKey:       c.config.GetModelToken(),
	})
	if err != nil {
		return nil, fmt.Errorf("build claude code env: %w", err)
	}
	return resolved.EnvList(), nil
}

// ClaudeCodeDefaultModel is the request model Claude Code is pointed at by
// default (ANTHROPIC_MODEL in GetClaudeCodeEnv): the claude_code scenario's
// default tier, which its routing rules resolve.
func (c *TBClientImpl) ClaudeCodeDefaultModel() string {
	return c.resolveClaudeCodeModels().def
}

// GetClaudeCodeSettingsPathForProfile materializes the profiled scenario
// settings file and returns its path for the --settings CLI flag.
func (c *TBClientImpl) GetClaudeCodeSettingsPathForProfile(ctx context.Context, profileID string) (string, error) {
	if profileID == "" {
		return "", nil
	}

	meta, found := c.config.GetProfile(typ.ScenarioClaudeCode, profileID)
	if !found {
		return "", fmt.Errorf("claude code profile %q not found", profileID)
	}

	port := c.config.GetServerPort()
	if port == 0 {
		port = 12580
	}
	host := c.config.GetServerHost()
	baseURL := fmt.Sprintf("http://%s:%d", host, port)
	apiKey := c.config.GetModelToken()
	scenarioPath := string(typ.ProfiledScenarioName(typ.ScenarioClaudeCode, meta.ID))

	_, settingsPath, err := tbagent.MaterializeAgentConfig(c.config, tbagent.AgentConfigRequest{
		Preset:       tbagent.AgentConfigProfile,
		ScenarioPath: scenarioPath,
		Profile:      &meta,
		BaseURL:      baseURL,
		APIKey:       apiKey,
	})
	if err != nil {
		return "", fmt.Errorf("materialize claude code profile %q settings: %w", profileID, err)
	}
	return settingsPath, nil
}

// GetHTTPEndpointForScenario returns HTTP endpoint configuration for a scenario.
func (c *TBClientImpl) GetHTTPEndpointForScenario(ctx context.Context, scenario typ.RuleScenario) (*HTTPEndpointConfig, error) {
	if _, err := c.findFirstRuleForScenario(scenario); err != nil {
		return nil, fmt.Errorf("failed to get rule for scenario %s: %w", scenario, err)
	}

	port := c.config.GetServerPort()
	if port == 0 {
		port = 12580
	}
	host := c.config.GetServerHost()
	scenarioPath := GetScenarioEndpointPath(scenario)
	baseURL := fmt.Sprintf("http://%s:%d%s", host, port, scenarioPath)
	apiKey := c.config.GetModelToken()

	return &HTTPEndpointConfig{
		BaseURL: baseURL,
		APIKey:  apiKey,
	}, nil
}

// GetDataDir returns the data directory path for storing sessions and other data.
func (c *TBClientImpl) GetDataDir() string {
	if c.config == nil {
		return ""
	}
	configDir := c.config.ConfigDir
	if configDir == "" {
		return filepath.Join(".", "data")
	}
	return filepath.Join(configDir, "data")
}

// ---------------------------------------------------------------------------
// Internal helpers
// ---------------------------------------------------------------------------

// claudeCodeModels holds the request-model name for each Claude Code model tier.
type claudeCodeModels struct {
	def, haiku, sonnet, opus, subagent, fable string
}

// resolveClaudeCodeModels resolves the per-tier request models of the main
// claude_code scenario through the same resolver as the settings file.
func (c *TBClientImpl) resolveClaudeCodeModels() claudeCodeModels {
	m, _ := tbagent.ClaudeCodeSlotModels(c.config, string(typ.ScenarioClaudeCode), false)
	return claudeCodeModels{
		def:      m["ANTHROPIC_MODEL"],
		haiku:    m["ANTHROPIC_DEFAULT_HAIKU_MODEL"],
		sonnet:   m["ANTHROPIC_DEFAULT_SONNET_MODEL"],
		opus:     m["ANTHROPIC_DEFAULT_OPUS_MODEL"],
		subagent: m["CLAUDE_CODE_SUBAGENT_MODEL"],
		fable:    m["ANTHROPIC_DEFAULT_FABLE_MODEL"],
	}
}

// findFirstRuleForScenario finds the first active rule for the given scenario.
func (c *TBClientImpl) findFirstRuleForScenario(scenario typ.RuleScenario) (*typ.Rule, error) {
	rules := c.config.GetRequestConfigs()
	for i, rule := range rules {
		if rule.GetScenario() == scenario && rule.Active {
			return &rules[i], nil
		}
	}
	return nil, fmt.Errorf("no active rules found for scenario: %s", scenario)
}

// GetScenarioEndpointPath returns the endpoint path for a scenario.
// Exported because the HTTP client also needs it.
func GetScenarioEndpointPath(scenario typ.RuleScenario) string {
	switch scenario.Base() {
	case typ.ScenarioSmartGuide:
		return "/tingly/_smart_guide"
	case typ.ScenarioClaudeCode:
		return "/tingly/claude_code"
	case typ.ScenarioOpenCode:
		return "/tingly/opencode"
	case typ.ScenarioPi:
		return "/tingly/pi"
	case typ.ScenarioWorkBuddy:
		return "/tingly/workbuddy"
	case typ.ScenarioDsh:
		return "/tingly/dsh"
	case typ.ScenarioXcode:
		return "/tingly/xcode"
	case typ.ScenarioVSCode:
		return "/tingly/vscode"
	case typ.ScenarioCursor:
		return "/tingly/cursor"
	case typ.ScenarioTeam:
		return "/tingly/team"
	case typ.ScenarioCustom:
		return "/tingly/custom"
	default:
		return "/tingly/openai"
	}
}
