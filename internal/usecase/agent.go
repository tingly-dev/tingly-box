package usecase

import (
	"fmt"
	"strings"

	serverconfig "github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/toolconfig"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// AgentUseCase implements Agent Apply/Show/Restore request assembly and
// routing-rule resolution. It holds a *serverconfig.Config directly (not an
// AppManager — see .design/usecase-layer.md, "Construction").
//
// Apply synchronizes optional routing rules before writing tool files.
// Restore only affects files on disk.
type AgentUseCase struct {
	cfg     *serverconfig.Config
	baseURL string
}

// NewAgentUseCase takes the local gateway URL used for file writes.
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
	Info    toolconfig.AgentInfo `json:"info"`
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

// Apply updates optional routing rules before resolving the tool's configuration.
// A rule update failure remains a warning, so existing rules can still be applied.
func (uc *AgentUseCase) Apply(req *toolconfig.ApplyAgentRequest) (*toolconfig.ApplyAgentResult, error) {
	// Validate agent type
	if !req.AgentType.IsValid() {
		return nil, fmt.Errorf("unknown agent type: %s", req.AgentType)
	}

	// 1. Routing rules first, so the files written next carry a rule this
	// apply creates.
	var warnings []string
	var providerName, providerUUID, model string
	var rulesCreated, rulesUpdated int
	if req.Provider != "" && req.Model != "" {
		provider, err := uc.cfg.GetProviderByUUID(req.Provider)
		if err != nil || provider == nil {
			warnings = append(warnings, fmt.Sprintf("provider %s not found; skipping routing rule update", req.Provider))
		} else {
			providerName, providerUUID, model = provider.Name, provider.UUID, req.Model
			created, updated, err := toolconfig.UpdateRoutingRules(uc.cfg, req.AgentType, req.Provider, req.Model)
			if err != nil {
				warnings = append(warnings, fmt.Sprintf("failed to create/update routing rules: %v", err))
			} else {
				rulesCreated, rulesUpdated = created, updated
			}
		}
	}

	// 2. The config files: the same applies as the Web UI's, re-run on what
	// each file holds now.
	fileResult, err := toolconfig.ApplyFiles(uc.cfg, uc.baseURL, req)
	if err != nil {
		return nil, err
	}
	fileResult.Warnings = append(fileResult.Warnings, warnings...)
	fileResult.ProviderName, fileResult.ProviderUUID, fileResult.Model = providerName, providerUUID, model
	fileResult.RulesCreated, fileResult.RulesUpdated = rulesCreated, rulesUpdated

	fileResult.Message = buildResultMessage(fileResult)
	return fileResult, nil
}

// Restore rolls back the registered files without changing routing rules.
func (uc *AgentUseCase) Restore(req *toolconfig.RestoreAgentRequest) (*toolconfig.RestoreAgentResult, error) {
	return toolconfig.RestoreAgent(req.AgentType)
}

// buildResultMessage builds a human-readable result message
func buildResultMessage(result *toolconfig.ApplyAgentResult) string {
	if !result.Success {
		// Keep the reason the file apply gave: the CLI prints only this
		// message.
		if result.Message != "" {
			return result.Message
		}
		return "Configuration application failed"
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Configuration applied for %s\n", result.AgentType))
	if result.ProviderName != "" {
		sb.WriteString(fmt.Sprintf("Provider: %s\n", result.ProviderName))
	}
	if result.Model != "" {
		sb.WriteString(fmt.Sprintf("Model: %s\n", result.Model))
	}

	if len(result.ConfigFiles) > 0 {
		sb.WriteString("\nFiles modified:\n")
		for _, f := range result.ConfigFiles {
			sb.WriteString(fmt.Sprintf("  - %s\n", f))
		}
	}

	if result.RulesCreated > 0 {
		sb.WriteString(fmt.Sprintf("\nRouting rules created: %d\n", result.RulesCreated))
	}
	if result.RulesUpdated > 0 {
		sb.WriteString(fmt.Sprintf("Routing rules updated: %d\n", result.RulesUpdated))
	}

	if len(result.BackupPaths) > 0 {
		sb.WriteString("\nBackups:\n")
		for _, p := range result.BackupPaths {
			sb.WriteString(fmt.Sprintf("  - %s\n", p))
		}
	}

	if len(result.Warnings) > 0 {
		sb.WriteString("\nWarnings:\n")
		for _, w := range result.Warnings {
			sb.WriteString(fmt.Sprintf("  - %s\n", w))
		}
	}

	return sb.String()
}
