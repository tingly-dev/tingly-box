package config

import (
	"fmt"

	"github.com/sirupsen/logrus"

	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// ============
// Scenario Configuration
// ============

// GetScenarios returns all scenario configurations
func (c *Config) GetScenarios() []typ.ScenarioConfig {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.Scenarios == nil {
		return []typ.ScenarioConfig{}
	}
	return c.Scenarios
}

// GetScenarioConfig returns the configuration for a specific scenario
func (c *Config) GetScenarioConfig(scenario typ.RuleScenario) *typ.ScenarioConfig {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.scenarioConfigLocked(scenario)
}

// scenarioConfigLocked returns the scenario config without acquiring the mutex.
// Callers must hold at least a read lock.
// It is an exact match: a profiled scenario (e.g., "claude_code:p1") never
// reads its base's config. Plugins and flags are each scope's own; a profile
// shares only Claude Code's base configuration, which lives outside this config.
func (c *Config) scenarioConfigLocked(scenario typ.RuleScenario) *typ.ScenarioConfig {
	for i := range c.Scenarios {
		if c.Scenarios[i].Scenario == scenario {
			return &c.Scenarios[i]
		}
	}
	return nil
}

// SetScenarioConfig updates or creates a scenario configuration
func (c *Config) SetScenarioConfig(config typ.ScenarioConfig) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	// Check if scenario already exists and update it
	for i := range c.Scenarios {
		if c.Scenarios[i].Scenario == config.Scenario {
			c.Scenarios[i] = config
			return c.saveLocked()
		}
	}

	// Add new scenario config
	c.Scenarios = append(c.Scenarios, config)
	return c.saveLocked()
}

// setClaudeCodeModeRulesActiveLocked switches the main scenario's unified and
// per-tier rules on or off together. Only the 20261022 migration still uses it;
// slots are toggled one by one (cc_slots.go).
func (c *Config) setClaudeCodeModeRulesActiveLocked(unifiedActive, separateActive bool) {
	for i := range c.Rules {
		rule := &c.Rules[i]
		if !rule.GetScenario().Is(typ.ScenarioClaudeCode) {
			continue
		}
		if claudeCodeUnifiedRuleUUIDs[rule.UUID] {
			rule.Active = unifiedActive
			continue
		}
		if claudeCodeSeparateRuleUUIDs[rule.UUID] {
			rule.Active = separateActive
		}
	}
}

// GetScenarioFlag reads a scenario flag.
func (c *Config) GetScenarioFlag(scenario typ.RuleScenario, flagName string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	config := c.scenarioConfigLocked(scenario)
	if flagName == constant.FlagSkipUsage {
		return config != nil && config.Flags.SkipUsage
	}
	if config != nil {
		if val, ok := config.Extensions[flagName].(bool); ok {
			return val
		}
	}
	// Unset: off, except the power-ups that default on (global only).
	return scenario == typ.ScenarioGlobal && constant.DefaultOnExtensionFlags[flagName]
}

// HasScenarioFlag reports whether an extension flag was ever set for the
// scenario, on or off (GetScenarioFlag reads an unset flag as its default:
// off, or on for constant.DefaultOnExtensionFlags in the global scenario).
func (c *Config) HasScenarioFlag(scenario typ.RuleScenario, flagName string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	config := c.scenarioConfigLocked(scenario)
	if config == nil || config.Extensions == nil {
		return false
	}
	_, ok := config.Extensions[flagName].(bool)
	return ok
}

// findOrCreateScenarioConfigLocked returns the scenario config to mutate for a
// Set*Flag call, creating a blank entry when the scenario has none yet. A
// profiled scenario starts blank too: it does not fork its base's flags.
// Callers must hold the write lock.
func (c *Config) findOrCreateScenarioConfigLocked(scenario typ.RuleScenario) *typ.ScenarioConfig {
	for i := range c.Scenarios {
		if c.Scenarios[i].Scenario == scenario {
			return &c.Scenarios[i]
		}
	}
	c.Scenarios = append(c.Scenarios, typ.ScenarioConfig{
		Scenario:   scenario,
		Flags:      typ.ScenarioFlags{},
		Extensions: make(map[string]interface{}),
	})
	return &c.Scenarios[len(c.Scenarios)-1]
}

// ScenarioFlagHook is told about every successful SetScenarioFlag, after the
// config lock is released (an extension switch can react, e.g. Infer adds or
// disables its builtin providers).
type ScenarioFlagHook func(scenario typ.RuleScenario, flagName string, value bool)

// RegisterScenarioFlagHook adds a hook called after each successful flag write.
func (c *Config) RegisterScenarioFlagHook(hook ScenarioFlagHook) {
	c.hookMu.Lock()
	defer c.hookMu.Unlock()
	c.scenarioFlagHooks = append(c.scenarioFlagHooks, hook)
}

// SetScenarioFlag sets a specific flag value for a scenario
func (c *Config) SetScenarioFlag(scenario typ.RuleScenario, flagName string, value bool) error {
	if err := c.setScenarioFlag(scenario, flagName, value); err != nil {
		return err
	}
	c.hookMu.RLock()
	hooks := append([]ScenarioFlagHook(nil), c.scenarioFlagHooks...)
	c.hookMu.RUnlock()
	for _, hook := range hooks {
		func() {
			defer func() {
				if r := recover(); r != nil {
					logrus.Errorf("Scenario flag hook panic: %v", r)
				}
			}()
			hook(scenario, flagName, value)
		}()
	}
	return nil
}

func (c *Config) setScenarioFlag(scenario typ.RuleScenario, flagName string, value bool) error {
	if !constant.IsScenarioBoolFlag(flagName) {
		return fmt.Errorf("unknown flag name: %s", flagName)
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	config := c.findOrCreateScenarioConfigLocked(scenario)
	if flagName == constant.FlagSkipUsage {
		config.Flags.SkipUsage = value
	} else {
		if config.Extensions == nil {
			config.Extensions = make(map[string]interface{})
		}
		config.Extensions[flagName] = value
	}

	return c.saveLocked()
}

// GetScenarioStringFlag returns a string flag value for a scenario
func (c *Config) GetScenarioStringFlag(scenario typ.RuleScenario, flagName string) string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	config := c.scenarioConfigLocked(scenario)
	if flagName == constant.FlagMCPProfile {
		// A profile's choice is on the profile, whether or not it has a config.
		return c.scenarioMCPProfileLocked(scenario, config)
	}
	if config == nil {
		return ""
	}
	flags := config.Flags
	switch flagName {
	case constant.FlagThinkingEffort:
		return flags.ThinkingEffort
	case constant.FlagRecordingV2:
		return string(flags.RecordingV2)
	case constant.FlagCustomUserAgent:
		return flags.CustomUserAgent
	case constant.FlagWebTool:
		return flags.WebTool
	default:
		return ""
	}
}

// scenarioMCPProfileLocked resolves the mcp_profile string flag. A Claude Code
// profile keeps its choice on the profile (ProfileMeta.MCPProfile, the field
// its launches read), so the profiled name reads it from there and never
// inherits the base scenario's; every other scenario reads its own config.
func (c *Config) scenarioMCPProfileLocked(scenario typ.RuleScenario, config *typ.ScenarioConfig) string {
	if base, profileID := typ.ParseScenarioProfile(scenario); profileID != "" {
		if profile, ok := c.profileLocked(base, profileID); ok {
			return profile.MCPProfile
		}
	}
	if config == nil {
		return ""
	}
	return config.Flags.MCPProfile
}

// ValidateMCPProfileChoice accepts "" (none) or the id of an existing MCP
// profile. The default profile exists before anything about it is saved.
func (c *Config) ValidateMCPProfileChoice(id string) error {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.validateMCPProfileChoiceLocked(id)
}

func (c *Config) validateMCPProfileChoiceLocked(id string) error {
	if id == "" || id == typ.MCPDefaultProfileID {
		return nil
	}
	if runtime := c.mcpRuntimeConfigLocked(); runtime != nil {
		for _, p := range runtime.Profiles {
			if p.ID == id {
				return nil
			}
		}
	}
	return fmt.Errorf("unknown MCP profile %q", id)
}

// setScenarioMCPProfileLocked stores the mcp_profile choice. A profile's choice
// goes on the profile, not into a scenario config next to it (see
// scenarioMCPProfileLocked), and neither path creates a config entry before the
// value is accepted.
func (c *Config) setScenarioMCPProfileLocked(scenario typ.RuleScenario, value string) error {
	if err := c.validateMCPProfileChoiceLocked(value); err != nil {
		return err
	}
	if base, profileID := typ.ParseScenarioProfile(scenario); profileID != "" {
		if _, ok := c.profileLocked(base, profileID); ok {
			return c.setProfileMCPProfileLocked(base, profileID, value)
		}
	}
	c.findOrCreateScenarioConfigLocked(scenario).Flags.MCPProfile = value
	return c.saveLocked()
}

// SetScenarioStringFlag sets a string flag value for a scenario
func (c *Config) SetScenarioStringFlag(scenario typ.RuleScenario, flagName string, value string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if flagName == constant.FlagMCPProfile {
		return c.setScenarioMCPProfileLocked(scenario, value)
	}

	// Find or create the scenario's own config
	config := c.findOrCreateScenarioConfigLocked(scenario)

	// Set the specific flag
	switch flagName {
	case constant.FlagThinkingEffort:
		config.Flags.ThinkingEffort = typ.ThinkingEffortLevel(value)
	case constant.FlagRecordingV2:
		if !typ.IsValidRecordingMode(value) {
			return fmt.Errorf("invalid recording_v2 value: %s (must be empty, a comma-separated set of capture points client_request/upstream_request/upstream_response/final_response, or a legacy mode request/request_response/staged_request_response)", value)
		}
		// Store normalized: legacy enum values become point sets so the config
		// converges on the point-set form as flags are touched.
		config.Flags.RecordingV2 = typ.ParseRecordingMode(value)
	case constant.FlagCustomUserAgent:
		config.Flags.CustomUserAgent = value
	case constant.FlagWebTool:
		// Reuse the rule-flag validator so a scenario toggle cannot persist a
		// tool name the runtime would reject (unknown names fail loudly here).
		if err := (typ.RuleFlags{WebTool: value}).ValidateWebTool(); err != nil {
			return err
		}
		config.Flags.WebTool = value
	default:
		return fmt.Errorf("unknown string flag name: %s", flagName)
	}

	return c.saveLocked()
}

// GetScenarioIntFlag returns an integer flag value for a scenario.
//
// Generic infra for scenario-level integer flags: the HTTP int-flag endpoint
// routes through here. No keys are currently registered (session_affinity moved
// to a rule-only flag), so it returns 0; adding a future scenario int flag is
// just a new case in the switch.
func (c *Config) GetScenarioIntFlag(scenario typ.RuleScenario, flagName string) int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	config := c.scenarioConfigLocked(scenario)
	if config == nil {
		return 0
	}
	switch flagName {
	// No scenario-level int flags currently registered; add cases here.
	default:
		return 0
	}
}

// SetScenarioIntFlag sets an integer flag value for a scenario.
//
// Generic infra (see GetScenarioIntFlag). With no keys registered every flag is
// rejected; adding a future scenario int flag is just a new case in the switch.
func (c *Config) SetScenarioIntFlag(scenario typ.RuleScenario, flagName string, value int) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	switch flagName {
	// No scenario-level int flags currently registered; add cases here, e.g.
	//   case FlagFoo:
	//       config := c.findOrCreateScenarioConfigLocked(scenario)
	//       config.Flags.Foo = value
	//       return c.saveLocked()
	default:
		return fmt.Errorf("unknown int flag name: %s", flagName)
	}
}

// GetScenarioExtensionBool returns a boolean value from scenario extensions.
func (c *Config) GetScenarioExtensionBool(scenario typ.RuleScenario, key string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	config := c.GetScenarioConfig(scenario)
	if config == nil || config.Extensions == nil {
		return false
	}
	val, ok := config.Extensions[key].(bool)
	if !ok {
		return false
	}
	return val
}

// GetScenarioExtensionString returns a string value from scenario extensions.
func (c *Config) GetScenarioExtensionString(scenario typ.RuleScenario, key string) string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	config := c.GetScenarioConfig(scenario)
	if config == nil || config.Extensions == nil {
		return ""
	}
	val, ok := config.Extensions[key].(string)
	if !ok {
		return ""
	}
	return val
}

// SetScenarioExtensions merges extension values into a scenario config.
func (c *Config) SetScenarioExtensions(scenario typ.RuleScenario, values map[string]interface{}) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	// Find or create the scenario's own config
	config := c.findOrCreateScenarioConfigLocked(scenario)

	if config.Extensions == nil {
		config.Extensions = make(map[string]interface{})
	}
	for key, value := range values {
		if value == nil {
			delete(config.Extensions, key)
			continue
		}
		config.Extensions[key] = value
	}
	return c.saveLocked()
}

// GetScenarioRecordingMode returns the effective recording mode for a scenario
// It checks both legacy Recording (bool) and new RecordV2 (RecordingMode)
// Priority: RecordV2 > legacy Recording
func (c *Config) GetScenarioRecordingMode(scenario typ.RuleScenario) typ.RecordingMode {
	c.mu.RLock()
	defer c.mu.RUnlock()

	config := c.GetScenarioConfig(scenario)
	if config == nil {
		return typ.RecordingModeDisabled
	}

	flags := config.Flags

	if flags.RecordingV2 != typ.RecordingModeDisabled {
		return flags.RecordingV2
	}

	return typ.RecordingModeDisabled
}

// IsScenarioRecordingEnabled checks if recording is enabled for a scenario
func (c *Config) IsScenarioRecordingEnabled(scenario typ.RuleScenario) bool {
	return c.GetScenarioRecordingMode(scenario) != typ.RecordingModeDisabled
}
