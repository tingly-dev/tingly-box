package toolconfig

import (
	"fmt"

	"github.com/google/uuid"

	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/loadbalance"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// ClaudeCodeRequestModels lists the default rule followed by the optional slots.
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

// DshRequestModels defines the default request models for the dsh scenario.
// Users typically add additional rules with their own request_model names;
// this list only seeds the default rule when none exists yet.
var DshRequestModels = []string{
	"tingly-dsh",
}

// claudeCodeSlotRules are the built-in rules behind the single model slots.
var claudeCodeSlotRules = ClaudeCodeRequestModels[1:]

// createOrUpdateClaudeCodeRules points the Claude Code rules at one provider +
// model: the default slot rule is switched on, a slot rule that is on (a slot
// with a rule of its own) is left alone, and every other slot rule gets the
// provider while staying off, so splitting that slot later still routes.
func createOrUpdateClaudeCodeRules(cfg *config.Config, providerUUID, model string) (int, int, error) {
	// The main rule is found by its UUID: a renamed rule is still the one.
	created, updated := 0, 0
	if main := cfg.GetRuleByUUID(cfg.ClaudeCodeRuleUUID(typ.ScenarioClaudeCode, "cc")); main != nil {
		if err := routeRuleTo(cfg, main, &loadbalance.Service{Active: true, Provider: providerUUID, Model: model}); err != nil {
			return 0, 0, fmt.Errorf("failed to update rule %s: %w", main.RequestModel, err)
		}
		updated = 1
	} else {
		var err error
		if created, updated, err = createOrUpdateRulesForScenario(cfg, typ.ScenarioClaudeCode, "Claude Code", ClaudeCodeRequestModels[:1], providerUUID, model); err != nil {
			return created, updated, err
		}
	}
	for _, name := range claudeCodeSlotRules {
		uuid := cfg.ClaudeCodeRuleUUID(typ.ScenarioClaudeCode, name)
		if uuid == "" {
			continue
		}
		rule := cfg.GetRuleByUUID(uuid)
		if rule.Active {
			continue
		}
		rule.Services = []*loadbalance.Service{{Active: true, Provider: providerUUID, Model: model}}
		if err := cfg.UpdateRule(rule.UUID, *rule); err != nil {
			return created, updated, fmt.Errorf("failed to update rule %s: %w", rule.RequestModel, err)
		}
		updated++
	}
	return created, updated, nil
}

// createOrUpdateOpenCodeRules creates or updates OpenCode rules.
func createOrUpdateOpenCodeRules(cfg *config.Config, providerUUID, model string) (int, int, error) {
	return createOrUpdateRulesForScenario(cfg, typ.ScenarioOpenCode, "OpenCode", OpenCodeRequestModels, providerUUID, model)
}

// createOrUpdateCodexRules creates or updates the default Codex rule (tingly-codex).
// Other Codex rules the user has added by hand are left alone — Codex apply just
// needs *some* active rule to seed the generated config.toml.
func createOrUpdateCodexRules(cfg *config.Config, providerUUID, model string) (int, int, error) {
	return createOrUpdateRulesForScenario(cfg, typ.ScenarioCodex, "Codex", CodexRequestModels, providerUUID, model)
}

// createOrUpdateDshRules creates or updates the default dsh rule (tingly-dsh).
// Other dsh rules the user has added by hand are left alone — dsh apply just
// needs *some* active rule to seed the generated settings.yaml.
func createOrUpdateDshRules(cfg *config.Config, providerUUID, model string) (int, int, error) {
	return createOrUpdateRulesForScenario(cfg, typ.ScenarioDsh, "DeepSeek Harness", DshRequestModels, providerUUID, model)
}

// createOrUpdateRulesForScenario applies a single provider+model to every request
// model in the list, creating or updating the corresponding routing rule.
func createOrUpdateRulesForScenario(cfg *config.Config,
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
		ruleCreated, ruleUpdated, err := createOrUpdateRule(cfg,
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
func createOrUpdateRule(cfg *config.Config,
	scenario typ.RuleScenario,
	requestModel string,
	service *loadbalance.Service,
	description string,
) (bool, bool, error) {
	// Check if rule already exists with this RequestModel + Scenario
	existingRule := cfg.GetRuleByRequestModelAndScenario(requestModel, scenario)

	if existingRule != nil {
		if err := routeRuleTo(cfg, existingRule, service); err != nil {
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

	if err := cfg.AddRule(rule); err != nil {
		return false, false, fmt.Errorf("failed to add rule: %w", err)
	}

	return true, false, nil
}

// routeRuleTo switches rule on with service as its only service.
func routeRuleTo(cfg *config.Config, rule *typ.Rule, service *loadbalance.Service) error {
	rule.Services = []*loadbalance.Service{service}
	rule.Active = true
	return cfg.UpdateRule(rule.UUID, *rule)
}

// UpdateRoutingRules seeds or retargets the selected tool's routing rules.
func UpdateRoutingRules(cfg *config.Config, agentType AgentType, providerUUID, model string) (int, int, error) {
	switch agentType {
	case AgentTypeClaudeCode:
		return createOrUpdateClaudeCodeRules(cfg, providerUUID, model)
	case AgentTypeOpenCode:
		return createOrUpdateOpenCodeRules(cfg, providerUUID, model)
	case AgentTypeCodex:
		return createOrUpdateCodexRules(cfg, providerUUID, model)
	case AgentTypeDsh:
		return createOrUpdateDshRules(cfg, providerUUID, model)
	default:
		return 0, 0, fmt.Errorf("agent type %s not implemented", agentType)
	}
}
