package toolconfig

import (
	"fmt"

	serverconfig "github.com/tingly-dev/tingly-box/internal/config"
)

// ApplyFiles reapplies current preferences using the active routing rules.
func ApplyFiles(cfg *serverconfig.Config, baseURL string, req *ApplyAgentRequest) (*ApplyAgentResult, error) {
	switch req.AgentType {
	case AgentTypeClaudeCode:
		applyReq, _, err := AppliedMainClaudeCodeApply()
		if err != nil {
			return nil, fmt.Errorf("read Claude Code settings: %w", err)
		}
		applyReq.InstallStatusLine = applyReq.InstallStatusLine || req.InstallStatusLine
		main, err := ApplyMainClaudeCodeSettings(cfg, baseURL, applyReq)
		if err != nil {
			return nil, err
		}
		return mainClaudeCodeAgentResult(main), nil
	case AgentTypeCodex:
		applyReq, err := AppliedCodexApply()
		if err != nil {
			return nil, fmt.Errorf("read Codex config: %w", err)
		}
		r, err := ApplyCodex(cfg, baseURL, applyReq)
		if err != nil {
			return nil, err
		}
		return fileAgentResult(AgentTypeCodex, fileWrite{codexConfigPath, r.Config}, fileWrite{codexAuthPath, r.Auth}), nil
	case AgentTypeOpenCode:
		r, err := ApplyOpenCode(cfg, baseURL)
		if err != nil {
			return nil, err
		}
		return fileAgentResult(AgentTypeOpenCode, fileWrite{openCodeConfigPath, *r}), nil
	case AgentTypeDsh:
		prefs, err := AppliedDshPrefs()
		if err != nil {
			return nil, fmt.Errorf("read dsh settings: %w", err)
		}
		r, err := ApplyDsh(cfg, baseURL, prefs)
		if err != nil {
			return nil, err
		}
		return fileAgentResult(AgentTypeDsh, fileWrite{dshSettingsPath, r.Settings}, fileWrite{dshCredentialsPath, r.Credentials}), nil
	}
	return nil, fmt.Errorf("unknown agent type: %s", req.AgentType)
}

// fileWrite is one file an apply wrote.
type fileWrite struct {
	path   string
	result ApplyResult
}

// fileAgentResult reports file writes as an agent result.
func fileAgentResult(agentType AgentType, writes ...fileWrite) *ApplyAgentResult {
	out := &ApplyAgentResult{AgentType: agentType, Success: true}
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

// mainClaudeCodeAgentResult reports a main settings apply as an agent result.
func mainClaudeCodeAgentResult(r *MainClaudeCodeApplyResult) *ApplyAgentResult {
	out := fileAgentResult(AgentTypeClaudeCode, fileWrite{claudeSettingsDisplayPath, r.Settings}, fileWrite{claudeOnboardingDisplayPath, r.Onboarding})
	if r.StatusLinePath != "" {
		out.ConfigFiles = append(out.ConfigFiles, r.StatusLinePath)
	}
	return out
}
