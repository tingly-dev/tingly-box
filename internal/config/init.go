package config

import (
	"github.com/tingly-dev/tingly-box/internal/loadbalance"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

var DefaultRules []typ.Rule

// defaultSessionAffinitySeconds is the 30-minute session-affinity TTL seeded on
// the built-in Claude Code / Claude Desktop rules below, and applied to every
// Claude Code / Claude Desktop / Codex rule (built-in or user-created) by
// migrate20260610 (defaultBuiltinRuleFlagsOnce). session_affinity is rule-only
// (no scenario-level inheritance). New Team rules also get it at creation
// (applyScenarioCreateDefaults). Other scenarios are off unless set per-rule.
const defaultSessionAffinitySeconds = 1800

func init() {
	DefaultRules = []typ.Rule{
		{
			UUID:          RuleUIDAnthropic,
			Scenario:      typ.ScenarioAnthropic,
			RequestModel:  "tingly-claude",
			ResponseModel: "",
			Description:   "Default proxy rule in tingly-box for general use with Anthropic",
			Services:      []*loadbalance.Service{},
			LBTactic: typ.Tactic{
				Type:   loadbalance.TacticRandom,
				Params: typ.DefaultRandomParams(),
			},
			Active: true,
		},
		{
			UUID:          RuleUUIDOpenAI,
			Scenario:      typ.ScenarioOpenAI,
			RequestModel:  "tingly-gpt",
			ResponseModel: "",
			Description:   "Default proxy rule in tingly-box for general use with OpenAI",
			Services:      []*loadbalance.Service{},
			LBTactic: typ.Tactic{
				Type:   loadbalance.TacticRandom,
				Params: typ.DefaultRandomParams(),
			},
			Active: true,
		},
		ccRule(RuleUUIDCC, "cc", "Default proxy rule for Claude Code", true),
		ccRule(RuleUUIDCCHaiku, "haiku", "Claude Code - Haiku mode The model to use for haiku , or background functionality", false),
		ccRule(RuleUUIDCCSonnet, "sonnet", "Claude Code - Sonnet model - model to use for sonnet , or for opusplan when Plan Mode is not active.", false),
		ccRule(RuleUUIDCCOpus, "opus", "Claude Code - Opus model - to use for opus , or for opusplan when Plan Mode is active.", false),
		ccRule(RuleUUIDCCSubagent, "subagent", "Claude Code - Subagent model - model to use for subagents", false),
		ccRule(RuleUUIDCCClassifier, "classifier", "Claude Code - Auto mode classifier model - model the local auto-mode classifier uses (CLAUDE_CODE_AUTO_MODE_MODEL); follows the default rule while off", false),
		ccRule(RuleUUIDCCFable, "fable", "Claude Code - Fable model - model to use for the fable alias", false),
		{
			UUID:          RuleUUIDOpenCode,
			Scenario:      typ.ScenarioOpenCode,
			RequestModel:  "tingly-opencode",
			ResponseModel: "",
			Description:   "Default proxy rule for OpenCode - AI coding assistant",
			Services:      []*loadbalance.Service{},
			LBTactic: typ.Tactic{
				Type:   loadbalance.TacticRandom,
				Params: typ.DefaultRandomParams(),
			},
			Active: true,
		},
		cdRule("builtin:claude_desktop:claude-sonnet-4-6", "claude-sonnet-4-6", "Claude Desktop - Sonnet 4.6 model for balanced performance"),
		cdRule("builtin:claude_desktop:claude-opus-4-6", "claude-opus-4-6", "Claude Desktop - Opus 4.6 model for complex tasks"),
		cdRule("builtin:claude_desktop:claude-opus-4-7", "claude-opus-4-7", "Claude Desktop - Opus 4.7 model for advanced reasoning"),
		cdRule("builtin:claude_desktop:claude-haiku-4-5", "claude-haiku-4-5", "Claude Desktop - Haiku 4.5 model for fast responses"),
		ampRule(),
	}
}

// ampRule builds the built-in Amp wildcard rule. Amp picks its model ids on
// its side (from the Custom URL connection's model mapping), so the only
// request model tb can rely on is "*"; exact-id rules (bare or "provider/"-prefixed,
// see NormalizeAmpModelID) can be added alongside it when a specific Amp
// model should route to its own provider/model.
func ampRule() typ.Rule {
	return typ.Rule{
		UUID:         RuleUUIDAmp,
		Scenario:     typ.ScenarioAmp,
		RequestModel: "*",
		Description:  "Amp - wildcard route for every Amp model id",
		Services:     []*loadbalance.Service{},
		LBTactic: typ.Tactic{
			Type:   loadbalance.TacticRandom,
			Params: typ.DefaultRandomParams(),
		},
		Active: true,
	}
}

// cdRule builds a built-in Claude Desktop rule with the shared defaults: an empty
// service list, the default random load-balancing tactic, Active, and the
// clean_header + claude_code_compat + session_affinity flags on. Claude Desktop
// injects x-anthropic-billing-header blocks into system messages (CleanHeader)
// and sends mid-conversation system-role messages that third-party
// Anthropic-compatible providers reject (ClaudeCodeCompat); the 30-min
// SessionAffinity improves cache hit rate across a desktop session.
func cdRule(uuid, requestModel, description string) typ.Rule {
	return typ.Rule{
		UUID:         uuid,
		Scenario:     typ.ScenarioClaudeDesktop,
		RequestModel: requestModel,
		Description:  description,
		Services:     []*loadbalance.Service{},
		LBTactic: typ.Tactic{
			Type:   loadbalance.TacticRandom,
			Params: typ.DefaultRandomParams(),
		},
		Flags:  typ.RuleFlags{ClaudeCodeCompat: true, CleanHeader: true, SessionAffinity: defaultSessionAffinitySeconds},
		Active: true,
	}
}

// ccRule builds a built-in Claude Code rule with the shared defaults: an empty
// service list, the default random load-balancing tactic, and the
// claude_code_compat + clean_header + session_affinity flags on. Claude Code
// emits mid-conversation system-role messages that third-party
// Anthropic-compatible providers reject (ClaudeCodeCompat), and injects
// x-anthropic-billing-header blocks into system messages that should never leak
// to external providers (CleanHeader); the 30-min SessionAffinity improves
// cache hit rate across a coding session.
func ccRule(uuid, requestModel, description string, active bool) typ.Rule {
	return typ.Rule{
		UUID:         uuid,
		Scenario:     typ.ScenarioClaudeCode,
		RequestModel: requestModel,
		Description:  description,
		Services:     []*loadbalance.Service{},
		LBTactic: typ.Tactic{
			Type:   loadbalance.TacticRandom,
			Params: typ.DefaultRandomParams(),
		},
		Flags:  typ.RuleFlags{ClaudeCodeCompat: true, CleanHeader: true, SessionAffinity: defaultSessionAffinitySeconds},
		Active: active,
	}
}
