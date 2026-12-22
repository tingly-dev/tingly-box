package config

import (
	"testing"

	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// TestScenarioStringFlag_MCPProfile covers the scenario-level "MCP" choice.
// The main scenario stores it as a scenario flag; a Claude Code profile's
// choice stays on the profile (ProfileMeta.MCPProfile, what its launches
// read) and never inherits the main scenario's.
func TestScenarioStringFlag_MCPProfile(t *testing.T) {
	cfg, err := NewConfig(WithConfigDir(t.TempDir()))
	if err != nil {
		t.Fatalf("NewConfig: %v", err)
	}
	if err := cfg.SetToolConfig(ToolTypeMCPRuntime, &typ.MCPRuntimeConfig{Profiles: []typ.MCPProfile{{ID: "prof-1a2b3c4d", Name: "Work"}}}); err != nil {
		t.Fatalf("SetToolConfig: %v", err)
	}
	profile, err := cfg.CreateProfile(typ.ScenarioClaudeCode, "work")
	if err != nil {
		t.Fatalf("CreateProfile: %v", err)
	}
	profiled := typ.ProfiledScenarioName(typ.ScenarioClaudeCode, profile.ID)

	// Main scenario: stored on the scenario, so a profile does not inherit it.
	if err := cfg.SetScenarioStringFlag(typ.ScenarioClaudeCode, constant.FlagMCPProfile, typ.MCPDefaultProfileID); err != nil {
		t.Fatalf("SetScenarioStringFlag(main) error: %v", err)
	}
	if got := cfg.GetScenarioStringFlag(typ.ScenarioClaudeCode, constant.FlagMCPProfile); got != typ.MCPDefaultProfileID {
		t.Fatalf("GetScenarioStringFlag(main) = %q, want %q", got, typ.MCPDefaultProfileID)
	}
	if got := cfg.GetScenarioStringFlag(profiled, constant.FlagMCPProfile); got != "" {
		t.Fatalf("GetScenarioStringFlag(profile) = %q, want empty: a profile's choice is never inherited", got)
	}

	// Profile: stored on the profile, where its launches read it.
	if err := cfg.SetScenarioStringFlag(profiled, constant.FlagMCPProfile, "prof-1a2b3c4d"); err != nil {
		t.Fatalf("SetScenarioStringFlag(profile) error: %v", err)
	}
	stored, ok := cfg.GetProfile(typ.ScenarioClaudeCode, profile.ID)
	if !ok || stored.MCPProfile != "prof-1a2b3c4d" {
		t.Fatalf("GetProfile().MCPProfile = %q, %v; want prof-1a2b3c4d, true", stored.MCPProfile, ok)
	}
	if got := cfg.GetScenarioStringFlag(profiled, constant.FlagMCPProfile); got != "prof-1a2b3c4d" {
		t.Fatalf("GetScenarioStringFlag(profile) = %q, want prof-1a2b3c4d", got)
	}
	if got := cfg.GetScenarioStringFlag(typ.ScenarioClaudeCode, constant.FlagMCPProfile); got != typ.MCPDefaultProfileID {
		t.Fatalf("the main scenario's choice changed to %q", got)
	}

	// An unknown MCP profile is refused and changes nothing.
	if err := cfg.SetScenarioStringFlag(profiled, constant.FlagMCPProfile, "prof-gone"); err == nil {
		t.Fatal("SetScenarioStringFlag with an unknown MCP profile: want error, got nil")
	}
	if got := cfg.GetScenarioStringFlag(profiled, constant.FlagMCPProfile); got != "prof-1a2b3c4d" {
		t.Fatalf("a refused choice changed the value to %q", got)
	}

	// Empty clears.
	if err := cfg.SetScenarioStringFlag(profiled, constant.FlagMCPProfile, ""); err != nil {
		t.Fatalf("SetScenarioStringFlag(profile, empty) error: %v", err)
	}
	if got := cfg.GetScenarioStringFlag(profiled, constant.FlagMCPProfile); got != "" {
		t.Fatalf("GetScenarioStringFlag(profile) after clearing = %q, want empty", got)
	}
}

// A rejected or profile-stored mcp_profile write must not leave a blank
// scenario config entry behind.
func TestSetMCPProfileCreatesNoScenarioEntry(t *testing.T) {
	cfg := newSlotTestConfig(t)
	profile := typ.RuleScenario("claude_code:p1")
	before := len(cfg.Scenarios)

	if err := cfg.SetScenarioStringFlag(profile, constant.FlagMCPProfile, "no-such-profile"); err == nil {
		t.Fatal("expected an unknown MCP profile to be rejected")
	}
	if len(cfg.Scenarios) != before {
		t.Errorf("rejected write left %d scenario entries, want %d", len(cfg.Scenarios), before)
	}
}
