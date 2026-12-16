package protocolserver

import (
	"github.com/anthropics/anthropic-sdk-go"
	"github.com/gin-gonic/gin"
	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/guardrails"
	guardrailscore "github.com/tingly-dev/tingly-box/internal/guardrails/core"
	guardrailspipeline "github.com/tingly-dev/tingly-box/internal/guardrails/pipeline"
	"github.com/tingly-dev/tingly-box/internal/typ"
	"github.com/tingly-dev/tingly-box/pkg/pii"
)

// This file holds the gateway-facing half of guardrails runtime evaluation:
// building the evaluation envelope and applying request/response mutation
// during a live model request. The other half — the mutex-guarded runtime
// pointer itself and its admin-facing accessors (swap, activation refresh,
// credential cache refresh) — stays in root server/guardrails_runtime.go as
// the single source of truth, since webui's admin handlers and root's own
// lifecycle code (NewServer, config watcher, options) need it too.
//
// Callers here receive the current *guardrails.Guardrails snapshot as an
// explicit parameter (typically via (*server.Server).CurrentGuardrailsRuntime())
// rather than reaching for shared state, keeping this package independent of
// *server.Server.

// GuardrailsSupportedScenarios lists the scenarios guardrails can gate.
var GuardrailsSupportedScenarios = []string{
	string(typ.ScenarioAnthropic),
	string(typ.ScenarioClaudeCode),
}

// GuardrailsSupportsScenario reports whether scenario is one guardrails can gate.
func GuardrailsSupportsScenario(scenario string) bool {
	base := typ.RuleScenario(scenario).Base()
	for _, supported := range GuardrailsSupportedScenarios {
		if base == typ.RuleScenario(supported) {
			return true
		}
	}
	return false
}

// GuardrailsEnabledForScenario centralizes feature-flag checks so protocol
// handlers do not repeat scenario/global guardrails gating logic.
func GuardrailsEnabledForScenario(cfg *config.Config, runtime *guardrails.Guardrails, scenario string) bool {
	if runtime == nil || runtime.PolicyEngine() == nil || cfg == nil {
		return false
	}
	if !GuardrailsSupportsScenario(scenario) {
		return false
	}
	return cfg.GetScenarioFlag(typ.RuleScenario(scenario), constant.ExtensionGuardrails) ||
		cfg.GetScenarioFlag(typ.ScenarioGlobal, constant.ExtensionGuardrails)
}

// EnsureGuardrailsCredentialMaskState is unused by the request/response hot
// path now (masking moved to EnsureGuardrailsSensitiveMaskState below); it stays
// only because evaluate.ContentPolicy's CredentialRefs-triggered rules still
// read Input.CredentialMaskState(), which now always sees nil and passes
// those rules through.
func EnsureGuardrailsCredentialMaskState(c *gin.Context) *guardrailscore.CredentialMaskState {
	if c == nil {
		return nil
	}
	if existing, ok := c.Get(constant.CtxKeyCredentialMaskState); ok {
		if state, ok := existing.(*guardrailscore.CredentialMaskState); ok && state != nil {
			return state
		}
	}
	state := guardrailscore.NewCredentialMaskState()
	c.Set(constant.CtxKeyCredentialMaskState, state)
	return state
}

// EnsureGuardrailsSensitiveMaskState returns the request-scoped PII mask mapping
// for the gin context, creating it on first use. One mapping per client
// request keeps alias tokens consistent from the first request mask through
// every tool round to the final response restore.
func EnsureGuardrailsSensitiveMaskState(c *gin.Context) *pii.Mapping {
	if c == nil {
		return nil
	}
	if existing, ok := c.Get(constant.CtxKeySensitiveMaskState); ok {
		if mapping, ok := existing.(*pii.Mapping); ok && mapping != nil {
			return mapping
		}
	}
	mapping := pii.NewMapping()
	c.Set(constant.CtxKeySensitiveMaskState, mapping)
	return mapping
}

// ----------------------------------------------------------------------
// Shared Input Construction
// ----------------------------------------------------------------------

// BuildGuardrailsBaseInput creates the shared evaluation envelope; adapters can then
// add request/response-specific content without rebuilding metadata each time.
func BuildGuardrailsBaseInput(c *gin.Context, actualModel string, provider *typ.Provider, direction guardrailscore.Direction, messages []guardrailscore.Message) guardrailscore.Input {
	_, _, _, requestModel, scenario, _, _ := GetTrackingContext(c)
	providerName := ""
	if provider != nil {
		providerName = provider.Name
	}
	return guardrailscore.Input{
		Scenario:  scenario,
		Model:     actualModel,
		Direction: direction,
		Content: guardrailscore.Content{
			Messages: messages,
		},
		Metadata: map[string]interface{}{
			"provider":      providerName,
			"request_model": requestModel,
		},
		Runtime: guardrailscore.InputRuntime{
			Context: c,
		},
	}
}

// ----------------------------------------------------------------------
// Request Guardrails
// ----------------------------------------------------------------------

// ApplyGuardrailsToAnthropicV1Request is the merged request-side entry for
// Anthropic v1 requests. It runs request tool_result filtering first and then
// request credential masking on the latest raw request state.
func ApplyGuardrailsToAnthropicV1Request(c *gin.Context, runtime *guardrails.Guardrails, req *anthropic.MessageNewParams, actualModel string, provider *typ.Provider) {
	if req == nil {
		return
	}

	input := BuildGuardrailsBaseInput(c, actualModel, provider, guardrailscore.DirectionRequest, nil)
	input.State.SensitiveMask = EnsureGuardrailsSensitiveMaskState(c)
	input.Payload.Protocol = "anthropic_v1"
	input.Payload.Request = req

	err := guardrailspipeline.ProcessAnthropicV1Request(
		c.Request.Context(),
		runtime,
		input,
	)
	if err != nil {
		return
	}
}

// ApplyGuardrailsToAnthropicV1BetaRequest is the merged request-side entry for
// Anthropic beta requests. It runs request tool_result filtering first and then
// request credential masking on the latest raw request state.
func ApplyGuardrailsToAnthropicV1BetaRequest(c *gin.Context, runtime *guardrails.Guardrails, req *anthropic.BetaMessageNewParams, actualModel string, provider *typ.Provider) {
	if req == nil {
		return
	}

	input := BuildGuardrailsBaseInput(c, actualModel, provider, guardrailscore.DirectionRequest, nil)
	input.State.SensitiveMask = EnsureGuardrailsSensitiveMaskState(c)
	input.Payload.Protocol = "anthropic_beta"
	input.Payload.Request = req

	err := guardrailspipeline.ProcessAnthropicBetaRequest(
		c.Request.Context(),
		runtime,
		input,
	)
	if err != nil {
		return
	}
}
