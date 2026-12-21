package protocolserver

import (
	"fmt"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"

	"github.com/tingly-dev/tingly-box/ai"
	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/protocol/transform"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// attemptPlan is what one failover attempt resolves from its candidate before
// the request is touched: where the request goes and which rule-driven steps
// run on it. It is phase ① of .design/protocol-stage-pipeline.md, shared by
// the four run*Attempt entry points so none of them resolves the target or the
// flags on its own.
type attemptPlan struct {
	// Source is the client's protocol; Target the provider's, after dual-endpoint
	// resolution and OpenAI endpoint routing.
	Source, Target protocol.APIType
	// Provider is the candidate with its dual endpoint resolved for Source.
	Provider *typ.Provider
	// Model is the model sent upstream.
	Model string

	// Flags are the rule flags with scenario inheritance applied; PreBase and
	// PreVendor are the rule transforms they select for the two chain slots.
	Flags     typ.RuleFlags
	PreBase   []transform.Transform
	PreVendor []transform.Transform

	// MaxAllowed is the effective rule override or model output-token limit, applied
	// to the upstream-bound request (OutputLimitTransform). It is 0 when the
	// catalog does not know the limit and no fallback cap applies; 0 caps
	// nothing, so the client's value passes through (the transform still
	// repairs Anthropic's budget wire rule) (#2842).
	MaxAllowed int
	// MaxOutputTokens is the rule's configured output limit (0 = unset). When
	// set it becomes MaxAllowed, overrides the request budget in either direction,
	// and fills a missing Anthropic max_tokens.
	MaxOutputTokens int
	// DefaultMaxTokens fills an Anthropic client's missing max_tokens
	// (MaxTokensDefaultTransform).
	DefaultMaxTokens int
}

// FillMaxTokens returns the value used to fill a missing Anthropic max_tokens:
// the rule's max_output_tokens when set, otherwise the server-wide default.
func (p *attemptPlan) FillMaxTokens() int {
	if p.MaxOutputTokens > 0 {
		return p.MaxOutputTokens
	}
	return p.DefaultMaxTokens
}

// planAttempt resolves the attempt plan for one candidate. It stores the
// resolved provider on the gin context and, through
// ResolveRuleFlagsWithScenario, attaches the flags (and the client's
// User-Agent) to the request context for the outbound client layer.
func (ph *ProtocolHandler) planAttempt(c *gin.Context, rule *typ.Rule, provider *typ.Provider, model string, source protocol.APIType, scenarioType typ.RuleScenario, scenarioConfig *typ.ScenarioConfig) (*attemptPlan, error) {
	// Resolve dual endpoint: when the provider has a URL in the client's own
	// style configured, route there natively to avoid a conversion. The
	// anthropic_endpoint_override rule flag forces the Anthropic style instead
	// (see resolveAttemptStyle).
	provider = provider.ResolveStyle(ph.resolveAttemptStyle(c, rule, provider, source))
	c.Set(ContextKeyProvider, provider)
	if provider.Timeout <= 0 {
		provider.Timeout = constant.DefaultRequestTimeout
	}

	target, err := ph.resolveAttemptTarget(c, rule, provider, model, source)
	if err != nil {
		return nil, err
	}
	flags := ResolveRuleFlagsWithScenario(c, rule, scenarioType, scenarioConfig, source, target, provider)
	// The fill value must never be 0: it is written into Anthropic's required
	// max_tokens when the client omitted it. Config load normalizes 0 to the
	// built-in default, but a Config built another way (tests, future loaders)
	// could still be 0, so clamp here (#2842).
	defaultMaxTokens := ph.deps.Config.GetDefaultMaxTokens()
	if defaultMaxTokens <= 0 {
		defaultMaxTokens = constant.DefaultMaxTokens
	}
	return &attemptPlan{
		Source:           source,
		Target:           target,
		Provider:         provider,
		Model:            model,
		Flags:            flags,
		PreBase:          RulePreBaseTransforms(flags),
		PreVendor:        ph.preVendorTransforms(flags, provider, model),
		MaxAllowed:       ph.resolveMaxAllowed(flags, provider, model),
		MaxOutputTokens:  flags.MaxOutputTokens,
		DefaultMaxTokens: defaultMaxTokens,
	}, nil
}

// preVendorTransforms is the rule's preVendor list plus, last, the clamp into
// the route's thinking levels (rule flag, else the catalog entry of the model
// this attempt actually sends to; .design/thinking-levels.md).
func (ph *ProtocolHandler) preVendorTransforms(flags typ.RuleFlags, provider *typ.Provider, model string) []transform.Transform {
	preVendor := RulePreVendorTransforms(flags)
	if levels := ph.deps.TemplateManager.EffectiveThinkingLevels(flags.ThinkingLevels, provider, model); len(levels) > 0 {
		preVendor = append(preVendor, transform.NewThinkingLevelsTransform(levels))
	}
	return preVendor
}

// resolveMaxAllowed returns the output-token limit to impose on the
// upstream-bound request.
//
// A rule-level max_output_tokens is an explicit per-route decision, so it wins
// over both the provider catalog's limit and the global unknown_model_max_tokens
// fallback. Without it, a catalog-known limit is authoritative; an unknown
// model falls back to the global setting, else 0 — uncapped — and the client's
// value passes through (#2842).
func (ph *ProtocolHandler) resolveMaxAllowed(flags typ.RuleFlags, provider *typ.Provider, model string) int {
	if flags.MaxOutputTokens > 0 {
		return flags.MaxOutputTokens
	}
	if known := ph.deps.TemplateManager.GetMaxTokensForModelByProvider(provider, model); known > 0 {
		return known
	}
	return ph.deps.Config.GetUnknownModelMaxTokens()
}

// resolveAttemptStyle picks the provider style ResolveStyle resolves the
// provider to: the inbound client's own style when it can be served natively,
// or the Anthropic style when the rule's anthropic_endpoint_override forces
// it and the provider supports one. A force on a provider without Anthropic
// support is logged and ignored — the override degrades to adaptive routing,
// mirroring how an unsupported openai_endpoint_override only warns.
func (ph *ProtocolHandler) resolveAttemptStyle(c *gin.Context, rule *typ.Rule, provider *typ.Provider, source protocol.APIType) ai.APIStyle {
	style := clientAPIStyle(source)
	if ParseAnthropicOverride(ResolveRuleFlags(c, rule).AnthropicEndpointOverride) != AnthropicOverrideAnthropic {
		return style
	}
	if supportsAnthropicStyle(provider) {
		return ai.APIStyleAnthropic
	}
	logrus.Warnf("Rule forces the Anthropic endpoint on provider %s which has no Anthropic style; ignoring the override", provider.UUID)
	return style
}

// resolveAttemptTarget maps the provider's API style to the protocol the
// request is sent in. An OpenAI-style provider goes through endpoint routing
// (.design/openai-endpoint-routing.md): Chat clients prefer Chat, every other
// client prefers Responses.
func (ph *ProtocolHandler) resolveAttemptTarget(c *gin.Context, rule *typ.Rule, provider *typ.Provider, model string, source protocol.APIType) (protocol.APIType, error) {
	anthropicClient := source == protocol.TypeAnthropicV1 || source == protocol.TypeAnthropicBeta
	switch provider.APIStyle {
	case protocol.APIStyleAnthropic:
		if anthropicClient {
			return source, nil
		}
		return protocol.TypeAnthropicBeta, nil
	case protocol.APIStyleGoogle:
		return protocol.TypeGoogle, nil
	case protocol.APIStyleOpenAI:
		incoming := IncomingAPIResponses
		if source == protocol.TypeOpenAIChat {
			incoming = IncomingAPIChat
		}
		modelOverride := ph.deps.TemplateManager.GetOpenAIEndpointOverrideForModel(provider, model)
		return ResolveOpenAIEndpoint(provider, ResolveRuleFlags(c, rule), incoming, modelOverride)
	}
	if anthropicClient {
		// Anthropic clients have always fallen back to their own protocol for
		// an unrecognized style.
		return source, nil
	}
	return "", fmt.Errorf("Unsupported provider API style: %s %s", provider.Name, provider.APIStyle)
}

// servedByStage reports whether this attempt goes through the Protocol Stage
// pipeline (serveAnthropicOnOpenAI / serveOpenAIOnAnthropic) rather than the
// full transform chain.
func (p *attemptPlan) servedByStage() bool {
	switch p.Source {
	case protocol.TypeAnthropicV1, protocol.TypeAnthropicBeta:
		return p.Target == protocol.TypeOpenAIChat || p.Target == protocol.TypeOpenAIResponses
	case protocol.TypeOpenAIChat, protocol.TypeOpenAIResponses:
		return p.Target == protocol.TypeAnthropicBeta
	}
	return false
}

// clientAPIStyle is the provider API style that serves a client protocol
// without conversion.
func clientAPIStyle(source protocol.APIType) protocol.APIStyle {
	switch source {
	case protocol.TypeAnthropicV1, protocol.TypeAnthropicBeta:
		return protocol.APIStyleAnthropic
	case protocol.TypeGoogle:
		return protocol.APIStyleGoogle
	}
	return protocol.APIStyleOpenAI
}
