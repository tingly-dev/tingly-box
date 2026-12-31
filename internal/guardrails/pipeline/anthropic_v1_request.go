package pipeline

import (
	"context"

	"github.com/anthropics/anthropic-sdk-go/v2"

	"github.com/tingly-dev/spii"
	guardrails "github.com/tingly-dev/tingly-box/internal/guardrails"
	guardrailsadapter "github.com/tingly-dev/tingly-box/internal/guardrails/adapter"
	guardrailscore "github.com/tingly-dev/tingly-box/internal/guardrails/core"
	guardrailsmutate "github.com/tingly-dev/tingly-box/internal/guardrails/mutate"
)

// ProcessAnthropicV1Request runs the merged request pipeline for Anthropic v1
// requests: tool_result filtering first, then PII/secret masking.
func ProcessAnthropicV1Request(
	ctx context.Context,
	runtime *guardrails.Guardrails,
	input guardrailscore.Input,
) error {
	req, ok := input.Payload.Request.(*anthropic.MessageNewParams)
	if !ok || req == nil {
		return nil
	}

	return processAnthropicRequest(
		ctx,
		runtime,
		input,
		"v1",
		guardrailsadapter.RefreshInputFromAnthropicV1Request,
		EvaluateAnthropicV1ToolResultRequest,
		func(mapping *spii.Mapping) (bool, bool) {
			return guardrailsmutate.MaskAnthropicV1RequestSensitive(req, runtime.Anonymizer(), mapping)
		},
	)
}
