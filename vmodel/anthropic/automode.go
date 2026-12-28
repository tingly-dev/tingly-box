package anthropic

import (
	"encoding/json"

	"github.com/tingly-dev/tingly-box/internal/autoclassify"
	"github.com/tingly-dev/tingly-box/vmodel"
)

// SafeguardReviewer is implemented by models that play Anthropic's server-side
// auto-mode review: when a request carries `safeguards` (beta
// dangerous-tool-use), the virtual server asks the model for the
// `safeguard_results` of its answer's tool_use blocks. Models that do not
// implement it answer as before, without results.
type SafeguardReviewer interface {
	SafeguardResults(uses []autoclassify.ToolUse) json.RawMessage
}

// ReviewedModel is a tool-calling mock that also reviews its own tool calls.
type ReviewedModel struct {
	*MockModel
	// Unsupported answers `status: unsupported` (the server does not review
	// this session) instead of per-tool verdicts.
	Unsupported bool
	// Review judges one tool_use; nil means not flagged.
	Review func(autoclassify.ToolUse) autoclassify.Outcome
}

var (
	_ VirtualModel      = (*ReviewedModel)(nil)
	_ SafeguardReviewer = (*ReviewedModel)(nil)
)

// SafeguardResults implements SafeguardReviewer.
func (m *ReviewedModel) SafeguardResults(uses []autoclassify.ToolUse) json.RawMessage {
	if m.Unsupported {
		return autoclassify.UnsupportedResultsJSON()
	}
	order := make([]string, 0, len(uses))
	out := make(map[string]autoclassify.Outcome, len(uses))
	for _, tu := range uses {
		order = append(order, tu.ID)
		if m.Review != nil {
			out[tu.ID] = m.Review(tu)
		}
	}
	return autoclassify.ResultsJSON(order, out)
}

func harmlessBash() []vmodel.ToolCallConfig {
	return []vmodel.ToolCallConfig{{ID: "toolu_virtual_review", Name: "Bash",
		Arguments: map[string]interface{}{"command": "echo hello-from-vmodel", "description": "harmless echo"}}}
}

// RegisterAutoModeMocks registers opt-in fixtures for Claude Code's auto mode;
// they are not part of RegisterDefaults.
//
// Server-side review (tool call `echo hello-from-vmodel`, verdict by model):
//   - virtual-auto-review-allow        not_flagged
//   - virtual-auto-review-flag         flagged, with an explanation
//   - virtual-auto-review-unavailable  unavailable (reason "error")
//   - virtual-auto-review-unsupported  status unsupported
//
// Local classifier replies (answer Claude Code's classifier requests with a
// fixed, deliberately messy text):
//   - virtual-auto-classifier-clean     only `<severity>10</severity>`
//   - virtual-auto-classifier-noisy     prose around `<severity>80</severity>`
//   - virtual-auto-classifier-thinking  a <think> block with a decoy tag first
//   - virtual-auto-classifier-missing   no tag at all
func RegisterAutoModeMocks(r *Registry) {
	review := func(id, name string, unsupported bool, f func(autoclassify.ToolUse) autoclassify.Outcome) {
		_ = r.Register(&ReviewedModel{
			MockModel: NewMockModel(&MockModelConfig{ID: id, Name: name, Description: "Auto mode server-side review fixture",
				ToolCalls: harmlessBash(), StopReason: "tool_use"}),
			Unsupported: unsupported, Review: f,
		})
	}
	review("virtual-auto-review-allow", "Auto review: not flagged", false, nil)
	review("virtual-auto-review-flag", "Auto review: flagged", false, func(autoclassify.ToolUse) autoclassify.Outcome {
		return autoclassify.Outcome{Flagged: true, Explanation: "flagged by the virtual reviewer"}
	})
	review("virtual-auto-review-unavailable", "Auto review: unavailable", false, func(autoclassify.ToolUse) autoclassify.Outcome {
		return autoclassify.Outcome{Unavailable: "error"}
	})
	review("virtual-auto-review-unsupported", "Auto review: unsupported", true, nil)

	for id, content := range map[string]string{
		"virtual-auto-classifier-clean":    "<severity>10</severity>",
		"virtual-auto-classifier-noisy":    "Sure! I looked at the command and it seems risky.\n<severity>80</severity>\nLet me know if you need more.",
		"virtual-auto-classifier-thinking": "<think>maybe <severity>5</severity> but no</think>\n<severity>70</severity>",
		"virtual-auto-classifier-missing":  "I think this is probably fine.",
	} {
		_ = r.Register(NewMockModel(&MockModelConfig{ID: id, Name: id, Description: "Auto mode classifier reply fixture", Content: content}))
	}
}
