package pipeline

import (
	"sort"
	"time"

	guardrails "github.com/tingly-dev/tingly-box/internal/guardrails"
	guardrailscore "github.com/tingly-dev/tingly-box/internal/guardrails/core"
	guardrailsutils "github.com/tingly-dev/tingly-box/internal/guardrails/utils"
	"github.com/tingly-dev/tingly-box/pkg/pii"
)

func recordGuardrailsMaskHistory(
	runtime *guardrails.Guardrails,
	input guardrailscore.Input,
	mapping *pii.Mapping,
	phase string,
) {
	if runtime == nil || mapping == nil {
		return
	}
	history := runtime.HistoryStore()
	if history == nil {
		return
	}

	aliasSet := make(map[string]struct{})
	for alias := range mapping.AliasToReal {
		if alias != "" {
			aliasSet[alias] = struct{}{}
		}
	}

	aliasHits := sortedKeys(aliasSet)
	if len(aliasHits) == 0 {
		return
	}

	entry := guardrailsutils.Entry{
		Time:      time.Now(),
		Scenario:  input.Scenario,
		Model:     input.Model,
		Provider:  input.ProviderName(),
		Direction: string(input.Direction),
		Phase:     phase,
		Verdict:   string(guardrailscore.VerdictMask),
		Preview:   input.Content.LatestPreview(160),
		AliasHits: aliasHits,
	}
	if input.Content.Command != nil {
		entry.CommandName = input.Content.Command.Name
	}
	history.Add(entry)
}

func sortedKeys(values map[string]struct{}) []string {
	if len(values) == 0 {
		return nil
	}

	out := make([]string, 0, len(values))
	for value := range values {
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}
