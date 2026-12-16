package protocolserver

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/internal/client"
	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/protocol/stream"
	"github.com/tingly-dev/tingly-box/internal/protocol/token"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// AnthropicCountTokens handles Anthropic v1 count_tokens endpoint
// This is the entry point that delegates to the appropriate implementation (v1 or beta)
func (ph *ProtocolHandler) AnthropicCountTokens(c *gin.Context) {
	scenario := c.Param("scenario")
	scenarioType := typ.RuleScenario(scenario)

	// Check if beta parameter is set to true
	beta := c.Query("beta") == "true"
	logrus.Debugf("scenario: %s beta: %v", c.Query("scenario"), beta)

	// Read the raw request body first for debugging purposes
	bodyBytes, err := c.GetRawData()
	if err != nil {
		logrus.Debugf("Failed to read request body: %v", err)
		writeErrorResponse(c, http.StatusInternalServerError, ErrorResponse{
			Error: ErrorDetail{
				Message: err.Error(),
			},
		})
		return
	}

	var requestModel string

	// always use beta for token count
	var params anthropic.BetaMessageCountTokensParams
	if err := json.Unmarshal(bodyBytes, &params); err != nil {
		writeErrorResponse(c, http.StatusBadRequest, ErrorResponse{
			Error: ErrorDetail{
				Message: fmt.Sprintf("Message error: %s", err.Error()),
				Type:    "invalid_request_error",
			},
		})
		logrus.WithError(err).Errorf("Anthropic beta decode error")
		c.Abort()
		return
	}

	requestModel = params.Model
	if requestModel == "" {
		writeErrorResponse(c, http.StatusBadRequest, ErrorResponse{
			Error: ErrorDetail{
				Message: "Model is required",
				Type:    "invalid_request_error",
			},
		})
		return
	}

	// Check if this is the request requestModel name first
	rule, err := ph.determineRuleWithScenario(c, scenarioType, requestModel)
	if err != nil {
		writeErrorResponse(c, http.StatusBadRequest, ErrorResponse{
			Error: ErrorDetail{
				Message: err.Error(),
				Type:    "invalid_request_error",
			},
		})
		return
	}

	// count_tokens is a cheap helper call clients fire constantly; it must not
	// eat the caller's person/team request or concurrency budget.
	c.Set(constant.CtxKeyLimitActorDone, true)
	provider, selectedService, err := ph.selectService(c, scenarioType, rule, nil)
	if err != nil {
		writeSelectionError(c, err)
		return
	}

	// Resolve flags so a native claude_code_version profile covers
	// count_tokens too (anthropicCountTokens picks the context).
	var scenarioConfig *typ.ScenarioConfig
	if ph.deps.Config != nil {
		scenarioConfig = ph.deps.Config.GetScenarioConfig(scenarioType)
	}
	ResolveRuleFlagsWithScenario(c, rule, scenarioType, scenarioConfig, protocol.TypeAnthropicBeta, protocol.TypeAnthropicBeta, provider)

	useModel := selectedService.Model
	params.Model = useModel
	ph.anthropicCountTokens(c, provider, useModel, params)
}

// anthropicCountTokens unified token counting implementation
func (ph *ProtocolHandler) anthropicCountTokens(c *gin.Context, provider *typ.Provider, model string, req anthropic.BetaMessageCountTokensParams) {
	// Resolve dual endpoint: when the provider has an Anthropic-compatible
	// dual URL configured, route there natively to avoid a transform.
	provider = provider.ResolveStyle(protocol.APIStyleAnthropic)
	c.Set(ContextKeyProvider, provider)
	c.Set(ContextKeyModel, model)

	apiStyle := provider.APIStyle
	// The legacy path keeps its historical flagless context; a native Claude
	// Code profile needs the resolved flags on the client context.
	base := context.Background()
	if c.Request != nil && typ.ClaudeCodeVersionEnabled(typ.GetRuleFlags(c.Request.Context()).ClaudeCodeVersion) {
		base = c.Request.Context()
	}
	timeout := time.Duration(provider.Timeout) * time.Second
	if provider.Timeout <= 0 {
		// Providers stored without a timeout (e.g. ones added through the CLI)
		// carry 0; a zero context deadline would fail every count_tokens call.
		timeout = time.Duration(constant.DefaultRequestTimeout) * time.Second
	}
	ctx, cancel := context.WithTimeout(base, timeout)
	defer cancel()

	switch apiStyle {
	default:
		writeErrorResponse(c, http.StatusBadRequest, ErrorResponse{
			Error: ErrorDetail{
				Message: fmt.Sprintf("Unsupported API style: %s %s", provider.Name, apiStyle),
				Type:    "invalid_request_error",
			},
		})
		return
	case protocol.APIStyleAnthropic:
		// Backends without a count_tokens endpoint (Bedrock) get the local
		// estimate, same as the openai/google styles.
		if !client.SupportsAnthropicCountTokens(provider) {
			ph.anthropicCountTokensViaTiktoken(c, req)
			return
		}
		wrapper := ph.deps.ClientPool.GetAnthropicClient(base, provider, model)
		if wrapper == nil {
			// Client construction failed (e.g. a malformed stored credential);
			// fall back to local estimation rather than panicking.
			ph.anthropicCountTokensViaTiktoken(c, req)
			return
		}
		ph.anthropicCountTokensViaAPI(c, ctx, wrapper, req)
	case protocol.APIStyleOpenAI, protocol.APIStyleGoogle:
		ph.anthropicCountTokensViaTiktoken(c, req)
	}
}

func (ph *ProtocolHandler) anthropicCountTokensViaAPI(c *gin.Context, ctx context.Context, wrapper client.AnthropicClientInterface, req anthropic.BetaMessageCountTokensParams) {
	message, err := wrapper.BetaMessagesCountTokens(ctx, &req)
	if err != nil {
		stream.SendInvalidRequestBodyError(c, err)
		return
	}
	c.JSON(http.StatusOK, message)
}

func (ph *ProtocolHandler) anthropicCountTokensViaTiktoken(c *gin.Context, req anthropic.BetaMessageCountTokensParams) {
	count, err := token.CountBetaTokensViaTiktoken(&req)
	if err != nil {
		stream.SendInvalidRequestBodyError(c, err)
		return
	}
	c.JSON(http.StatusOK, anthropic.MessageTokensCount{
		InputTokens: int64(count),
	})
}
