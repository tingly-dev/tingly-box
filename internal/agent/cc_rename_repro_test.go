package agent

// Repro for "renaming a Claude Code rule should have no effect" (analysis
// thread). Each test asserts the behaviour the user expects — a rule is
// locked by UUID, so its name does not matter — and so FAILS on main today.

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	serverconfig "github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/loadbalance"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

func renameRule(t *testing.T, cfg *serverconfig.Config, uuid, name string) {
	t.Helper()
	r := cfg.GetRuleByUUID(uuid)
	require.NotNil(t, r, uuid)
	r.RequestModel = name
	require.NoError(t, cfg.UpdateRule(uuid, *r))
}

func matchUUID(cfg *serverconfig.Config, model string, scenario typ.RuleScenario) string {
	if r := cfg.MatchRuleByModelAndScenario(model, scenario); r != nil {
		return r.UUID
	}
	return "<no rule>"
}

// R1: a settings file written before the rename (main ~/.claude/settings.json,
// a running claude, an older "tingly/cc" file) keeps sending the old name.
func TestRenameRepro_R1_StaleSettingsStopRouting(t *testing.T) {
	cfg, provider := newApplyTestConfig(t)
	_, _, err := NewAgentApply(cfg, cfg.LocalBaseURL()).createOrUpdateClaudeCodeRules(provider, "big")
	require.NoError(t, err)

	before, _ := ClaudeCodeSlotModels(cfg, string(typ.ScenarioClaudeCode), false)
	t.Logf("env written before rename: ANTHROPIC_MODEL=%q", before["ANTHROPIC_MODEL"])

	renameRule(t, cfg, serverconfig.RuleUUIDCC, "glm")

	after, _ := ClaudeCodeSlotModels(cfg, string(typ.ScenarioClaudeCode), false)
	t.Logf("env written after rename:  ANTHROPIC_MODEL=%q", after["ANTHROPIC_MODEL"])

	for _, sent := range []string{"cc", "tingly/cc", "tingly/cc-default"} {
		assert.Equal(t, serverconfig.RuleUUIDCC, matchUUID(cfg, sent, typ.ScenarioClaudeCode),
			"request model %q from a pre-rename settings file", sent)
	}
}

// R2: two renames that swap names silently route a stale tier to another rule.
func TestRenameRepro_R2_SwapRoutesToWrongRule(t *testing.T) {
	cfg, _ := newApplyTestConfig(t)
	require.NoError(t, cfg.SetAllClaudeCodeSlots(typ.ScenarioClaudeCode, true))

	renameRule(t, cfg, serverconfig.RuleUUIDCCOpus, "opus-old")
	renameRule(t, cfg, serverconfig.RuleUUIDCCSonnet, "opus")

	for _, sent := range []string{"opus", "tingly/cc-opus"} {
		assert.Equal(t, serverconfig.RuleUUIDCCOpus, matchUUID(cfg, sent, typ.ScenarioClaudeCode),
			"opus tier from a pre-rename settings file sends %q", sent)
	}
}

// R3: provider apply (`agent apply claude-code`, the quick-start apply) finds
// the main rule by the name "cc", so after a rename it creates a second rule.
func TestRenameRepro_R3_ApplyCreatesDuplicateCCRule(t *testing.T) {
	cfg, provider := newApplyTestConfig(t)
	aa := NewAgentApply(cfg, cfg.LocalBaseURL())
	_, _, err := aa.createOrUpdateClaudeCodeRules(provider, "old-model")
	require.NoError(t, err)

	renameRule(t, cfg, serverconfig.RuleUUIDCC, "glm")

	created, _, err := aa.createOrUpdateClaudeCodeRules(provider, "new-model")
	require.NoError(t, err)

	dup := cfg.GetRuleByRequestModelAndScenario("cc", typ.ScenarioClaudeCode)
	if dup != nil {
		t.Logf("apply created %d rule(s); duplicate %q uuid=%s", created, dup.RequestModel, dup.UUID)
	}
	assert.Equal(t, 0, created, "apply must update the built-in rule, not create a new one")

	main := cfg.GetRuleByUUID(serverconfig.RuleUUIDCC)
	assert.Equal(t, "new-model", main.Services[0].Model, "the built-in (renamed) rule gets the applied model")

	env, _ := ClaudeCodeSlotModels(cfg, string(typ.ScenarioClaudeCode), false)
	t.Logf("env after apply: ANTHROPIC_MODEL=%q → routes to %s", env["ANTHROPIC_MODEL"],
		cfg.MatchRuleByModelAndScenario(env["ANTHROPIC_MODEL"], typ.ScenarioClaudeCode).Services[0].Model)
	assert.Equal(t, serverconfig.RuleUUIDCC, matchUUID(cfg, "tingly/cc", typ.ScenarioClaudeCode),
		"legacy tingly/cc must reach the built-in rule, not the duplicate")
}

// R4: the default rule switched off → env falls back to the fixed name "cc",
// which no rule answers to once renamed.
func TestRenameRepro_R4_InactiveRuleFallsBackToFixedName(t *testing.T) {
	cfg, provider := newApplyTestConfig(t)
	_, _, err := NewAgentApply(cfg, cfg.LocalBaseURL()).createOrUpdateClaudeCodeRules(provider, "big")
	require.NoError(t, err)
	r := cfg.GetRuleByUUID(serverconfig.RuleUUIDCC)
	r.RequestModel, r.Active = "glm", false
	r.Services = []*loadbalance.Service{{Provider: provider, Model: "big", Active: true}}
	require.NoError(t, cfg.UpdateRule(r.UUID, *r))

	env, _ := ClaudeCodeSlotModels(cfg, string(typ.ScenarioClaudeCode), false)
	assert.NotEqual(t, "cc", env["ANTHROPIC_MODEL"], "env must not name the seeded name of a renamed rule")
}
