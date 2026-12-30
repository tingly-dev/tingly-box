package pipeline

import (
	"context"

	"github.com/sirupsen/logrus"

	"github.com/tingly-dev/spii"
	guardrails "github.com/tingly-dev/tingly-box/internal/guardrails"
	guardrailscore "github.com/tingly-dev/tingly-box/internal/guardrails/core"
)

type requestRefreshFunc func(input guardrailscore.Input) guardrailscore.Input

type requestToolResultFunc func(
	ctx context.Context,
	runtime *guardrails.Guardrails,
	input guardrailscore.Input,
) (ToolResultMutation, error)

type requestMaskFunc func(mapping *spii.Mapping) (bool, bool)

// processAnthropicRequest runs the shared request-side pipeline:
// 1. rebuild the normalized input from the latest raw request
// 2. auto-detect and mask PII/secrets in the raw request
// 3. rebuild the input after masking so later stages see the safe payload
// 4. evaluate tool_result content as a fallback check on the masked request
//
// This ordering lets masking de-risk PII and secrets that are safe to alias
// in-place, while still leaving tool_result evaluation as a final policy guard
// for anything the mask step did not neutralize.
func processAnthropicRequest(
	ctx context.Context,
	runtime *guardrails.Guardrails,
	input guardrailscore.Input,
	protocolLabel string,
	refresh requestRefreshFunc,
	evaluateToolResult requestToolResultFunc,
	applyMask requestMaskFunc,
) error {
	// ------------------------------------------------------------------
	// Stage 1: build request input from the current raw payload
	// ------------------------------------------------------------------
	initialInput := refresh(input)

	// ------------------------------------------------------------------
	// Stage 2: auto-detect and mask PII/secrets in the latest raw request.
	//
	// The mask stage is part of the guardrails feature and only runs while
	// guardrails are *active* for the scenario, i.e. the runtime reports at
	// least one enabled group with an enabled policy (HasActivePolicies,
	// refreshed on every guardrails config write via GuardrailsState.Set →
	// refreshActivationState). This makes the group/rule "enabled" switches
	// actually turn the PII masker off — previously it rewrote requests even
	// with every group/rule disabled, as long as the extension flag was on.
	// The extension flag (scenario/_global `guardrails`) remains the master
	// gate above this; when it is off the pipeline is never entered.
	// ------------------------------------------------------------------
	maskState := initialInput.SensitiveMaskState()
	if maskState == nil {
		maskState = spii.NewMapping()
	}
	maskChanged, latestTurnChanged := false, false
	if runtime != nil && runtime.IsActive() {
		maskChanged, latestTurnChanged = applyMask(maskState)
	} else {
		logrus.Debugf("Guardrails sensitive-data mask skipped (%s): guardrails inactive (no enabled group/policy)", protocolLabel)
	}
	initialInput.State.SensitiveMask = maskState

	// ------------------------------------------------------------------
	// Stage 3: rebuild after masking so later stages see final text
	// ------------------------------------------------------------------
	postMask := refresh(initialInput)
	postMask.State.SensitiveMask = maskState
	if maskChanged && latestTurnChanged {
		recordGuardrailsMaskHistory(runtime, postMask, maskState, "request_mask")
		logrus.Debugf("Guardrails sensitive-data mask applied (%s) aliases=%d", protocolLabel, len(maskState.AliasToReal))
	}

	// ------------------------------------------------------------------
	// Stage 4: evaluate and mutate tool_result content as a fallback check
	// ------------------------------------------------------------------
	toolResult, err := evaluateToolResult(ctx, runtime, postMask)
	if err != nil {
		postMask.SetContextValue("guardrails_error", err.Error())
		return err
	}
	if toolResult.Changed {
		toolResult.Input.SetContextValue("guardrails_block_message", toolResult.Message)
		toolResult.Input.SetContextValue("guardrails_block_index", 0)
		logrus.Debugf("Guardrails: tool_result replaced (%s) len=%d", protocolLabel, len(toolResult.Message))
	}
	if toolResult.Evaluation.Result.Verdict == guardrailscore.VerdictBlock {
		runtime.AddHistory(toolResult.Input, toolResult.Evaluation.Result, "tool_result", "")
	}
	return nil
}
