package configsource

import (
	"strings"

	guardrailscore "github.com/tingly-dev/tingly-box/internal/guardrails/core"
)

func filterSupportedScenarios(values []string, supportedScenarios []string) []string {
	if len(values) == 0 {
		return values
	}
	supported := make(map[string]struct{}, len(supportedScenarios))
	for _, scenario := range supportedScenarios {
		supported[scenario] = struct{}{}
	}
	filtered := make([]string, 0, len(values))
	for _, value := range values {
		if _, ok := supported[value]; ok {
			filtered = append(filtered, value)
		}
	}
	return filtered
}

// NormalizeScope drops scenarios the server does not support.
func NormalizeScope(scope guardrailscore.Scope, supportedScenarios []string) guardrailscore.Scope {
	scope.Scenarios = filterSupportedScenarios(scope.Scenarios, supportedScenarios)
	return scope
}

func groupExists(groups []guardrailscore.PolicyGroup, id string) bool {
	if strings.TrimSpace(id) == "" {
		return true
	}
	for _, group := range groups {
		if group.ID == id {
			return true
		}
	}
	return false
}

// NormalizeGroups trims group IDs and drops blanks and duplicates.
func NormalizeGroups(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

// GroupsExist reports whether every non-blank ID names a defined group.
func GroupsExist(groups []guardrailscore.PolicyGroup, ids []string) bool {
	for _, id := range NormalizeGroups(ids) {
		if !groupExists(groups, id) {
			return false
		}
	}
	return true
}

// RenameGroupRefs rewrites policy references to group fromID in place and
// reports whether any changed.
func RenameGroupRefs(policies []guardrailscore.Policy, fromID, toID string) bool {
	changed := false
	for i := range policies {
		for j, groupID := range policies[i].Groups {
			if groupID == fromID {
				policies[i].Groups[j] = toID
				changed = true
			}
		}
	}
	return changed
}

// CollectGroups returns the distinct group IDs the policies reference.
func CollectGroups(policies []guardrailscore.Policy) []string {
	seen := make(map[string]struct{})
	out := make([]string, 0)
	for _, policy := range policies {
		for _, groupID := range NormalizeGroups(policy.Groups) {
			if _, ok := seen[groupID]; ok {
				continue
			}
			seen[groupID] = struct{}{}
			out = append(out, groupID)
		}
	}
	return out
}

// DefaultGroup is added to the root config when an imported policy refers to
// the default group and the root does not define it.
var DefaultGroup = guardrailscore.PolicyGroup{
	ID:       guardrailscore.DefaultPolicyGroupID,
	Name:     "Default",
	Enabled:  true,
	Severity: "high",
}

// EnsureDefaultGroup adds DefaultGroup unless the config defines it, and
// reports whether it did.
func EnsureDefaultGroup(rootCfg *guardrailscore.Config) bool {
	for _, group := range rootCfg.Groups {
		if group.ID == DefaultGroup.ID {
			return false
		}
	}
	rootCfg.Groups = append(rootCfg.Groups, DefaultGroup)
	return true
}

// UsesGroup reports whether any policy references groupID.
func UsesGroup(policies []guardrailscore.Policy, groupID string) bool {
	for _, policy := range policies {
		for _, candidate := range policy.Groups {
			if candidate == groupID {
				return true
			}
		}
	}
	return false
}
