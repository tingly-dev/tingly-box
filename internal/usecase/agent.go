package usecase

import (
	"fmt"

	"github.com/tingly-dev/tingly-box/internal/toolconfig"
	serverconfig "github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// AgentUseCase implements Agent Apply/Show/Restore request assembly and
// routing-rule resolution. It holds a *serverconfig.Config directly (not an
// AppManager — see .design/usecase-layer.md, "Construction").
//
// Apply and Restore are thin wrappers over toolconfig.AgentApply
// (internal/toolconfig/rule_bridge.go), which already satisfies the use-case
// contract on its own (Request-in/Result-out, no I/O) — this package does
// not reimplement file-writing logic that already lives there. What this
// package owns is the piece that was duplicated per caller: routing-key
// lookup and pre-apply rule resolution.
type AgentUseCase struct {
	cfg     *serverconfig.Config
	baseURL string
}

// NewAgentUseCase constructs an AgentUseCase over the given config. baseURL is
// passed through to toolconfig.NewAgentApply: the gateway the written configs
// point at.
func NewAgentUseCase(cfg *serverconfig.Config, baseURL string) *AgentUseCase {
	return &AgentUseCase{cfg: cfg, baseURL: baseURL}
}

// ErrUnsupportedAgentType means RoutingKey was asked about an agent type
// with no registered routing key.
type ErrUnsupportedAgentType struct {
	AgentType toolconfig.AgentType
}

func (e ErrUnsupportedAgentType) Error() string {
	return fmt.Sprintf("unsupported agent type: %s", e.AgentType)
}

// RoutingKey returns the canonical (RequestModel, Scenario) pair that
// identifies the routing rule for an agent type. This is the single source
// of truth for that mapping — it replaces two independent, hand-copied
// tables that had already drifted:
//   - internal/command/agent_command.go's agentRoutingKey (errored on an
//     unsupported type)
//   - internal/command/tui/agent_mode.go's agentRequestModel (silently fell
//     back to string(t) instead of erroring)
//
// This version errors on an unsupported type (the CLI's stricter behavior),
// since a silent fallback produces a routing key that matches no real rule
// and fails confusingly downstream instead of failing here with a clear
// cause.
func (uc *AgentUseCase) RoutingKey(agentType toolconfig.AgentType) (requestModel string, scenario typ.RuleScenario, err error) {
	switch agentType {
	case toolconfig.AgentTypeClaudeCode:
		return "cc", typ.ScenarioClaudeCode, nil
	case toolconfig.AgentTypeOpenCode:
		return "tingly-opencode", typ.ScenarioOpenCode, nil
	case toolconfig.AgentTypeCodex:
		return "tingly-codex", typ.ScenarioCodex, nil
	case toolconfig.AgentTypeDsh:
		return "tingly-dsh", typ.ScenarioDsh, nil
	default:
		return "", "", ErrUnsupportedAgentType{AgentType: agentType}
	}
}

// RoutingRule returns the rule an agent type routes through now, or nil.
func (uc *AgentUseCase) RoutingRule(agentType toolconfig.AgentType) (*typ.Rule, error) {
	requestModel, scenario, err := uc.RoutingKey(agentType)
	if err != nil {
		return nil, err
	}
	return uc.routingRule(agentType, requestModel, scenario), nil
}

// routingRule finds the Claude Code rule by its built-in UUID, so a renamed
// rule is still the one; the others by their routing key.
func (uc *AgentUseCase) routingRule(agentType toolconfig.AgentType, requestModel string, scenario typ.RuleScenario) *typ.Rule {
	if agentType == toolconfig.AgentTypeClaudeCode {
		if uuid := uc.cfg.ClaudeCodeRuleUUID(scenario, "cc"); uuid != "" {
			return uc.cfg.GetRuleByUUID(uuid)
		}
	}
	return uc.cfg.GetRuleByRequestModelAndScenario(requestModel, scenario)
}

// ResolveRoutingRequest identifies the agent type to resolve routing for.
type ResolveRoutingRequest struct {
	AgentType toolconfig.AgentType `json:"agent_type"`
}

// ResolveRoutingResult reports what routing rule (if any) already exists
// for the agent type, and whether its configured provider is still valid.
// RuleFound false means no rule exists yet for this agent's routing key;
// ServiceUsable false (with RuleFound true) means the rule exists but its
// primary service has no usable provider — callers decide what to do about
// either case (prompt, warn, proceed with config-files-only), this method
// only reports the facts.
type ResolveRoutingResult struct {
	RequestModel  string           `json:"request_model"`
	Scenario      typ.RuleScenario `json:"scenario"`
	RuleFound     bool             `json:"rule_found"`
	RuleActive    bool             `json:"rule_active"`
	ResponseModel string           `json:"response_model,omitempty"`
	ServiceUsable bool             `json:"service_usable"`
	ProviderUUID  string           `json:"provider_uuid,omitempty"`
	ProviderName  string           `json:"provider_name,omitempty"`
	Model         string           `json:"model,omitempty"`
}

// ResolveRouting looks up the existing routing rule for an agent type
// (mirrors the rule-lookup half of resolveAgentConfigFromRules in
// internal/command/agent_command.go, without any prompting or warning
// output — those stay in the caller).
func (uc *AgentUseCase) ResolveRouting(req ResolveRoutingRequest) (ResolveRoutingResult, error) {
	requestModel, scenario, err := uc.RoutingKey(req.AgentType)
	if err != nil {
		return ResolveRoutingResult{}, err
	}

	res := ResolveRoutingResult{RequestModel: requestModel, Scenario: scenario}

	rule := uc.routingRule(req.AgentType, requestModel, scenario)
	if rule == nil {
		return res, nil
	}
	res.RequestModel = rule.RequestModel
	res.RuleFound = true
	res.RuleActive = rule.Active
	res.ResponseModel = rule.ResponseModel
	if len(rule.Services) == 0 {
		return res, nil
	}

	service := rule.Services[0]
	res.ProviderUUID = service.Provider
	res.ProviderName = service.Provider
	res.Model = service.Model
	if service.Provider == "" || service.Model == "" {
		return res, nil
	}

	provider, err := uc.cfg.GetProviderByUUID(service.Provider)
	if err != nil || provider == nil {
		return res, nil
	}

	res.ServiceUsable = true
	res.ProviderName = provider.Name
	return res, nil
}

// ShowRequest identifies the agent type to show.
type ShowRequest struct {
	AgentType toolconfig.AgentType `json:"agent_type"`
}

// ShowResult is the assembled data for the Show operation — replaces the
// data-gathering half of showAgentConfig in
// internal/command/agent_command.go. Rendering (fmt.Printf calls) stays in
// the caller.
type ShowResult struct {
	Info    toolconfig.AgentInfo      `json:"info"`
	Routing ResolveRoutingResult `json:"routing"`
}

// Show assembles agent info plus its current routing rule status.
func (uc *AgentUseCase) Show(req ShowRequest) (ShowResult, error) {
	info, ok := toolconfig.GetAgentInfo(req.AgentType)
	if !ok {
		return ShowResult{}, ErrUnsupportedAgentType{AgentType: req.AgentType}
	}

	routing, err := uc.ResolveRouting(ResolveRoutingRequest{AgentType: req.AgentType})
	if err != nil {
		return ShowResult{}, err
	}

	return ShowResult{Info: info, Routing: routing}, nil
}

// Apply configures an agent (writes its config files, optionally syncing a
// routing rule). Thin wrapper over toolconfig.AgentApply.ApplyAgent, which
// already has no I/O of its own.
func (uc *AgentUseCase) Apply(req *toolconfig.ApplyAgentRequest) (*toolconfig.ApplyAgentResult, error) {
	return toolconfig.NewAgentApply(uc.cfg, uc.baseURL).ApplyAgent(req)
}

// Restore restores an agent's config files from their most recent backup.
// Thin wrapper over toolconfig.AgentApply.RestoreAgent, which already has no I/O
// of its own.
func (uc *AgentUseCase) Restore(req *toolconfig.RestoreAgentRequest) (*toolconfig.RestoreAgentResult, error) {
	return toolconfig.NewAgentApply(uc.cfg, uc.baseURL).RestoreAgent(req)
}
