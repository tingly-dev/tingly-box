package config

import (
	"testing"

	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// TestScenarioStringFlag_WebTool covers the scenario-level "Web Tool" quick
// toggle: it round-trips through the generic string-flag API, rejects unknown
// tool names (reusing the rule-flag validator), and clears to empty.
func TestScenarioStringFlag_WebTool(t *testing.T) {
	cfg, err := NewConfig(WithConfigDir(t.TempDir()))
	if err != nil {
		t.Fatalf("NewConfig: %v", err)
	}
	scenario := typ.ScenarioClaudeCode

	if err := cfg.SetScenarioStringFlag(scenario, constant.FlagWebTool, "mcp_web_search,mcp_web_fetch"); err != nil {
		t.Fatalf("SetScenarioStringFlag(web_tool) error: %v", err)
	}
	if got := cfg.GetScenarioStringFlag(scenario, constant.FlagWebTool); got != "mcp_web_search,mcp_web_fetch" {
		t.Fatalf("GetScenarioStringFlag(web_tool) = %q, want %q", got, "mcp_web_search,mcp_web_fetch")
	}

	if err := cfg.SetScenarioStringFlag(scenario, constant.FlagWebTool, "mcp_web_unknown"); err == nil {
		t.Fatalf("SetScenarioStringFlag(web_tool) with unknown tool: want error, got nil")
	}

	if err := cfg.SetScenarioStringFlag(scenario, constant.FlagWebTool, ""); err != nil {
		t.Fatalf("SetScenarioStringFlag(web_tool, empty) error: %v", err)
	}
	if got := cfg.GetScenarioStringFlag(scenario, constant.FlagWebTool); got != "" {
		t.Fatalf("GetScenarioStringFlag(web_tool) after clear = %q, want empty", got)
	}
}
