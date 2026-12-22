package config

import (
	"testing"

	"github.com/tingly-dev/tingly-box/internal/typ"
)

func TestRuleGrokCLIVersion(t *testing.T) {
	cfg, err := NewConfig(WithConfigDir(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	rule := typ.Rule{UUID: "grok-version", Scenario: typ.ScenarioOpenAI, RequestModel: "grok",
		Flags: typ.RuleFlags{GrokCLIVersion: "1.2.3"}}
	if err := cfg.AddRule(rule); err != nil {
		t.Fatal(err)
	}
	rule.Flags.GrokCLIVersion = "1.2.3\r\nX-Test: injected"
	if err := cfg.UpdateRule(rule.UUID, rule); err == nil {
		t.Fatal("UpdateRule accepted an invalid CLI version")
	}
	rule.UUID, rule.RequestModel = "grok-version-bad", "grok-bad"
	if err := cfg.AddRule(rule); err == nil {
		t.Fatal("AddRule accepted an invalid CLI version")
	}
}
