package agent

import (
	"fmt"

	"github.com/google/uuid"
	"github.com/tingly-dev/tingly-box/internal/loadbalance"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// ClaudeCodeRequestModels defines all request models for Claude Code scenario
// When applying claude-code agent, all these rules should be updated for convenience
var ClaudeCodeRequestModels = []string{
	"cc", // the default slot
	"haiku",
	"sonnet",
	"opus",
	"subagent",
	"fable",
}

// OpenCodeRequestModels defines all request models for OpenCode scenario
var OpenCodeRequestModels = []string{
	"tingly-opencode",
}

// CodexRequestModels defines the default request models for the Codex scenario.
// Users typically add additional rules with their own request_model names; this
// list only seeds the default rule when none exists yet.
var CodexRequestModels = []string{
	"tingly-codex",
}

// AmpRequestModels seeds the default Amp rule. Amp chooses its model ids
// (bare provider ids such as "claude-opus-4-6", sometimes with an
// "-api-preview" suffix) and changes them between releases, so the wildcard
// is the only request model guaranteed to match; exact-id rules can be added
// alongside it, bare or "provider/"-prefixed (config.NormalizeAmpModelID).
var AmpRequestModels = []string{
	"*",
}

// DshRequestModels defines the default request models for the dsh scenario.
// Users typically add additional rules with their own request_model names;
// this list only seeds the default rule when none exists yet.
var DshRequestModels = []string{
	"tingly-dsh",
}

// claudeCodeSlotRules are the built-in rules behind the single model slots.
var claudeCodeSlotRules = []string{"haiku", "sonnet", "opus", "subagent", "fable"}

// createOrUpdateClaudeCodeRules points the Claude Code rules at one provider +
// model: the default slot rule is switched on, a slot rule that is on (a slot
// with a rule of its own) is left alone, and every other slot rule gets the
// provider while staying off, so splitting that slot later still routes.
func (aa *AgentApply) createOrUpdateClaudeCodeRules(providerUUID, model string) (int, int, error) {
	created, updated, err := aa.createOrUpdateRulesForScenario(typ.ScenarioClaudeCode, "Claude Code", ClaudeCodeRequestModels[:1], providerUUID, model)
	if err != nil {
		return created, updated, err
	}
	for _, name := range claudeCodeSlotRules {
		uuid := aa.config.ClaudeCodeRuleUUID(typ.ScenarioClaudeCode, name)
		if uuid == "" {
			continue
		}
		rule := aa.config.GetRuleByUUID(uuid)
		if rule.Active {
			continue
		}
		rule.Services = []*loadbalance.Service{{Active: true, Provider: providerUUID, Model: model}}
		if err := aa.config.UpdateRule(rule.UUID, *rule); err != nil {
			return created, updated, fmt.Errorf("failed to update rule %s: %w", rule.RequestModel, err)
		}
		updated++
	}
	return created, updated, nil
}

// createOrUpdateOpenCodeRules creates or updates OpenCode rules.
func (aa *AgentApply) createOrUpdateOpenCodeRules(providerUUID, model string) (int, int, error) {
	return aa.createOrUpdateRulesForScenario(typ.ScenarioOpenCode, "OpenCode", OpenCodeRequestModels, providerUUID, model)
}

// createOrUpdateCodexRules creates or updates the default Codex rule (tingly-codex).
// Other Codex rules the user has added by hand are left alone — Codex apply just
// needs *some* active rule to seed the generated config.toml.
func (aa *AgentApply) createOrUpdateCodexRules(providerUUID, model string) (int, int, error) {
	return aa.createOrUpdateRulesForScenario(typ.ScenarioCodex, "Codex", CodexRequestModels, providerUUID, model)
}

// createOrUpdateDshRules creates or updates the default dsh rule (tingly-dsh).
// Other dsh rules the user has added by hand are left alone — dsh apply just
// needs *some* active rule to seed the generated settings.yaml.
func (aa *AgentApply) createOrUpdateDshRules(providerUUID, model string) (int, int, error) {
	return aa.createOrUpdateRulesForScenario(typ.ScenarioDsh, "DeepSeek Harness", DshRequestModels, providerUUID, model)
}

// createOrUpdateAmpRules creates or updates the wildcard Amp rule.
func (aa *AgentApply) createOrUpdateAmpRules(providerUUID, model string) (int, int, error) {
	return aa.createOrUpdateRulesForScenario(typ.ScenarioAmp, "Amp", AmpRequestModels, providerUUID, model)
}

// createOrUpdateRulesForScenario applies a single provider+model to every request
// model in the list, creating or updating the corresponding routing rule.
func (aa *AgentApply) createOrUpdateRulesForScenario(
	scenario typ.RuleScenario,
	label string,
	requestModels []string,
	providerUUID, model string,
) (int, int, error) {
	created := 0
	updated := 0

	service := &loadbalance.Service{
		Active:   true,
		Provider: providerUUID,
		Model:    model,
	}

	for _, requestModel := range requestModels {
		ruleCreated, ruleUpdated, err := aa.createOrUpdateRule(
			scenario,
			requestModel,
			service,
			fmt.Sprintf("%s - %s routing", label, requestModel),
		)
		if err != nil {
			return created, updated, fmt.Errorf("failed to update rule %s: %w", requestModel, err)
		}
		if ruleCreated {
			created++
		}
		if ruleUpdated {
			updated++
		}
	}

	return created, updated, nil
}

// createOrUpdateRule creates or updates a single rule
// This follows the server's rule management pattern from internal/config/config.go
func (aa *AgentApply) createOrUpdateRule(
	scenario typ.RuleScenario,
	requestModel string,
	service *loadbalance.Service,
	description string,
) (bool, bool, error) {
	// Check if rule already exists with this RequestModel + Scenario
	existingRule := aa.config.GetRuleByRequestModelAndScenario(requestModel, scenario)

	if existingRule != nil {
		// Update existing rule
		// Replace services with the new one
		existingRule.Services = []*loadbalance.Service{service}
		existingRule.Active = true

		if err := aa.config.UpdateRule(existingRule.UUID, *existingRule); err != nil {
			return false, false, fmt.Errorf("failed to update rule: %w", err)
		}
		return false, true, nil
	}

	// Create new rule
	rule := typ.Rule{
		UUID:          uuid.New().String(),
		Scenario:      scenario,
		RequestModel:  requestModel,
		ResponseModel: "",
		Description:   description,
		Services:      []*loadbalance.Service{service},
		LBTactic: typ.Tactic{
			Type:   loadbalance.TacticRandom,
			Params: typ.DefaultRandomParams(),
		},
		Active: true,
	}

	if err := aa.config.AddRule(rule); err != nil {
		return false, false, fmt.Errorf("failed to add rule: %w", err)
	}

	return true, false, nil
}
