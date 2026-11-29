package config

import (
	"testing"

	"github.com/tingly-dev/tingly-box/internal/typ"
)

// TestRuleMaxOutputTokensValidation pins the accepted range of the rule-level
// output limit: 0 means unset, more than typ.MaxOutputTokensCeiling is a typo,
// and enforcing a cap without a value is meaningless. Both AddRule and
// UpdateRule share the gate.
func TestRuleMaxOutputTokensValidation(t *testing.T) {
	cfg, err := NewConfig(WithConfigDir(t.TempDir()))
	if err != nil {
		t.Fatalf("NewConfig error: %v", err)
	}

	cases := []struct {
		name  string
		flags typ.RuleFlags
		ok    bool
	}{
		{"unset", typ.RuleFlags{}, true},
		{"valid", typ.RuleFlags{MaxOutputTokens: 8192}, true},
		{"negative", typ.RuleFlags{MaxOutputTokens: -1}, false},
		{"above ceiling", typ.RuleFlags{MaxOutputTokens: typ.MaxOutputTokensCeiling + 1}, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rule := typ.Rule{
				UUID:         "uuid-max-tokens-" + tc.name,
				Scenario:     typ.ScenarioOpenAI,
				RequestModel: "max-tokens-" + tc.name,
				Flags:        tc.flags,
			}
			err := cfg.AddRule(rule)
			if tc.ok && err != nil {
				t.Fatalf("valid flags rejected: %v", err)
			}
			if !tc.ok && err == nil {
				t.Fatal("invalid flags accepted")
			}
		})
	}

	// UpdateRule shares the gate.
	valid := typ.Rule{
		UUID:         "uuid-max-tokens-update",
		Scenario:     typ.ScenarioOpenAI,
		RequestModel: "max-tokens-update",
		Flags:        typ.RuleFlags{MaxOutputTokens: 8192},
	}
	if err := cfg.AddRule(valid); err != nil {
		t.Fatalf("AddRule: %v", err)
	}
	bad := valid
	bad.Flags.MaxOutputTokens = -5
	if err := cfg.UpdateRule(valid.UUID, bad); err == nil {
		t.Fatal("UpdateRule accepted a negative max_output_tokens")
	}
}
