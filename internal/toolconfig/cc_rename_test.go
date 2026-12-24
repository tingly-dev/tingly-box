package toolconfig

// A Claude Code rule is locked by its UUID: renaming it (its request_model)
// changes what fresh settings name, but settings written before the rename,
// apply and the fixed slot names keep reaching the same rule.

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	serverconfig "github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/loadbalance"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

func renameRule(t *testing.T, cfg *serverconfig.Config, uuid, name string) error {
	t.Helper()
	r := cfg.GetRuleByUUID(uuid)
	require.NotNil(t, r, uuid)
	r.RequestModel = name
	return cfg.UpdateRule(uuid, *r)
}

func matchUUID(cfg *serverconfig.Config, model string, scenario typ.RuleScenario) string {
	if r := cfg.MatchRuleByModelAndScenario(model, scenario); r != nil {
		return r.UUID
	}
	return "<no rule>"
}

// Settings written before the rename (main settings.json, a running claude,
// an older "tingly/cc" file) keep reaching the renamed rule.
func TestCCRename_StaleSettingsKeepRouting(t *testing.T) {
	cfg, provider := newApplyTestConfig(t)
	_, _, err := NewAgentApply(cfg, cfg.LocalBaseURL()).createOrUpdateClaudeCodeRules(provider, "big")
	require.NoError(t, err)
	_, err = cfg.SetClaudeCodeSlot(typ.ScenarioClaudeCode, "opus", true)
	require.NoError(t, err)

	require.NoError(t, renameRule(t, cfg, serverconfig.RuleUUIDCC, "glm"))
	require.NoError(t, renameRule(t, cfg, serverconfig.RuleUUIDCCOpus, "kimi"))

	env, _ := ClaudeCodeSlotModels(cfg, string(typ.ScenarioClaudeCode), false)
	assert.Equal(t, "glm", env["ANTHROPIC_MODEL"], "fresh settings name the rule as it is called now")
	assert.Equal(t, "kimi", env["ANTHROPIC_DEFAULT_OPUS_MODEL"])

	for sent, want := range map[string]string{
		"glm": serverconfig.RuleUUIDCC, "cc": serverconfig.RuleUUIDCC, "tingly/cc": serverconfig.RuleUUIDCC,
		"tingly/cc-default": serverconfig.RuleUUIDCC, "default": serverconfig.RuleUUIDCC, "cc[1m]": serverconfig.RuleUUIDCC,
		"kimi": serverconfig.RuleUUIDCCOpus, "opus": serverconfig.RuleUUIDCCOpus, "tingly/cc-opus": serverconfig.RuleUUIDCCOpus,
	} {
		assert.Equal(t, want, matchUUID(cfg, sent, typ.ScenarioClaudeCode), "request model %q", sent)
	}
}

// A rename onto another slot's fixed name is refused, so a stale tier can't
// silently reach another rule.
func TestCCRename_OntoAnotherSlotsNameIsRefused(t *testing.T) {
	cfg, _ := newApplyTestConfig(t)
	require.NoError(t, cfg.SetAllClaudeCodeSlots(typ.ScenarioClaudeCode, true))

	require.NoError(t, renameRule(t, cfg, serverconfig.RuleUUIDCCOpus, "opus-old"))
	for _, name := range []string{"opus", "tingly/cc-opus", "cc", "tingly/cc"} {
		err := renameRule(t, cfg, serverconfig.RuleUUIDCCSonnet, name)
		assert.ErrorContains(t, err, "reserved", name)
	}
	assert.Equal(t, "sonnet", cfg.GetRuleByUUID(serverconfig.RuleUUIDCCSonnet).RequestModel)

	for _, sent := range []string{"opus", "tingly/cc-opus"} {
		assert.Equal(t, serverconfig.RuleUUIDCCOpus, matchUUID(cfg, sent, typ.ScenarioClaudeCode), sent)
	}

	// A slot's own fixed names stay free for it.
	require.NoError(t, renameRule(t, cfg, serverconfig.RuleUUIDCCOpus, "tingly/cc-opus"))
	require.NoError(t, renameRule(t, cfg, serverconfig.RuleUUIDCCOpus, "opus"))

	// No new rule may take a slot's fixed name either.
	err := cfg.AddRule(typ.Rule{Scenario: typ.ScenarioClaudeCode, RequestModel: "haiku", Active: true})
	assert.ErrorContains(t, err, "reserved")
	// Other scenarios are not Claude Code's business.
	require.NoError(t, cfg.AddRule(typ.Rule{Scenario: typ.ScenarioOpenAI, RequestModel: "opus", Active: true}))
}

// Profiles' fixed names resolve inside the profile, by its rules' UUIDs.
func TestCCRename_ProfileFixedNames(t *testing.T) {
	cfg, _ := newApplyTestConfig(t)
	p, err := cfg.CreateProfile(typ.ScenarioClaudeCode, "work")
	require.NoError(t, err)
	scenario := typ.ProfiledScenarioName(typ.ScenarioClaudeCode, p.ID)
	ccUUID := cfg.ClaudeCodeRuleUUID(scenario, "cc")
	require.NotEmpty(t, ccUUID)

	require.NoError(t, renameRule(t, cfg, ccUUID, "glm"))
	assert.Equal(t, ccUUID, matchUUID(cfg, "cc", scenario))
	assert.Equal(t, ccUUID, matchUUID(cfg, "tingly/cc", scenario))
	assert.Equal(t, serverconfig.RuleUUIDCC, matchUUID(cfg, "cc", typ.ScenarioClaudeCode), "the main scenario keeps its own rule")

	// A split slot's names are reserved inside the profile too, and the
	// profile's launch env names its rules as they are called now.
	_, err = cfg.SetClaudeCodeSlot(scenario, "opus", true)
	require.NoError(t, err)
	opusUUID := cfg.ClaudeCodeRuleUUID(scenario, "opus")
	require.NoError(t, renameRule(t, cfg, opusUUID, "kimi"))
	assert.ErrorContains(t, renameRule(t, cfg, ccUUID, "opus"), "reserved")
	assert.Equal(t, opusUUID, matchUUID(cfg, "opus", scenario))
	assert.Equal(t, opusUUID, matchUUID(cfg, "tingly/cc-opus", scenario))

	env, _ := ClaudeCodeSlotModels(cfg, string(scenario), true)
	assert.Equal(t, "glm", env["ANTHROPIC_MODEL"])
	assert.Equal(t, "kimi", env["ANTHROPIC_DEFAULT_OPUS_MODEL"])
}

// Provider apply (`agent apply claude-code`, the TUI) updates the built-in
// rule whatever it is called; it never adds a second "cc" rule.
func TestCCRename_ApplyUpdatesRenamedRule(t *testing.T) {
	cfg, provider := newApplyTestConfig(t)
	aa := NewAgentApply(cfg, cfg.LocalBaseURL())
	_, _, err := aa.createOrUpdateClaudeCodeRules(provider, "old-model")
	require.NoError(t, err)

	require.NoError(t, renameRule(t, cfg, serverconfig.RuleUUIDCC, "glm"))

	created, _, err := aa.createOrUpdateClaudeCodeRules(provider, "new-model")
	require.NoError(t, err)
	assert.Equal(t, 0, created)
	assert.Nil(t, cfg.GetRuleByRequestModelAndScenario("cc", typ.ScenarioClaudeCode), "no duplicate cc rule")

	main := cfg.GetRuleByUUID(serverconfig.RuleUUIDCC)
	assert.Equal(t, "glm", main.RequestModel)
	assert.Equal(t, "new-model", main.Services[0].Model)
	assert.Equal(t, serverconfig.RuleUUIDCC, matchUUID(cfg, "tingly/cc", typ.ScenarioClaudeCode))
}

// The default rule switched off: the env falls back to the seeded name "cc",
// which still names the built-in rule.
func TestCCRename_InactiveRuleFallbackStillNamesTheRule(t *testing.T) {
	cfg, provider := newApplyTestConfig(t)
	r := cfg.GetRuleByUUID(serverconfig.RuleUUIDCC)
	r.RequestModel, r.Active = "glm", false
	r.Services = []*loadbalance.Service{{Provider: provider, Model: "big", Active: true}}
	require.NoError(t, cfg.UpdateRule(r.UUID, *r))

	env, _ := ClaudeCodeSlotModels(cfg, string(typ.ScenarioClaudeCode), false)
	assert.Equal(t, serverconfig.RuleUUIDCC, matchUUID(cfg, env["ANTHROPIC_MODEL"], typ.ScenarioClaudeCode))
}
