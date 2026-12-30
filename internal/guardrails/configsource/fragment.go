package configsource

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"

	guardrailscore "github.com/tingly-dev/tingly-box/internal/guardrails/core"
)

// PolicyIDs returns the non-blank policy IDs in cfg.
func PolicyIDs(cfg guardrailscore.Config) []string {
	ids := make([]string, 0, len(cfg.Policies))
	for _, policy := range cfg.Policies {
		if strings.TrimSpace(policy.ID) == "" {
			continue
		}
		ids = append(ids, policy.ID)
	}
	return ids
}

// ValidateNewPolicyIDs checks that every policy in fragmentCfg has an ID that
// is unique within the fragment and not already used in existing.
func ValidateNewPolicyIDs(fragmentCfg guardrailscore.Config, existing guardrailscore.Config) error {
	seen := make(map[string]struct{}, len(existing.Policies))
	for _, policy := range existing.Policies {
		if strings.TrimSpace(policy.ID) == "" {
			continue
		}
		seen[policy.ID] = struct{}{}
	}
	for _, policy := range fragmentCfg.Policies {
		policyID := strings.TrimSpace(policy.ID)
		if policyID == "" {
			return fmt.Errorf("imported policy id is required")
		}
		if _, ok := seen[policyID]; ok {
			return fmt.Errorf("policy %q already exists", policyID)
		}
		seen[policyID] = struct{}{}
	}
	return nil
}

// MarshalFragment serializes the policies of cfg as a fragment file (policies
// only).
func MarshalFragment(cfg guardrailscore.Config) ([]byte, error) {
	return yaml.Marshal(guardrailscore.Config{
		Policies: cfg.Policies,
	})
}

// CountPolicies returns the number of policies in cfg.
func CountPolicies(cfg guardrailscore.Config) int {
	return len(cfg.Policies)
}
