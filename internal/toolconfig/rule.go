package toolconfig

import (
	"fmt"

	"github.com/google/uuid"

	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/loadbalance"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// UpdateRoutingRules updates the default rule and keeps any split Claude
// slots on their existing targets. Inactive slots inherit the new provider
// without being enabled, so splitting one later still works.
func UpdateRoutingRules(cfg *config.Config, agentType AgentType, providerUUID, model string) (int, int, error) {
	info, ok := GetAgentInfo(agentType)
	if !ok {
		return 0, 0, fmt.Errorf("agent type %s not implemented", agentType)
	}
	service := &loadbalance.Service{Active: true, Provider: providerUUID, Model: model}
	created, updated := 0, 0
	var main *typ.Rule
	if agentType == AgentTypeClaudeCode {
		// The built-in UUID survives request model renames.
		main = cfg.GetRuleByUUID(cfg.ClaudeCodeRuleUUID(info.Scenario, info.DefaultModel))
	}
	if main != nil {
		if err := routeRuleTo(cfg, main, service); err != nil {
			return 0, 0, fmt.Errorf("failed to update rule %s: %w", main.RequestModel, err)
		}
		updated = 1
	} else {
		added, err := createOrUpdateRule(cfg, info, service)
		if err != nil {
			return 0, 0, fmt.Errorf("failed to update rule %s: %w", info.DefaultModel, err)
		}
		if added {
			created = 1
		} else {
			updated = 1
		}
	}
	if agentType != AgentTypeClaudeCode {
		return created, updated, nil
	}
	for _, name := range config.CCSlots {
		uuid := cfg.ClaudeCodeRuleUUID(typ.ScenarioClaudeCode, name)
		if uuid == "" {
			continue
		}
		rule := cfg.GetRuleByUUID(uuid)
		if rule == nil || rule.Active {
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

// createOrUpdateRule returns whether it created a new rule.
func createOrUpdateRule(cfg *config.Config, info AgentInfo, service *loadbalance.Service) (bool, error) {
	existingRule := cfg.GetRuleByRequestModelAndScenario(info.DefaultModel, info.Scenario)

	if existingRule != nil {
		if err := routeRuleTo(cfg, existingRule, service); err != nil {
			return false, fmt.Errorf("failed to update rule: %w", err)
		}
		return false, nil
	}

	// Create new rule
	rule := typ.Rule{
		UUID:          uuid.New().String(),
		Scenario:      info.Scenario,
		RequestModel:  info.DefaultModel,
		ResponseModel: "",
		Description:   fmt.Sprintf("%s - %s routing", info.Name, info.DefaultModel),
		Services:      []*loadbalance.Service{service},
		LBTactic: typ.Tactic{
			Type:   loadbalance.TacticRandom,
			Params: typ.DefaultRandomParams(),
		},
		Active: true,
	}

	if err := cfg.AddRule(rule); err != nil {
		return false, fmt.Errorf("failed to add rule: %w", err)
	}

	return true, nil
}

// routeRuleTo switches rule on with service as its only service.
func routeRuleTo(cfg *config.Config, rule *typ.Rule, service *loadbalance.Service) error {
	rule.Services = []*loadbalance.Service{service}
	rule.Active = true
	return cfg.UpdateRule(rule.UUID, *rule)
}
