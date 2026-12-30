package config

import (
	"testing"
	"time"

	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// TestConfig_GetEffectiveAffinity verifies session_affinity is rule-only:
// the rule's own value is used directly, and there is no scenario-level
// inheritance.
func TestConfig_GetEffectiveAffinity(t *testing.T) {
	tests := []struct {
		name      string
		ruleFlags typ.RuleFlags
		wantTTL   time.Duration
	}{
		{
			name:      "rule explicit affinity is used",
			ruleFlags: typ.RuleFlags{SessionAffinity: 1800},
			wantTTL:   1800 * time.Second,
		},
		{
			name:      "rule custom affinity is used",
			ruleFlags: typ.RuleFlags{SessionAffinity: 900},
			wantTTL:   900 * time.Second,
		},
		{
			name:      "zero rule affinity is disabled",
			ruleFlags: typ.RuleFlags{SessionAffinity: 0},
			wantTTL:   0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := NewConfig(WithConfigDir(t.TempDir()))
			if err != nil {
				t.Fatalf("NewConfig error: %v", err)
			}

			rule := &typ.Rule{
				UUID:     "test-rule-uuid",
				Scenario: typ.ScenarioClaudeCode,
				Flags:    tt.ruleFlags,
			}

			got := cfg.GetEffectiveAffinity(rule)
			if got != tt.wantTTL {
				t.Errorf("GetEffectiveAffinity() = %v, want %v", got, tt.wantTTL)
			}
		})
	}
}

// TestScenarioAffinityDoesNotLeakIntoRules verifies that session_affinity is no
// longer inherited from any scenario-level config: a rule with affinity 0 stays
// disabled regardless of its scenario.
func TestScenarioAffinityDoesNotLeakIntoRules(t *testing.T) {
	cfg, err := NewConfig(WithConfigDir(t.TempDir()))
	if err != nil {
		t.Fatalf("NewConfig error: %v", err)
	}

	for _, scenario := range []typ.RuleScenario{
		typ.ScenarioClaudeCode,
		typ.ScenarioClaudeDesktop,
		typ.ScenarioCodex,
		typ.ScenarioVSCode,
		typ.ScenarioOpenAI,
	} {
		rule := &typ.Rule{UUID: "r", Scenario: scenario, Flags: typ.RuleFlags{SessionAffinity: 0}}
		if got := cfg.GetEffectiveAffinity(rule); got != 0 {
			t.Errorf("scenario %s: rule with affinity 0 should be disabled, got %v", scenario, got)
		}
	}
}

// TestProfileScenarioFlagsAreIndependentOfBase verifies that a profiled
// scenario (e.g. "claude_code:p1") never reads its base's flags and that a
// first write to the profile starts from a blank config, not a fork of the
// base: plugins are each scope's own.
func TestProfileScenarioFlagsAreIndependentOfBase(t *testing.T) {
	cfg, err := NewConfig(WithConfigDir(t.TempDir()))
	if err != nil {
		t.Fatalf("NewConfig error: %v", err)
	}

	base := typ.ScenarioClaudeCode
	profile := typ.RuleScenario("claude_code:p1")

	if err := cfg.SetScenarioFlag(base, constant.FlagSkipUsage, true); err != nil {
		t.Fatalf("SetScenarioFlag(base, skip_usage) error: %v", err)
	}
	if err := cfg.SetScenarioStringFlag(base, constant.FlagThinkingEffort, "high"); err != nil {
		t.Fatalf("SetScenarioStringFlag(base, thinking_effort) error: %v", err)
	}
	if err := cfg.SetScenarioExtensions(base, map[string]interface{}{"some_extension": "x"}); err != nil {
		t.Fatalf("SetScenarioExtensions(base) error: %v", err)
	}

	// Before any profile write, nothing reads through to base.
	if cfg.GetScenarioFlag(profile, constant.FlagSkipUsage) {
		t.Errorf("profile read base skip_usage")
	}
	if got := cfg.GetScenarioStringFlag(profile, constant.FlagThinkingEffort); got != "" {
		t.Errorf("profile read base thinking_effort=%q", got)
	}
	if got := cfg.GetScenarioExtensionString(profile, "some_extension"); got != "" {
		t.Errorf("profile read base extension %q", got)
	}

	// A first profile write does not fork the base's flags either.
	if err := cfg.SetScenarioFlag(profile, constant.ExtensionGuardrails, true); err != nil {
		t.Fatalf("SetScenarioFlag(profile, guardrails) error: %v", err)
	}
	if !cfg.GetScenarioFlag(profile, constant.ExtensionGuardrails) {
		t.Errorf("profile-local guardrails write did not persist")
	}
	if cfg.GetScenarioFlag(profile, constant.FlagSkipUsage) {
		t.Errorf("profile forked base skip_usage on first write")
	}
	if got := cfg.GetScenarioStringFlag(profile, constant.FlagThinkingEffort); got != "" {
		t.Errorf("profile forked base thinking_effort=%q on first write", got)
	}
	if cfg.GetScenarioFlag(base, constant.ExtensionGuardrails) {
		t.Errorf("guardrails leaked into the base scenario config")
	}
}

// TestSetScenarioFlag_KnownExtensionBoolFlags round-trips every key in
// constant.KnownExtensionBoolFlags through Set/GetScenarioFlag. This is the
// registry SetScenarioFlag's default case validates against instead of a
// per-flag switch/case (see internal/constant/flag.go) — a flag missing from
// this map is exactly the bug that shipped the bench toggle broken (Set
// rejected it with "unknown flag name" while Get silently read back false),
// so this test fails immediately if a future flag is added to the registry
// but the round trip doesn't actually persist.
func TestSetScenarioFlag_KnownExtensionBoolFlags(t *testing.T) {
	for flagName := range constant.KnownExtensionBoolFlags {
		t.Run(flagName, func(t *testing.T) {
			cfg, err := NewConfig(WithConfigDir(t.TempDir()))
			if err != nil {
				t.Fatalf("NewConfig error: %v", err)
			}

			if v, want := cfg.GetScenarioFlag(typ.ScenarioGlobal, flagName), constant.DefaultOnExtensionFlags[flagName]; v != want {
				t.Fatalf("before any write: got %v, want the default %v", v, want)
			}

			if err := cfg.SetScenarioFlag(typ.ScenarioGlobal, flagName, true); err != nil {
				t.Fatalf("SetScenarioFlag(%q, true) error: %v", flagName, err)
			}
			if v := cfg.GetScenarioFlag(typ.ScenarioGlobal, flagName); !v {
				t.Errorf("GetScenarioFlag(%q) = false after SetScenarioFlag(true)", flagName)
			}

			if err := cfg.SetScenarioFlag(typ.ScenarioGlobal, flagName, false); err != nil {
				t.Fatalf("SetScenarioFlag(%q, false) error: %v", flagName, err)
			}
			if v := cfg.GetScenarioFlag(typ.ScenarioGlobal, flagName); v {
				t.Errorf("GetScenarioFlag(%q) = true after SetScenarioFlag(false)", flagName)
			}
		})
	}
}

// TestSetScenarioFlag_UnknownFlagRejected verifies an unregistered flag name
// (a typo, or a flag key that's meant to be handled some other way, like
// vision_proxy_service's structured value) is rejected loudly by the setter
// rather than silently swallowed into Extensions.
func TestSetScenarioFlag_UnknownFlagRejected(t *testing.T) {
	cfg, err := NewConfig(WithConfigDir(t.TempDir()))
	if err != nil {
		t.Fatalf("NewConfig error: %v", err)
	}

	if err := cfg.SetScenarioFlag(typ.ScenarioGlobal, "totally_made_up_flag", true); err == nil {
		t.Fatalf("expected an error for an unregistered flag name, got nil")
	}
}

func TestBenchNoLongerHasGlobalToggle(t *testing.T) {
	cfg, err := NewConfig(WithConfigDir(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.SetScenarioExtensions(typ.ScenarioGlobal, map[string]interface{}{"bench": false}); err != nil {
		t.Fatal(err)
	}
	if err := cfg.SetScenarioFlag(typ.ScenarioGlobal, "bench", true); err == nil {
		t.Fatal("retired Bench toggle should no longer be settable")
	}
	if value := cfg.GetScenarioConfig(typ.ScenarioGlobal).Extensions["bench"]; value != false {
		t.Fatalf("legacy config was changed: %v", value)
	}
}

func TestRetiredRecordingFlagPreservesLegacyConfig(t *testing.T) {
	cfg, err := NewConfig(WithConfigDir(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.SetScenarioExtensions(typ.ScenarioGlobal, map[string]interface{}{
		"skill_user":               true,
		constant.ExtensionSkillIDE: true,
	}); err != nil {
		t.Fatal(err)
	}
	if err := cfg.SetScenarioFlag(typ.ScenarioGlobal, "skill_user", false); err == nil {
		t.Fatal("retired recording toggle should no longer be settable")
	}
	if err := cfg.SetScenarioFlag(typ.ScenarioGlobal, constant.ExtensionSkillIDE, false); err != nil {
		t.Fatal(err)
	}
	if cfg.GetScenarioFlag(typ.ScenarioGlobal, constant.ExtensionSkillIDE) {
		t.Fatal("Skills toggle should still be writable")
	}
	if value := cfg.GetScenarioConfig(typ.ScenarioGlobal).Extensions["skill_user"]; value != true {
		t.Fatalf("cleanup must retain legacy configuration data, got %v", value)
	}
}

// TestBuiltInRulesSessionAffinity verifies the built-in Claude Code / Desktop /
// Codex rules seed session_affinity to the 30-min default, while other built-in
// rules leave it disabled.
// Codex intentionally has no entry in DefaultRules (see
// TestCustomScenario_SeedsNoDefaultRule's sibling reasoning for "custom" —
// Codex still gets SessionAffinity defaulted on any rule, built-in or
// user-created, via defaultBuiltinRuleFlagsOnce; see
// TestDefaultBuiltinRuleFlagsOnce_SeedsRuleFlags), so it's excluded from the
// DefaultRules-only assertion below.
func TestBuiltInRulesSessionAffinity(t *testing.T) {
	wantOn := map[typ.RuleScenario]bool{
		typ.ScenarioClaudeCode:    true,
		typ.ScenarioClaudeDesktop: true,
	}

	sawScenario := map[typ.RuleScenario]bool{}
	for _, rule := range DefaultRules {
		sawScenario[rule.Scenario] = true
		if wantOn[rule.Scenario] {
			if rule.Flags.SessionAffinity != defaultSessionAffinitySeconds {
				t.Errorf("built-in rule %q (%s): SessionAffinity = %d, want %d",
					rule.UUID, rule.Scenario, rule.Flags.SessionAffinity, defaultSessionAffinitySeconds)
			}
		} else if rule.Flags.SessionAffinity != 0 {
			t.Errorf("built-in rule %q (%s): SessionAffinity = %d, want 0",
				rule.UUID, rule.Scenario, rule.Flags.SessionAffinity)
		}
	}

	for scenario := range wantOn {
		if !sawScenario[scenario] {
			t.Errorf("expected at least one built-in rule for scenario %s", scenario)
		}
	}
}
