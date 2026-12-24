package toolconfig

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// collectWorkBuddyRuleModels returns the request_models of every active rule in
// the WorkBuddy scenario, deduplicated and in declaration order.
func collectWorkBuddyRuleModels(cfg *config.Config) []string {
	return ScenarioRuleModels(cfg, typ.ScenarioWorkBuddy)
}

const noWorkBuddyRulesMessage = "Add a model rule for WorkBuddy first — Auto Config writes one WorkBuddy model per rule."

// workBuddyDisplayPaths names the installed editions' files, or every edition's
// when none is installed, so the UI always shows where Auto Config looks.
func workBuddyDisplayPaths(installed, all []WorkBuddyTarget) string {
	if len(installed) > 0 {
		return WorkBuddyDisplayPaths(installed)
	}
	return WorkBuddyDisplayPaths(all)
}

func workBuddyURL(cfg *config.Config) string { return cfg.LocalBaseURL() + "/tingly/workbuddy" }

// ApplyWorkBuddy updates all installed editions from active rules.
func ApplyWorkBuddy(cfg *config.Config) (*WorkBuddyApplyResult, error) {
	models := collectWorkBuddyRuleModels(cfg)
	if len(models) == 0 {
		return &WorkBuddyApplyResult{ApplyResult: ApplyResult{Message: noWorkBuddyRulesMessage}}, nil
	}
	return ApplyWorkBuddyConfig(workBuddyURL(cfg), cfg.GetModelToken(), models)
}

type WorkBuddyPreview struct {
	ConfigJSON, Path, Message string
	Models                    []string
}

// PreviewWorkBuddy shows only masked credentials, even when no edition is installed.
func PreviewWorkBuddy(cfg *config.Config) (WorkBuddyPreview, error) {
	installed, all, err := WorkBuddyTargets()
	if err != nil {
		return WorkBuddyPreview{}, err
	}
	models := collectWorkBuddyRuleModels(cfg)
	entries := BuildWorkBuddyModelEntries(workBuddyURL(cfg), maskSecret(cfg.GetModelToken()), models)
	out, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return WorkBuddyPreview{}, fmt.Errorf("Failed to generate config JSON: %w", err)
	}
	resp := WorkBuddyPreview{ConfigJSON: string(out), Path: workBuddyDisplayPaths(installed, all), Models: models}
	switch {
	case len(models) == 0:
		resp.Message = noWorkBuddyRulesMessage
	case len(installed) == 0:
		resp.Message = WorkBuddyNotInstalledMessage(all)
	}

	return resp, nil
}

func WorkBuddyStatus(cfg *config.Config) (path, state string, diffs []ClientConfigDiff, err error) {
	installed, all, err := WorkBuddyTargets()
	if err != nil {
		return "", "", nil, err
	}
	state, diffs = CompareWorkBuddyTargets(installed, collectWorkBuddyRuleModels(cfg))
	return workBuddyDisplayPaths(installed, all), state, diffs, nil
}

// RestoreWorkBuddy attempts each edition independently, reporting partial restores.
func RestoreWorkBuddy() (*RestoreAgentResult, error) {
	const agentType = "workbuddy"
	installed, all, err := WorkBuddyTargets()
	if err != nil {
		return nil, err
	}
	if len(installed) == 0 {

		msg := WorkBuddyNotInstalledMessage(all)
		return &RestoreAgentResult{AgentType: agentType, Failures: []string{msg}, Message: "Restore failed for " + agentType + ": " + msg}, nil
	}
	resp := RestoreAgentResult{AgentType: agentType, RestoredFiles: []string{}, PreRestoreBackups: []string{}}
	var restored []string
	for _, t := range installed {
		r, err := RestoreLatestBackup(t.Path)
		if err != nil {
			msg := err.Error()
			if r != nil && r.Message != "" {
				msg = r.Message
			}
			resp.Failures = append(resp.Failures, t.DisplayPath+": "+msg)
			continue
		}
		restored = append(restored, t.DisplayPath)
		resp.RestoredFiles = append(resp.RestoredFiles, t.DisplayPath+" <- "+r.RestoredFrom)
		if r.PreRestoreBackup != "" {
			resp.PreRestoreBackups = append(resp.PreRestoreBackups, r.PreRestoreBackup)
		}
	}
	resp.Success = len(restored) > 0 && len(resp.Failures) == 0
	switch {
	case resp.Success:
		resp.Message = "Restored " + strings.Join(restored, ", ")
	case len(restored) > 0:
		resp.Message = "Partially restored " + agentType + ": restored " + strings.Join(restored, ", ") +
			"; failed " + strings.Join(resp.Failures, "; ")
	default:
		resp.Message = "Restore failed for " + agentType + ": " + strings.Join(resp.Failures, "; ")
	}
	return &resp, nil
}
