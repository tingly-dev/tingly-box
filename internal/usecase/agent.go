package usecase

import (
	"fmt"

	aiagent "github.com/tingly-dev/tingly-box/ai/agent"
	"github.com/tingly-dev/tingly-box/internal/agent"
	serverconfig "github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// AgentUseCase resolves routing rules for the CLI and TUI and delegates
// configuration writes and restores to internal/agent.
type AgentUseCase struct {
	cfg     *serverconfig.Config
	baseURL string
}

// NewAgentUseCase constructs an AgentUseCase over the given config. baseURL is
// passed through to agent.NewAgentApply: the gateway the written configs
// point at.
func NewAgentUseCase(cfg *serverconfig.Config, baseURL string) *AgentUseCase {
	return &AgentUseCase{cfg: cfg, baseURL: baseURL}
}

// ErrUnsupportedAgentType means AgentRoutingKey was asked about an agent type
// with no registered routing key.
type ErrUnsupportedAgentType struct {
	AgentType aiagent.AgentType
}

func (e ErrUnsupportedAgentType) Error() string {
	return fmt.Sprintf("unsupported agent type: %s", e.AgentType)
}

// AgentRoutingKey returns the default request model and routing scenario.
// ResolveRouting also accounts for renamed rules.
func AgentRoutingKey(agentType aiagent.AgentType) (requestModel string, scenario typ.RuleScenario, err error) {
	switch agentType {
	case aiagent.AgentTypeClaudeCode:
		return "cc", typ.ScenarioClaudeCode, nil
	case aiagent.AgentTypeOpenCode:
		return "tingly-opencode", typ.ScenarioOpenCode, nil
	case aiagent.AgentTypeCodex:
		return "tingly-codex", typ.ScenarioCodex, nil
	case aiagent.AgentTypeDsh:
		return "tingly-dsh", typ.ScenarioDsh, nil
	default:
		return "", "", ErrUnsupportedAgentType{AgentType: agentType}
	}
}

// RoutingRule returns the rule an agent type routes through now, or nil.
func (uc *AgentUseCase) RoutingRule(agentType aiagent.AgentType) (*typ.Rule, error) {
	requestModel, scenario, err := AgentRoutingKey(agentType)
	if err != nil {
		return nil, err
	}
	return uc.routingRule(agentType, requestModel, scenario), nil
}

// routingRule finds the Claude Code rule by its built-in UUID, so a renamed
// rule is still the one; the others by their routing key.
func (uc *AgentUseCase) routingRule(agentType aiagent.AgentType, requestModel string, scenario typ.RuleScenario) *typ.Rule {
	if agentType == aiagent.AgentTypeClaudeCode {
		if uuid := uc.cfg.ClaudeCodeRuleUUID(scenario, "cc"); uuid != "" {
			return uc.cfg.GetRuleByUUID(uuid)
		}
	}
	return uc.cfg.GetRuleByRequestModelAndScenario(requestModel, scenario)
}

// ResolveRoutingRequest identifies the agent type to resolve routing for.
type ResolveRoutingRequest struct {
	AgentType aiagent.AgentType `json:"agent_type"`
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

// ResolveRouting returns the current rule and service, or the default routing
// key when the agent has no rule.
func (uc *AgentUseCase) ResolveRouting(req ResolveRoutingRequest) (ResolveRoutingResult, error) {
	requestModel, scenario, err := AgentRoutingKey(req.AgentType)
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
	AgentType aiagent.AgentType `json:"agent_type"`
}

// ShowResult is the assembled data for the Show operation — replaces the
// data-gathering half of showAgentConfig in
// internal/command/agent_command.go. Rendering (fmt.Printf calls) stays in
// the caller.
type ShowResult struct {
	Info    aiagent.AgentInfo    `json:"info"`
	Routing ResolveRoutingResult `json:"routing"`
}

// Show assembles agent info plus its current routing rule status.
func (uc *AgentUseCase) Show(req ShowRequest) (ShowResult, error) {
	info, ok := aiagent.GetAgentInfo(req.AgentType)
	if !ok {
		return ShowResult{}, ErrUnsupportedAgentType{AgentType: req.AgentType}
	}

	routing, err := uc.ResolveRouting(ResolveRoutingRequest{AgentType: req.AgentType})
	if err != nil {
		return ShowResult{}, err
	}

	return ShowResult{Info: info, Routing: routing}, nil
}

// Apply updates routing rules when requested and writes the configuration files.
func (uc *AgentUseCase) Apply(req *agent.ApplyAgentRequest) (*agent.ApplyAgentResult, error) {
	return agent.NewAgentApply(uc.cfg, uc.baseURL).ApplyAgent(req)
}

// Restore restores an agent's config files from their most recent backup.
func (uc *AgentUseCase) Restore(req *agent.RestoreAgentRequest) (*agent.RestoreAgentResult, error) {
	return agent.NewAgentApply(uc.cfg, uc.baseURL).RestoreAgent(req)
}
