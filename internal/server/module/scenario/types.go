package scenario

import (
	"github.com/tingly-dev/tingly-box/internal/toolconfig"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// ScenarioFlagUpdateRequest represents the request to update a boolean flag
type ScenarioFlagUpdateRequest struct {
	Value bool `json:"value"`
}

// ScenarioStringFlagUpdateRequest represents the request to update a string flag
type ScenarioStringFlagUpdateRequest struct {
	Value string `json:"value"`
}

// ScenarioIntFlagUpdateRequest represents the request to update an integer flag
type ScenarioIntFlagUpdateRequest struct {
	Value int `json:"value"`
}

// ScenarioUpdateRequest represents the request to update a scenario
type ScenarioUpdateRequest struct {
	Scenario typ.RuleScenario  `json:"scenario" binding:"required" example:"claude_code"`
	Flags    typ.ScenarioFlags `json:"flags" binding:"required"`
}

// ProfileCreateRequest represents the request to create or rename a profile
type ProfileCreateRequest struct {
	Name    string `json:"name" binding:"required"`
	Unified bool   `json:"unified,omitempty"` // Deprecated and ignored: Claude Code has no modes (TEP-2197)
}

// ProfileDuplicateRequest represents the request to copy a profile
type ProfileDuplicateRequest struct {
	Name string `json:"name,omitempty" example:"work-copy"` // Optional; empty picks a free "<source>-copy" name
}

// ProfileUpdateRequest represents the request to update a profile
type ProfileUpdateRequest struct {
	Name    string `json:"name,omitempty"`
	Unified *bool  `json:"unified,omitempty"` // Pointer to distinguish zero from unset; nil = no change
	// MCPProfile is the MCP profile a Claude Code profile's launches connect
	// to ("" = none); nil = no change.
	MCPProfile *string `json:"mcp_profile,omitempty"`
}

// ProfileClaudeConfigRequest updates the selected overrides for one Claude Code profile.
type ProfileClaudeConfigRequest struct {
	Preferences  *toolconfig.ClaudeCodePrefs `json:"preferences" binding:"required"`
	DefaultMode  string                 `json:"defaultMode,omitempty"`
	OverrideKeys *[]string              `json:"overrideKeys,omitempty" description:"Explicitly overridden fields. An empty list restores inheritance; omitting the list updates by comparing preferences with the base."`
}

type ProfileClaudeConfigData struct {
	BasePreferences      toolconfig.ClaudeCodePrefs `json:"basePreferences"`
	Preferences          toolconfig.ClaudeCodePrefs `json:"preferences"`
	InheritedDefaultMode string                `json:"inheritedDefaultMode"`
	DefaultMode          string                `json:"defaultMode"`
	OverrideKeys         []string              `json:"overrideKeys"`
	HasOverrides         bool                  `json:"hasOverrides"`
	SettingsPath         string                `json:"settingsPath"`
	SettingsExists       bool                  `json:"settingsExists"`
}

type ProfileClaudeConfigResponse struct {
	Success bool                    `json:"success"`
	Data    ProfileClaudeConfigData `json:"data"`
}

// ScenariosResponse represents the response for getting all scenarios
type ScenariosResponse struct {
	Success bool                 `json:"success" example:"true"`
	Data    []typ.ScenarioConfig `json:"data"`
}

// ScenarioResponse represents the response for a single scenario
type ScenarioResponse struct {
	Success bool               `json:"success" example:"true"`
	Data    typ.ScenarioConfig `json:"data"`
}

// ScenarioFlagResponse represents the response for a scenario flag
type ScenarioFlagResponse struct {
	Success bool `json:"success" example:"true"`
	Data    struct {
		Scenario typ.RuleScenario `json:"scenario" example:"claude_code"`
		Flag     string           `json:"flag" example:"unified"`
		Value    bool             `json:"value" example:"true"`
	} `json:"data"`
}

// ScenarioFlagsData carries every registered flag of one scenario: the typed
// and extension bools, and the string flags.
type ScenarioFlagsData struct {
	Scenario    typ.RuleScenario  `json:"scenario" example:"claude_code"`
	Flags       map[string]bool   `json:"flags"`
	StringFlags map[string]string `json:"string_flags"`
}

// ScenarioFlagsResponse is the batch answer of GET /scenario/:scenario/flags.
type ScenarioFlagsResponse struct {
	Success bool              `json:"success" example:"true"`
	Data    ScenarioFlagsData `json:"data"`
}

// ScenarioUpdateResponse represents the response for updating scenario
type ScenarioUpdateResponse struct {
	Success bool               `json:"success" example:"true"`
	Message string             `json:"message" example:"Scenario config saved successfully"`
	Data    typ.ScenarioConfig `json:"data"`
}

// ScenarioDescriptorsResponse represents the response for listing scenario descriptors
type ScenarioDescriptorsResponse struct {
	Success bool                     `json:"success" example:"true"`
	Data    []typ.ScenarioDescriptor `json:"data"`
}

// ClaudeCodeSlotRequest gives a Claude Code model slot a rule of its own
// (enabled) or hands it back to the main rule.
type ClaudeCodeSlotRequest struct {
	Enabled bool `json:"enabled"`
}

// ClaudeCodeSlotsData lists the slots that have a rule of their own in a
// unified-mode Claude Code scenario; Rule is the toggled slot's rule.
type ClaudeCodeSlotsData struct {
	Slots []string  `json:"slots"`
	Rule  *typ.Rule `json:"rule,omitempty"`
}

type ClaudeCodeSlotsResponse struct {
	Success bool                `json:"success"`
	Data    ClaudeCodeSlotsData `json:"data"`
}

// ClaudeCodeUseProfileRequest names the profile (ID or name) whose routing the
// default Claude Code config is overwritten with.
type ClaudeCodeUseProfileRequest struct {
	Profile string `json:"profile" binding:"required" example:"p1"`
}

type ClaudeCodeUseProfileResponse struct {
	Success bool `json:"success"`
}
