package protocol

import (
	"context"
	"strings"
	"sync"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/gin-gonic/gin"
	"github.com/openai/openai-go/v4"
	"github.com/openai/openai-go/v4/responses"

	"github.com/tingly-dev/tingly-box/internal/protocol/thinking"
)

// This file is the protocol-side half of the output-token-limit diagnostics
// (#2915): the per-request collector that records how the output-token budget
// was negotiated and how the upstream terminated, plus the small extractors the
// server and response stages feed it from. It records identifiers, budgets,
// enums and token counts only — never request or response content.
//
// The collector is created per gateway attempt by the server
// (protocolserver.beginOutputTokenDiagnostics) and attached to both the gin
// context and the request context; the response stages (stream/nonstream
// converters, upstream endpoints, client writers) fill in the termination
// reasons through the Record* helpers. The server logs one structured entry
// for token-limit terminations when usage is tracked.

// ctxKeyOutputTokenDiagnostics is the gin context key holding the request's
// *OutputTokenDiagnostics.
const ctxKeyOutputTokenDiagnostics = "tingly.output_token_diagnostics"

type outputTokenDiagnosticsCtxKey struct{}

// OutputTokenDiagnostics collects the structured facts of one gateway attempt's
// output-token budget and termination. It is safe for concurrent use.
type OutputTokenDiagnostics struct {
	mu sync.Mutex

	requestID                 string
	provider                  string
	model                     string
	clientBudget              *int64
	gatewayCap                int
	upstreamBudget            *int64
	reasoningEffort           string
	upstreamTerminationReason string
	translatedStopReason      string
	logged                    bool
}

// NewOutputTokenDiagnostics creates an empty collector correlated by requestID.
func NewOutputTokenDiagnostics(requestID string) *OutputTokenDiagnostics {
	return &OutputTokenDiagnostics{requestID: requestID}
}

// SetTarget records which provider/model the attempt is sent to.
func (d *OutputTokenDiagnostics) SetTarget(provider, model string) {
	if d == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.provider = provider
	d.model = model
}

// SetRequest records the client's requested output budget (nil when the client
// omitted it) and the effective gateway cap (0 when the gateway imposes none).
func (d *OutputTokenDiagnostics) SetRequest(clientBudget *int64, gatewayCap int) {
	if d == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.clientBudget = cloneBudget(clientBudget)
	d.gatewayCap = gatewayCap
}

// SetUpstreamRequest records the output budget and reasoning effort carried by
// the final upstream-bound request. upstreamBudget is nil when the request
// omitted the output-token field.
func (d *OutputTokenDiagnostics) SetUpstreamRequest(upstreamBudget *int64, reasoningEffort string) {
	if d == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.upstreamBudget = cloneBudget(upstreamBudget)
	d.reasoningEffort = strings.TrimSpace(reasoningEffort)
}

// SetUpstreamTerminationReason records the termination reason the upstream
// provider reported, in the provider's own vocabulary ("length",
// "max_tokens", "max_output_tokens", "MAX_TOKENS", ...).
func (d *OutputTokenDiagnostics) SetUpstreamTerminationReason(reason string) {
	if d == nil {
		return
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.upstreamTerminationReason = reason
}

// SetTranslatedStopReason records the stop/termination reason delivered to the
// client, in the client's protocol vocabulary.
func (d *OutputTokenDiagnostics) SetTranslatedStopReason(reason string) {
	if d == nil {
		return
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.translatedStopReason = reason
}

// OutputTokenDiagnosticSnapshot is an immutable copy of the collected facts.
type OutputTokenDiagnosticSnapshot struct {
	RequestID                 string
	Provider                  string
	Model                     string
	ClientBudget              *int64
	GatewayCap                int
	UpstreamBudget            *int64
	ReasoningEffort           string
	UpstreamTerminationReason string
	TranslatedStopReason      string
}

// Snapshot returns a copy of the collected facts.
func (d *OutputTokenDiagnostics) Snapshot() OutputTokenDiagnosticSnapshot {
	if d == nil {
		return OutputTokenDiagnosticSnapshot{}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.snapshotLocked()
}

func (d *OutputTokenDiagnostics) snapshotLocked() OutputTokenDiagnosticSnapshot {
	return OutputTokenDiagnosticSnapshot{
		RequestID:                 d.requestID,
		Provider:                  d.provider,
		Model:                     d.model,
		ClientBudget:              cloneBudget(d.clientBudget),
		GatewayCap:                d.gatewayCap,
		UpstreamBudget:            cloneBudget(d.upstreamBudget),
		ReasoningEffort:           d.reasoningEffort,
		UpstreamTerminationReason: d.upstreamTerminationReason,
		TranslatedStopReason:      d.translatedStopReason,
	}
}

// TokenLimitSnapshot returns the snapshot and true when a token-limit
// termination was recorded and this collector has not been logged yet. The
// first true return claims the one log entry for the request.
func (d *OutputTokenDiagnostics) TokenLimitSnapshot() (OutputTokenDiagnosticSnapshot, bool) {
	if d == nil {
		return OutputTokenDiagnosticSnapshot{}, false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	snapshot := d.snapshotLocked()
	if d.logged || !snapshot.TokenLimitTermination() {
		return snapshot, false
	}
	d.logged = true
	return snapshot, true
}

// TokenLimitTermination reports whether either observed termination reason
// denotes an output-token limit stop.
func (s OutputTokenDiagnosticSnapshot) TokenLimitTermination() bool {
	return IsTokenLimitTerminationReason(s.UpstreamTerminationReason) ||
		IsTokenLimitTerminationReason(s.TranslatedStopReason)
}

// IsTokenLimitTerminationReason reports whether reason, in any gateway
// protocol's vocabulary, denotes an output-token-limit termination.
func IsTokenLimitTerminationReason(reason string) bool {
	switch strings.ToLower(strings.TrimSpace(reason)) {
	case "max_tokens", "length", "max_output_tokens":
		return true
	default:
		return false
	}
}

// Derived diagnoses attached to the diagnostic log entry. They classify the
// logged facts so an operator can tell actual exhaustion from gateway clamping,
// an unsupported/omitted parameter, or a misleading upstream termination.
const (
	DiagnosisActualExhaustion     = "actual_exhaustion"
	DiagnosisGatewayClamped       = "gateway_clamped"
	DiagnosisGatewayOverride      = "gateway_override"
	DiagnosisGatewayBudgetFill    = "gateway_budget_fill"
	DiagnosisUnsupportedParameter = "unsupported_parameter"
	DiagnosisBudgetOmitted        = "budget_omitted"
	DiagnosisUpstreamMisleading   = "upstream_misleading"
)

// Diagnosis classifies the token-limit termination from the collected facts.
// usageReported says whether the upstream reported token usage and
// outputTokens is the reported output-token count.
func (s OutputTokenDiagnosticSnapshot) Diagnosis(usageReported bool, outputTokens int) string {
	if usageReported && outputTokens == 0 {
		// A token-limit stop with zero output tokens is an upstream anomaly
		// (e.g. an empty Responses incompletion), not real truncation.
		return DiagnosisUpstreamMisleading
	}
	if s.UpstreamBudget == nil {
		if s.ClientBudget != nil {
			// The client asked for a budget but the upstream-bound request
			// carried none: the parameter did not survive conversion.
			return DiagnosisUnsupportedParameter
		}
		return DiagnosisBudgetOmitted
	}
	if s.ClientBudget == nil {
		return DiagnosisGatewayBudgetFill
	}
	switch {
	case *s.UpstreamBudget < *s.ClientBudget:
		return DiagnosisGatewayClamped
	case *s.UpstreamBudget > *s.ClientBudget:
		return DiagnosisGatewayOverride
	default:
		return DiagnosisActualExhaustion
	}
}

// OutputBudgetOfRequest returns the output-token budget carried by a request in
// any gateway protocol, or nil when the request omits it.
func OutputBudgetOfRequest(req any) *int64 {
	switch r := req.(type) {
	case *anthropic.MessageNewParams:
		if r != nil {
			return positiveBudget(r.MaxTokens)
		}
	case anthropic.MessageNewParams:
		return positiveBudget(r.MaxTokens)
	case *anthropic.BetaMessageNewParams:
		if r != nil {
			return positiveBudget(r.MaxTokens)
		}
	case anthropic.BetaMessageNewParams:
		return positiveBudget(r.MaxTokens)
	case *openai.ChatCompletionNewParams:
		if r != nil {
			return chatOutputBudget(r)
		}
	case openai.ChatCompletionNewParams:
		return chatOutputBudget(&r)
	case *responses.ResponseNewParams:
		if r != nil && r.MaxOutputTokens.Valid() {
			return positiveBudget(r.MaxOutputTokens.Value)
		}
	case responses.ResponseNewParams:
		if r.MaxOutputTokens.Valid() {
			return positiveBudget(r.MaxOutputTokens.Value)
		}
	case *GoogleRequest:
		if r != nil && r.Config != nil {
			return positiveBudget(int64(r.Config.MaxOutputTokens))
		}
	case GoogleRequest:
		if r.Config != nil {
			return positiveBudget(int64(r.Config.MaxOutputTokens))
		}
	}
	return nil
}

func chatOutputBudget(r *openai.ChatCompletionNewParams) *int64 {
	if r.MaxCompletionTokens.Valid() {
		if budget := positiveBudget(r.MaxCompletionTokens.Value); budget != nil {
			return budget
		}
	}
	if r.MaxTokens.Valid() {
		return positiveBudget(r.MaxTokens.Value)
	}
	return nil
}

func positiveBudget(value int64) *int64 {
	if value <= 0 {
		return nil
	}
	budget := value
	return &budget
}

func cloneBudget(value *int64) *int64 {
	if value == nil {
		return nil
	}
	budget := *value
	return &budget
}

// ReasoningEffortOfRequest returns the reasoning effort a request carries, in
// the canonical ladder vocabulary (low/medium/high/...), or "" when unset.
// Anthropic requests express it as output_config.effort or a thinking budget,
// folded onto the same ladder so cross-protocol requests compare.
func ReasoningEffortOfRequest(req any) string {
	switch r := req.(type) {
	case *anthropic.MessageNewParams:
		if r != nil {
			return anthropicMessageReasoningEffort(r.Thinking, string(r.OutputConfig.Effort))
		}
	case anthropic.MessageNewParams:
		return anthropicMessageReasoningEffort(r.Thinking, string(r.OutputConfig.Effort))
	case *anthropic.BetaMessageNewParams:
		if r != nil {
			return anthropicBetaReasoningEffort(r.Thinking, string(r.OutputConfig.Effort))
		}
	case anthropic.BetaMessageNewParams:
		return anthropicBetaReasoningEffort(r.Thinking, string(r.OutputConfig.Effort))
	case *openai.ChatCompletionNewParams:
		if r != nil {
			return strings.TrimSpace(string(r.ReasoningEffort))
		}
	case openai.ChatCompletionNewParams:
		return strings.TrimSpace(string(r.ReasoningEffort))
	case *responses.ResponseNewParams:
		if r != nil {
			return strings.TrimSpace(string(r.Reasoning.Effort))
		}
	case responses.ResponseNewParams:
		return strings.TrimSpace(string(r.Reasoning.Effort))
	case *GoogleRequest:
		if r != nil && r.Config != nil {
			return googleReasoningEffort(r)
		}
	case GoogleRequest:
		if r.Config != nil {
			return googleReasoningEffort(&r)
		}
	}
	return ""
}

func anthropicMessageReasoningEffort(thinkingCfg anthropic.ThinkingConfigParamUnion, effort string) string {
	if effort != "" {
		return effort
	}
	switch {
	case thinkingCfg.OfEnabled != nil:
		if thinkingCfg.OfEnabled.BudgetTokens > 0 {
			return thinking.EffortFromBudget(thinkingCfg.OfEnabled.BudgetTokens)
		}
		return "enabled"
	case thinkingCfg.OfAdaptive != nil:
		return "adaptive"
	case thinkingCfg.OfDisabled != nil:
		return "disabled"
	}
	return ""
}

func anthropicBetaReasoningEffort(thinkingCfg anthropic.BetaThinkingConfigParamUnion, effort string) string {
	if effort != "" {
		return effort
	}
	switch {
	case thinkingCfg.OfEnabled != nil:
		if thinkingCfg.OfEnabled.BudgetTokens > 0 {
			return thinking.EffortFromBudget(thinkingCfg.OfEnabled.BudgetTokens)
		}
		return "enabled"
	case thinkingCfg.OfAdaptive != nil:
		return "adaptive"
	case thinkingCfg.OfDisabled != nil:
		return "disabled"
	}
	return ""
}

func googleReasoningEffort(r *GoogleRequest) string {
	tc := r.Config.ThinkingConfig
	if tc == nil {
		return ""
	}
	if tc.ThinkingLevel != "" {
		return string(tc.ThinkingLevel)
	}
	if tc.ThinkingBudget != nil {
		return thinking.EffortFromBudget(int64(*tc.ThinkingBudget))
	}
	if tc.IncludeThoughts {
		return "enabled"
	}
	return ""
}

// ResponsesTerminationReason folds a Responses API terminal status into one
// termination reason: the incomplete_details.reason when present (e.g.
// "max_output_tokens"), else the status ("completed", "failed", ...).
func ResponsesTerminationReason(incompleteReason, status string) string {
	if r := strings.TrimSpace(incompleteReason); r != "" {
		return r
	}
	return strings.TrimSpace(status)
}

// SetOutputTokenDiagnostics attaches d to the gin context and to the request's
// Go context, so response stages holding either can record into it.
func SetOutputTokenDiagnostics(c *gin.Context, d *OutputTokenDiagnostics) {
	if c == nil || d == nil {
		return
	}
	c.Set(ctxKeyOutputTokenDiagnostics, d)
	if c.Request != nil {
		c.Request = c.Request.WithContext(WithOutputTokenDiagnostics(c.Request.Context(), d))
	}
}

// OutputTokenDiagnosticsFromGin returns the collector attached to c, or nil.
func OutputTokenDiagnosticsFromGin(c *gin.Context) *OutputTokenDiagnostics {
	if c == nil {
		return nil
	}
	if v, ok := c.Get(ctxKeyOutputTokenDiagnostics); ok {
		if d, ok := v.(*OutputTokenDiagnostics); ok {
			return d
		}
	}
	return nil
}

// WithOutputTokenDiagnostics returns ctx carrying d.
func WithOutputTokenDiagnostics(ctx context.Context, d *OutputTokenDiagnostics) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, outputTokenDiagnosticsCtxKey{}, d)
}

// OutputTokenDiagnosticsFromContext returns the collector carried by ctx, or nil.
func OutputTokenDiagnosticsFromContext(ctx context.Context) *OutputTokenDiagnostics {
	if ctx == nil {
		return nil
	}
	if d, ok := ctx.Value(outputTokenDiagnosticsCtxKey{}).(*OutputTokenDiagnostics); ok {
		return d
	}
	return nil
}

// RecordUpstreamTermination records the upstream provider's termination reason
// into the collector carried by ctx (no-op when none is attached).
func RecordUpstreamTermination(ctx context.Context, reason string) {
	if d := OutputTokenDiagnosticsFromContext(ctx); d != nil {
		d.SetUpstreamTerminationReason(reason)
	}
}

// RecordUpstreamTerminationFromGin records the upstream provider's termination
// reason into the collector attached to c.
func RecordUpstreamTerminationFromGin(c *gin.Context, reason string) {
	if d := OutputTokenDiagnosticsFromGin(c); d != nil {
		d.SetUpstreamTerminationReason(reason)
		return
	}
	if c != nil && c.Request != nil {
		RecordUpstreamTermination(c.Request.Context(), reason)
	}
}

// RecordTranslatedStopReason records the client-visible stop/termination reason
// into the collector attached to c (no-op when none is attached).
func RecordTranslatedStopReason(c *gin.Context, reason string) {
	if d := OutputTokenDiagnosticsFromGin(c); d != nil {
		d.SetTranslatedStopReason(reason)
	}
}
