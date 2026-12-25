package agent

import (
	"fmt"
	"strings"

	aiagent "github.com/tingly-dev/tingly-box/ai/agent"
	serverconfig "github.com/tingly-dev/tingly-box/internal/config"
)

// AgentApply handles agent configuration with routing rules (Tingly-Box specific)
type AgentApply struct {
	config  *serverconfig.Config
	baseURL string
}

// NewAgentApply creates a new AgentApply instance. baseURL is the gateway the
// written configs point at: config.LocalBaseURL in the server,
// AppManager.RuntimeBaseURL in a CLI process.
func NewAgentApply(cfg *serverconfig.Config, baseURL string) *AgentApply {
	return &AgentApply{
		config:  cfg,
		baseURL: baseURL,
	}
}

// ApplyAgent applies configuration including routing rules
// This is the main entry point for Tingly-Box agent configuration
func (aa *AgentApply) ApplyAgent(req *aiagent.ApplyAgentRequest) (*aiagent.ApplyAgentResult, error) {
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
		provider, err := aa.config.GetProviderByUUID(req.Provider)
		if err != nil || provider == nil {
			warnings = append(warnings, fmt.Sprintf("provider %s not found; skipping routing rule update", req.Provider))
		} else {
			providerName, providerUUID, model = provider.Name, provider.UUID, req.Model
			created, updated, err := aa.createOrUpdateRules(req.AgentType, req.Provider, req.Model)
			if err != nil {
				warnings = append(warnings, fmt.Sprintf("failed to create/update routing rules: %v", err))
			} else {
				rulesCreated, rulesUpdated = created, updated
			}
		}
	}

	// 2. The config files: the same applies as the Web UI's, re-run on what
	// each file holds now.
	fileResult, err := aa.applyFiles(req)
	if err != nil {
		return nil, err
	}
	fileResult.Warnings = append(fileResult.Warnings, warnings...)
	fileResult.ProviderName, fileResult.ProviderUUID, fileResult.Model = providerName, providerUUID, model
	fileResult.RulesCreated, fileResult.RulesUpdated = rulesCreated, rulesUpdated

	fileResult.Message = aa.buildResultMessage(fileResult)
	return fileResult, nil
}

// applyFiles writes the agent's config files with the shared applies.
func (aa *AgentApply) applyFiles(req *aiagent.ApplyAgentRequest) (*aiagent.ApplyAgentResult, error) {
	switch req.AgentType {
	case aiagent.AgentTypeClaudeCode:
		applyReq, _, err := AppliedMainClaudeCodeApply()
		if err != nil {
			return nil, fmt.Errorf("read Claude Code settings: %w", err)
		}
		applyReq.InstallStatusLine = applyReq.InstallStatusLine || req.InstallStatusLine
		main, err := ApplyMainClaudeCodeSettings(aa.config, aa.baseURL, applyReq)
		if err != nil {
			return nil, err
		}
		return mainClaudeCodeAgentResult(main), nil
	case aiagent.AgentTypeCodex:
		applyReq, err := AppliedCodexApply()
		if err != nil {
			return nil, fmt.Errorf("read Codex config: %w", err)
		}
		r, err := ApplyCodex(aa.config, aa.baseURL, applyReq)
		if err != nil {
			return nil, err
		}
		return fileAgentResult(aiagent.AgentTypeCodex, fileWrite{"~/.codex/config.toml", r.Config}, fileWrite{"~/.codex/auth.json", r.Auth}), nil
	case aiagent.AgentTypeOpenCode:
		r, err := ApplyOpenCode(aa.config, aa.baseURL)
		if err != nil {
			return nil, err
		}
		return fileAgentResult(aiagent.AgentTypeOpenCode, fileWrite{"~/.config/opencode/opencode.json", *r}), nil
	case aiagent.AgentTypeDsh:
		prefs, err := AppliedDshPrefs()
		if err != nil {
			return nil, fmt.Errorf("read dsh settings: %w", err)
		}
		r, err := ApplyDsh(aa.config, aa.baseURL, prefs)
		if err != nil {
			return nil, err
		}
		return fileAgentResult(aiagent.AgentTypeDsh, fileWrite{"$DSH_HOME/settings.yaml", r.Settings}, fileWrite{"$DSH_HOME/.credentials.yaml", r.Credentials}), nil
	}
	return nil, fmt.Errorf("unknown agent type: %s", req.AgentType)
}

// fileWrite is one file an apply wrote.
type fileWrite struct {
	path   string
	result ApplyResult
}

// fileAgentResult reports file writes as an agent result.
func fileAgentResult(agentType aiagent.AgentType, writes ...fileWrite) *aiagent.ApplyAgentResult {
	out := &aiagent.ApplyAgentResult{AgentType: agentType, Success: true}
	for _, w := range writes {
		if w.result.Success {
			out.ConfigFiles = append(out.ConfigFiles, w.path)
		} else {
			out.Success = false
			if out.Message == "" {
				out.Message = w.result.Message
			}
		}
		if w.result.BackupPath != "" {
			out.BackupPaths = append(out.BackupPaths, w.result.BackupPath)
		}
	}
	return out
}

// createOrUpdateRules creates or updates routing rules for the given agent type
func (aa *AgentApply) createOrUpdateRules(agentType aiagent.AgentType, providerUUID, model string) (int, int, error) {
	switch agentType {
	case aiagent.AgentTypeClaudeCode:
		return aa.createOrUpdateClaudeCodeRules(providerUUID, model)
	case aiagent.AgentTypeOpenCode:
		return aa.createOrUpdateOpenCodeRules(providerUUID, model)
	case aiagent.AgentTypeCodex:
		return aa.createOrUpdateCodexRules(providerUUID, model)
	case aiagent.AgentTypeDsh:
		return aa.createOrUpdateDshRules(providerUUID, model)
	default:
		return 0, 0, fmt.Errorf("agent type %s not implemented", agentType)
	}
}

// RestoreAgent restores configuration files from backup
func (aa *AgentApply) RestoreAgent(req *aiagent.RestoreAgentRequest) (*aiagent.RestoreAgentResult, error) {
	return RestoreAgent(req.AgentType)
}

// mainClaudeCodeAgentResult reports a main settings apply as an agent result.
func mainClaudeCodeAgentResult(r *MainClaudeCodeApplyResult) *aiagent.ApplyAgentResult {
	out := fileAgentResult(aiagent.AgentTypeClaudeCode, fileWrite{"~/.claude/settings.json", r.Settings}, fileWrite{"~/.claude.json", r.Onboarding})
	if r.StatusLinePath != "" {
		out.ConfigFiles = append(out.ConfigFiles, r.StatusLinePath)
	}
	return out
}

// buildResultMessage builds a human-readable result message
func (aa *AgentApply) buildResultMessage(result *aiagent.ApplyAgentResult) string {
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
