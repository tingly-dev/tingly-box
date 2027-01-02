package config

import (
	"fmt"
	"slices"

	"github.com/tingly-dev/tingly-box/internal/typ"
)

// CCSlots are the Claude Code model slots that can get a rule of their own.
// The default slot (ANTHROPIC_MODEL) is the main rule itself. "classifier" is
// not a model tier: it is the model of auto mode's local classifier
// (CLAUDE_CODE_AUTO_MODE_MODEL); while its rule is off it follows the default rule. See .design/claude-code-slots.md.
var CCSlots = []string{"haiku", "sonnet", "opus", "fable", "subagent", "classifier"}

// ClaudeCodeSlots returns the slots that have a rule of their own in the given
// Claude Code scenario (main or profile), in CCSlots order: the slots whose
// built-in rule is on.
func (c *Config) ClaudeCodeSlots(scenario typ.RuleScenario) []string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.ccSlotsLocked(scenario)
}

func (c *Config) ccSlotsLocked(scenario typ.RuleScenario) []string {
	if c.checkCCSlotScenarioLocked(scenario) != nil {
		return nil
	}
	var slots []string
	for _, slot := range CCSlots {
		if r := c.ccRuleLocked(scenario, slot); r != nil && r.Active {
			slots = append(slots, slot)
		}
	}
	return slots
}

// SetClaudeCodeSlot gives a slot of a Claude Code scenario a rule
// of its own (enabled) or hands it back to the main rule. Enabling switches
// the slot's built-in rule on, creating it — or filling a seeded rule that
// has no routing yet — from the main rule, so the slot keeps routing as before
// until the user changes it; disabling switches the rule off and keeps its
// configuration for next time. Returns the slot's rule.
func (c *Config) SetClaudeCodeSlot(scenario typ.RuleScenario, slot string, enabled bool) (typ.Rule, error) {
	if !slices.Contains(CCSlots, slot) {
		return typ.Rule{}, fmt.Errorf("unknown Claude Code slot %q (one of %v)", slot, CCSlots)
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := c.checkCCSlotScenarioLocked(scenario); err != nil {
		return typ.Rule{}, err
	}
	rule, err := c.setCCSlotLocked(scenario, slot, enabled)
	if err != nil {
		return typ.Rule{}, err
	}
	var out typ.Rule
	if rule != nil {
		out = *rule
	}
	return out, c.saveLocked()
}

// SetAllClaudeCodeSlots splits every slot off the default rule, or hands them
// all back: the "split all" / "merge all" shortcut.
func (c *Config) SetAllClaudeCodeSlots(scenario typ.RuleScenario, enabled bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := c.checkCCSlotScenarioLocked(scenario); err != nil {
		return err
	}
	if err := c.setAllCCSlotsLocked(scenario, enabled); err != nil {
		return err
	}
	return c.saveLocked()
}

// setAllCCSlotsLocked splits (or merges) every slot, without the checks and the save.
func (c *Config) setAllCCSlotsLocked(scenario typ.RuleScenario, enabled bool) error {
	for _, slot := range CCSlots {
		// The classifier is not a model tier: "split all" leaves it following
		// the default; "merge all" still hands it back.
		if enabled && slot == "classifier" {
			continue
		}
		if _, err := c.setCCSlotLocked(scenario, slot, enabled); err != nil {
			return err
		}
	}
	return nil
}

// setCCSlotLocked is SetClaudeCodeSlot without the checks and the save.
func (c *Config) setCCSlotLocked(scenario typ.RuleScenario, slot string, enabled bool) (*typ.Rule, error) {
	main := c.ccRuleLocked(scenario, "cc")
	if main == nil {
		return nil, fmt.Errorf("scenario %q has no main Claude Code rule", scenario)
	}
	rule := c.ccRuleLocked(scenario, slot)
	if enabled {
		if rule == nil {
			rule = c.addCCRuleLocked(scenario, slot, main)
		} else if len(rule.Services) == 0 && !rule.SmartEnabled {
			copyCCRouting(rule, main)
		}
		rule.Active = true
	} else if rule != nil {
		rule.Active = false
	}
	return rule, nil
}

// checkCCSlotScenarioLocked accepts the main Claude Code scenario or an
// existing profile of it.
func (c *Config) checkCCSlotScenarioLocked(scenario typ.RuleScenario) error {
	base, profileID := typ.ParseScenarioProfile(scenario)
	if base != typ.ScenarioClaudeCode {
		return fmt.Errorf("scenario %q has no Claude Code slots", scenario)
	}
	if profileID == "" {
		return nil
	}
	for _, p := range c.Profiles[string(base)] {
		if p.ID == profileID {
			return nil
		}
	}
	return fmt.Errorf("profile %q not found", profileID)
}

// ClaudeCodeRuleUUID returns the UUID of a Claude Code scenario's built-in rule
// for slot ("cc" for the main rule; legacy UUIDs included), or "" if missing.
func (c *Config) ClaudeCodeRuleUUID(scenario typ.RuleScenario, slot string) string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if r := c.ccRuleLocked(scenario, slot); r != nil {
		return r.UUID
	}
	return ""
}

// ccRuleLocked returns the scenario's rule for slot (or "cc"), falling back to
// the pre-migration UUID in the main scenario.
func (c *Config) ccRuleLocked(scenario typ.RuleScenario, slot string) *typ.Rule {
	if r := c.findRuleByUUID(BuiltinRuleUUID(scenario, slot)); r != nil {
		return r
	}
	if scenario == typ.ScenarioClaudeCode {
		if legacy := LegacyCCRuleUUID(slot); legacy != "" {
			return c.findRuleByUUID(legacy)
		}
	}
	return nil
}

// addCCRuleLocked appends the built-in rule for slot with seed's routing and
// returns a pointer to it (valid until the next append to c.Rules).
func (c *Config) addCCRuleLocked(scenario typ.RuleScenario, slot string, seed *typ.Rule) *typ.Rule {
	var rule typ.Rule
	if tmpl, ok := defaultRuleByUUID(BuiltinRuleUUID(scenario, slot)); ok && scenario == typ.ScenarioClaudeCode {
		rule = tmpl
	} else {
		rule = newCCProfileRule(scenario, slot, "Claude Code profile - "+slot+" model")
	}
	rule.Scenario = scenario
	copyCCRouting(&rule, seed)
	c.Rules = append(c.Rules, rule)
	return &c.Rules[len(c.Rules)-1]
}

// copyCCRouting copies what decides where a rule's requests go.
func copyCCRouting(dst, src *typ.Rule) {
	dst.Services = cloneServices(src.Services)
	dst.Flags = src.Flags
	dst.LBTactic = src.LBTactic
	dst.SmartEnabled = src.SmartEnabled
	dst.SmartRouting = slices.Clone(src.SmartRouting)
}

// LegacyCCRuleUUID returns the pre-migration built-in-cc-* UUID of a main
// Claude Code rule ("cc" or a slot name), or "" when it never had one.
func LegacyCCRuleUUID(slot string) string {
	modern := BuiltinRuleUUID(typ.ScenarioClaudeCode, slot)
	for legacy, m := range legacyCCRuleUUIDs {
		if m == modern {
			return legacy
		}
	}
	return ""
}
