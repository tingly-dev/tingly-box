package protocolserver

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/internal/autoclassify"
	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/loadbalance"
	"github.com/tingly-dev/tingly-box/internal/obs"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// HandleAnthropicMessages handles Anthropic v1 messages API requests
// This is the entry point that delegates to the appropriate implementation (v1 or beta)
func (ph *ProtocolHandler) HandleAnthropicMessages(c *gin.Context) {
	scenario := c.Param("scenario")
	scenarioType := typ.RuleScenario(scenario)

	// Check if beta parameter is set to true
	beta := c.Query("beta") == "true"
	logrus.Debugf("scenario: %s beta: %v", scenario, beta)

	// Validate scenario
	if !IsValidRuleScenario(scenarioType) {
		c.AbortWithStatusJSON(http.StatusBadRequest, ErrorResponse{
			Error: ErrorDetail{
				Message: fmt.Sprintf("invalid scenario: %s", scenario),
				Type:    "invalid_request_error",
			},
		})
		return
	}

	//if !typ.ScenarioSupportsTransport(scenarioType, typ.TransportAnthropic) {
	//	c.JSON(http.StatusBadRequest, ErrorResponse{
	//		Error: ErrorDetail{
	//			Message: fmt.Sprintf("scenario %s does not support Anthropic messages", scenario),
	//			Type:    "invalid_request_error",
	//		},
	//	})
	//	return
	//}

	// Read the raw request body first for debugging purposes
	bodyBytes, err := c.GetRawData()
	if err != nil {
		c.AbortWithStatusJSON(http.StatusInternalServerError, ErrorResponse{
			Error: ErrorDetail{
				Message: err.Error(),
			},
		})
		return
	}

	// Claude Code's local auto-mode classifier calls need a reply that holds
	// only the <severity>/<category> tags; third-party models add text.
	if st := autoclassify.Detect(bodyBytes); st != autoclassify.NotClassifier {
		defer autoclassify.Wrap(c, st)()
	} else if ph.deps.Config != nil && ph.deps.Config.GetScenarioFlag(scenarioType, autoclassify.FlagKey) {
		// Opt-in (off by default): answer Claude Code's server-side review.
		if cc, ok := autoclassify.HasSafeguards(bodyBytes); ok {
			defer autoclassify.WrapSafeguards(c, ph.safeguardJudge(), cc)()
		}
	}

	// Determine provider & requestModel
	var (
		provider        *typ.Provider
		selectedService *loadbalance.Service
		rule            *typ.Rule
	)
	var requestModel string
	var reqParams interface{} // For smart routing context extraction

	var betaMessages = &protocol.AnthropicBetaMessagesRequest{}
	var messages = &protocol.AnthropicMessagesRequest{}
	if beta {
		if err := json.Unmarshal(bodyBytes, betaMessages); err != nil {
			logrus.WithError(err).Errorf("Anthropic beta decode error")
			c.AbortWithStatusJSON(http.StatusBadRequest, ErrorResponse{
				Error: ErrorDetail{
					Message: fmt.Sprintf("Message decode error: %s", err.Error()),
					Type:    "invalid_request_error",
				},
			})
			return
		}
		requestModel = string(betaMessages.Model)
		reqParams = betaMessages.BetaMessageNewParams
		stashClaudeCodeBodyExtras(c, bodyBytes)

	} else {
		if err := json.Unmarshal(bodyBytes, messages); err != nil {
			logrus.WithError(err).Errorf("Anthropic decode error")
			c.AbortWithStatusJSON(http.StatusBadRequest, ErrorResponse{
				Error: ErrorDetail{
					Message: fmt.Sprintf("Message decode error: %s", err.Error()),
					Type:    "invalid_request_error",
				},
			})
			return
		}

		requestModel = string(messages.Model)
		reqParams = messages.MessageNewParams
	}

	// Check if this is the request requestModel name first
	rule, err = ph.determineRuleWithScenario(c, scenarioType, requestModel)
	if err != nil {
		c.AbortWithStatusJSON(http.StatusBadRequest, ErrorResponse{
			Error: ErrorDetail{
				Message: err.Error(),
				Type:    "invalid_request_error",
			},
		})
		return
	}
	if rule == nil {
		c.AbortWithStatusJSON(http.StatusBadRequest, ErrorResponse{
			Error: ErrorDetail{
				Message: "no such rule",
				Type:    "invalid_request_error",
			},
		})
		return
	}

	ph.applyVisionProxy(c, scenarioType, rule, reqParams)

	// Select service using routing pipeline
	provider, selectedService, err = ph.selectService(c, scenarioType, rule, reqParams)
	if err != nil {
		logrus.WithError(err).Errorf("Select service error")
		writeSelectionError(c, err)
		c.Abort()
		return
	}

	if provider.Timeout <= 0 {
		provider.Timeout = constant.DefaultRequestTimeout
	}

	actualModel := selectedService.Model

	// Delegate to the appropriate implementation based on beta parameter
	if beta {
		ph.AnthropicMessagesV1Beta(c, betaMessages, actualModel, requestModel, rule, provider)

	} else {
		ph.AnthropicMessagesV1(c, messages, actualModel, requestModel, rule, provider)
	}
}

// AnthropicMessagesV1 implements standard v1 messages API.
//
// It runs the provider-independent prologue once, then drives the failover loop
// whose per-attempt callback re-runs the whole provider-dependent pipeline
// (plan → guardrails → transform → dispatch) against
// the candidate selected for that attempt. Because the transform is re-run per
// attempt, failover can rotate across heterogeneous API styles.
func (ph *ProtocolHandler) AnthropicMessagesV1(c *gin.Context, req *protocol.AnthropicMessagesRequest, requestModel string, responseModel string, rule *typ.Rule, provider *typ.Provider) {
	// ── One-time prologue (provider-independent) ──

	// Auto-detect context-1m from incoming beta header for Claude Code/Desktop/Codex.
	// (Mutates the shared rule only, so it must run before any attempt.)
	applyContextOneM(c, rule)

	scenarioType := rule.GetScenario()
	isStreaming := req.Stream
	scenarioConfig := ph.deps.Config.GetScenarioConfig(scenarioType)

	// Inject session ID into request context so all downstream code can access it
	sessionID := resolveSessionID(c, req.MessageNewParams)
	c.Request = c.Request.WithContext(typ.WithSessionID(c.Request.Context(), sessionID))

	// Set tracking context with all metadata. Provider/model are refreshed per
	// attempt by the failover loop (UpdateTrackingForFailover).
	SetTrackingContext(c, rule, provider, requestModel, responseModel, isStreaming)

	// Get or create the recorder for dual-stage recording. The body is the
	// pristine request as received (post-vision-proxy, pre-pre-chain); the
	// winning attempt's provider/model is re-bound per attempt via SetActiveService.
	// Enablement is the effective capture-point selection: the rule's recording
	// flag overrides the scenario-level recording_v2 default.
	if recMode := typ.EffectiveRecording(rule, scenarioConfig); recMode.Enabled() {
		bs, err := req.MarshalJSON()
		if err != nil {
			bs = []byte("{}")
		}
		ph.EnsureProtocolRecorder(c, string(scenarioType), provider, requestModel, obs.RecordMode(recMode), bs)
	}

	// Snapshot a pristine template only when failover is possible; the single
	// service case reuses the original request with no clone overhead.
	multi := len(rule.GetActiveServices()) > 1
	var template []byte
	if multi {
		bs, err := req.MarshalJSON()
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": gin.H{"message": err.Error(), "type": "api_error"}})
			return
		}
		template = bs
	}

	// ── Per-attempt pipeline (provider-dependent) ──
	ph.DispatchWithPriorityFailover(c, rule, provider, requestModel,
		func(p *typ.Provider, retryModel string) {
			areq := req
			if multi {
				cloned, err := CloneAnthropicV1Request(template)
				if err != nil {
					ph.FailAttemptSetup(c, err)
					return
				}
				areq = cloned
			}
			ph.runAnthropicV1Attempt(c, areq, responseModel, p, retryModel, rule, isStreaming, scenarioType, scenarioConfig)
		})
}

// runAnthropicV1Attempt executes the provider-dependent half of an Anthropic v1
// request for one failover attempt: plan the attempt (dual endpoint, target,
// rule flags, output limits), run request guardrails, transform, and
// dispatch. Setup failures route through failAttemptSetup so the orchestrator
// can advance to the next candidate.
func (ph *ProtocolHandler) runAnthropicV1Attempt(c *gin.Context, req *protocol.AnthropicMessagesRequest, responseModel string, provider *typ.Provider, requestModel string, rule *typ.Rule, isStreaming bool, scenarioType typ.RuleScenario, scenarioConfig *typ.ScenarioConfig) {
	plan, err := ph.planAttempt(c, rule, provider, requestModel, protocol.TypeAnthropicV1, scenarioType, scenarioConfig)
	if err != nil {
		ph.FailAttemptSetup(c, err)
		return
	}
	req.Model = anthropic.Model(requestModel)

	scenario := GetTrackingContextScenario(c)
	if ph.guardrailsEnabledForScenario(scenario) {
		ApplyGuardrailsToAnthropicV1Request(c, ph.currentGuardrailsRuntime(), req.MessageNewParams, requestModel, plan.Provider)
	}

	reqCtx, err := ph.TransformAnthropicV1(c, req, plan, isStreaming, scenarioType)
	if err != nil {
		ph.FailAttemptSetup(c, err)
		return
	}
	defer reqCtx.Release()

	if plan.servedByStage() {
		ph.serveAnthropicOnOpenAI(c, plan, reqCtx, rule, responseModel, isStreaming)
		return
	}

	reqCtx.RequestModel = requestModel
	reqCtx.ResponseModel = responseModel

	ph.DispatchChainResult(c, reqCtx, rule, plan.Provider, isStreaming)
}

// AnthropicMessagesV1Beta implements beta messages API.
//
// Like AnthropicMessagesV1, the provider-independent prologue runs once and the
// per-attempt callback re-runs the provider-dependent pipeline so failover can
// rotate across heterogeneous API styles.
func (ph *ProtocolHandler) AnthropicMessagesV1Beta(c *gin.Context, req *protocol.AnthropicBetaMessagesRequest, requestModel string, responseModel string, rule *typ.Rule, provider *typ.Provider) {
	// ── One-time prologue (provider-independent) ──

	// Auto-detect context-1m from incoming beta header for Claude Code/Desktop/Codex.
	// (Mutates the shared rule only, so it must run before any attempt.)
	applyContextOneM(c, rule)

	scenarioType := rule.GetScenario()
	isStreaming := req.Stream
	scenarioConfig := ph.deps.Config.GetScenarioConfig(scenarioType)

	// Inject session ID into request context so all downstream code can access it
	sessionID := resolveSessionID(c, req.BetaMessageNewParams)
	c.Request = c.Request.WithContext(typ.WithSessionID(c.Request.Context(), sessionID))

	// Set tracking context with all metadata. Provider/model are refreshed per
	// attempt by the failover loop (UpdateTrackingForFailover).
	SetTrackingContext(c, rule, provider, requestModel, responseModel, isStreaming)

	// Get or create the recorder for dual-stage recording (pristine request
	// body). Enablement is the effective capture-point selection: the rule's
	// recording flag overrides the scenario-level recording_v2 default.
	if recMode := typ.EffectiveRecording(rule, scenarioConfig); recMode.Enabled() {
		bs, err := req.MarshalJSON()
		if err != nil {
			bs = []byte("{}")
		}
		ph.EnsureProtocolRecorder(c, string(scenarioType), provider, requestModel, obs.RecordMode(recMode), bs)
	}

	// Snapshot a pristine template only when failover is possible.
	multi := len(rule.GetActiveServices()) > 1
	var template []byte
	if multi {
		bs, err := req.MarshalJSON()
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": gin.H{"message": err.Error(), "type": "api_error"}})
			return
		}
		template = bs
	}

	// ── Per-attempt pipeline (provider-dependent) ──
	ph.DispatchWithPriorityFailover(c, rule, provider, requestModel,
		func(p *typ.Provider, retryModel string) {
			areq := req
			if multi {
				cloned, err := CloneAnthropicBetaRequest(template)
				if err != nil {
					ph.FailAttemptSetup(c, err)
					return
				}
				areq = cloned
			}
			ph.runAnthropicBetaAttempt(c, areq, responseModel, p, retryModel, rule, isStreaming, scenarioType, scenarioConfig)
		})
}

// runAnthropicBetaAttempt executes the provider-dependent half of an Anthropic
// beta request for one failover attempt. See runAnthropicV1Attempt.
func (ph *ProtocolHandler) runAnthropicBetaAttempt(c *gin.Context, req *protocol.AnthropicBetaMessagesRequest, responseModel string, provider *typ.Provider, requestModel string, rule *typ.Rule, isStreaming bool, scenarioType typ.RuleScenario, scenarioConfig *typ.ScenarioConfig) {
	plan, err := ph.planAttempt(c, rule, provider, requestModel, protocol.TypeAnthropicBeta, scenarioType, scenarioConfig)
	if err != nil {
		ph.FailAttemptSetup(c, err)
		return
	}
	req.Model = anthropic.Model(requestModel)

	// request guardrails
	scenario := GetTrackingContextScenario(c)
	if ph.guardrailsEnabledForScenario(scenario) {
		ApplyGuardrailsToAnthropicV1BetaRequest(c, ph.currentGuardrailsRuntime(), req.BetaMessageNewParams, requestModel, plan.Provider)
	}

	reqCtx, err := ph.TransformAnthropicBeta(c, req, plan, isStreaming, scenarioType)
	if err != nil {
		ph.FailAttemptSetup(c, err)
		return
	}
	defer reqCtx.Release()

	if plan.servedByStage() {
		ph.serveAnthropicOnOpenAI(c, plan, reqCtx, rule, responseModel, isStreaming)
		return
	}

	reqCtx.RequestModel = requestModel
	reqCtx.ResponseModel = responseModel

	ph.DispatchChainResult(c, reqCtx, rule, plan.Provider, isStreaming)
}

// safeguardJudge is the judge behind the opt-in `safeguard_results` injection.
// No judge model is wired yet, so every tool_use gets "unavailable" and Claude
// Code asks the person or denies; it never reads as an allow.
func (ph *ProtocolHandler) safeguardJudge() autoclassify.Judge {
	return autoclassify.UnavailableJudge{}
}
