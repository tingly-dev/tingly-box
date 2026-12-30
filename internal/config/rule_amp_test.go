package config

import (
	"testing"

	"github.com/tingly-dev/tingly-box/internal/typ"
)

func TestNormalizeAmpModelID(t *testing.T) {
	cases := map[string]string{
		"claude-opus-4-6":                       "claude-opus-4-6",
		"anthropic/claude-opus-4-6":             "claude-opus-4-6",
		"claude-opus-4-6-api-preview":           "claude-opus-4-6",
		"anthropic/claude-opus-4-6-api-preview": "claude-opus-4-6",
		" openai/gpt-5.3-codex ":                "gpt-5.3-codex",
		"*":                                     "*",
	}
	for in, want := range cases {
		if got := NormalizeAmpModelID(in); got != want {
			t.Errorf("NormalizeAmpModelID(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestMatchRule_AmpModelIDForms(t *testing.T) {
	c := &Config{
		Rules: []typ.Rule{
			{UUID: "wild", Scenario: typ.ScenarioAmp, RequestModel: "*"},
			// Rule written in Amp's Custom URL syntax.
			{UUID: "opus", Scenario: typ.ScenarioAmp, RequestModel: "anthropic/claude-opus-4-6"},
			// Rule written as the bare id Amp sends.
			{UUID: "codex", Scenario: typ.ScenarioAmp, RequestModel: "gpt-5.3-codex"},
			// Exact spelling outranks a normalized match.
			{UUID: "exact", Scenario: typ.ScenarioAmp, RequestModel: "claude-sonnet-4-6-api-preview"},
			{UUID: "sonnet", Scenario: typ.ScenarioAmp, RequestModel: "claude-sonnet-4-6"},
			// Other scenarios keep strict matching.
			{UUID: "oa", Scenario: typ.ScenarioOpenAI, RequestModel: "openai/gpt-4o"},
		},
	}

	cases := []struct {
		model    string
		scenario typ.RuleScenario
		want     string
	}{
		{"claude-opus-4-6", typ.ScenarioAmp, "opus"},             // bare request, prefixed rule
		{"anthropic/claude-opus-4-6", typ.ScenarioAmp, "opus"},   // exact
		{"claude-opus-4-6-api-preview", typ.ScenarioAmp, "opus"}, // suffix stripped
		{"gpt-5.3-codex", typ.ScenarioAmp, "codex"},              // exact bare
		{"openai/gpt-5.3-codex", typ.ScenarioAmp, "codex"},       // prefixed request, bare rule
		{"gpt-5.3-codex-api-preview", typ.ScenarioAmp, "codex"},  // suffix stripped
		{"claude-sonnet-4-6-api-preview", typ.ScenarioAmp, "exact"},
		{"claude-sonnet-4-6", typ.ScenarioAmp, "sonnet"},
		{"gemini-3-pro", typ.ScenarioAmp, "wild"}, // unknown falls to the wildcard
		{"gpt-4o", typ.ScenarioOpenAI, ""},
	}
	for _, tc := range cases {
		r := c.MatchRuleByModelAndScenario(tc.model, tc.scenario)
		got := ""
		if r != nil {
			got = r.UUID
		}
		if got != tc.want {
			t.Errorf("match(%q, %s) = %q, want %q", tc.model, tc.scenario, got, tc.want)
		}
	}
}
