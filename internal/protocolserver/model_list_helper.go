package protocolserver

import (
	"slices"

	"github.com/tingly-dev/tingly-box/ai"
	"github.com/tingly-dev/tingly-box/internal/catalog"
	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// ShouldIncludeRuleInModelList reports whether a rule should appear in the
// model list for the requested scenario. Each scenario — base or profiled —
// is an isolated scope: it only lists rules bound to that exact scenario.
// Transport compatibility does not grant cross-scenario visibility.
func ShouldIncludeRuleInModelList(requestedScenario typ.RuleScenario, ruleScenario typ.RuleScenario) bool {
	return requestedScenario == ruleScenario
}

// PrimaryAuthTypeForRule returns the AuthType of the first active service's
// provider in a rule. It is used by /v1/models endpoints so the frontend can
// order picker entries oauth -> api_key -> vmodel.
//
// Returns AuthTypeAPIKey as the fallback for empty/unresolvable rules so they
// land in the middle group rather than at the head or tail.
func PrimaryAuthTypeForRule(cfg *config.Config, rule typ.Rule) typ.AuthType {
	if cfg == nil {
		return typ.AuthTypeAPIKey
	}
	for _, svc := range rule.GetServices() {
		if svc == nil || !svc.Active {
			continue
		}
		provider, err := cfg.GetProviderByUUID(svc.Provider)
		if err != nil || provider == nil {
			continue
		}
		switch provider.AuthType {
		case typ.AuthTypeOAuth, typ.AuthTypeAPIKey, typ.AuthTypeVirtual:
			return provider.AuthType
		default:
			return typ.AuthTypeAPIKey
		}
	}
	return typ.AuthTypeAPIKey
}

// AuthTypeSortWeight ranks auth types for /v1/models ordering:
// oauth (0) -> api_key (1) -> vmodel (2). Any unknown value is treated as
// api_key so legacy entries cluster with regular providers.
func AuthTypeSortWeight(a typ.AuthType) int {
	switch a {
	case typ.AuthTypeOAuth:
		return 0
	case typ.AuthTypeVirtual:
		return 2
	default:
		return 1
	}
}

// ModelMeta describes the primary upstream, independent of the inbound protocol.
// Endpoint names are relative to the upstream API base. A rule's forced route
// selects one endpoint but does not change the upstream's capabilities.
type ModelMeta struct {
	SupportedEndpoints []string `json:"supported_endpoints,omitempty"`
	PreferEndpoint     string   `json:"prefer_endpoint,omitempty"`
	MaxOutputTokens    int      `json:"max_output_tokens,omitempty"`
	ContextWindow      int      `json:"context_window,omitempty"`
	// ThinkingLevels is the route's thinking level set in ladder order (rule
	// thinking_levels flag, else the model catalog); omitted when unknown.
	ThinkingLevels []string `json:"thinking_levels,omitempty"`
}

func upstreamEndpoints(p *typ.Provider, mode ai.OpenAIEndpointMode) []string {
	var endpoints []string
	if _, style := p.ResolveEndpoint(ai.APIStyleOpenAI); style == ai.APIStyleOpenAI {
		if mode == ai.EndpointModeUnknown {
			mode = p.OpenAIEndpointMode
		}
		// Match resolveEndpointMode's default for undeclared OpenAI models.
		if mode != ai.EndpointModeResponses {
			endpoints = append(endpoints, "chat/completions")
		}
		if mode == ai.EndpointModeResponses || mode == ai.EndpointModeBoth {
			endpoints = append(endpoints, "responses")
		}
	}
	if _, style := p.ResolveEndpoint(ai.APIStyleAnthropic); style == ai.APIStyleAnthropic {
		endpoints = append(endpoints, "messages")
	}
	if p.APIStyle == ai.APIStyleGoogle {
		endpoints = append(endpoints, "generateContent", "streamGenerateContent")
	}
	return endpoints
}

// preferredEndpoint mirrors forced routing before applying adaptive defaults.
// An OpenAI override can select an endpoint outside the catalog declaration.
// It cannot turn an Anthropic-only or Google provider into an OpenAI provider.
func preferredEndpoint(endpoints []string, style ai.APIStyle, flags typ.RuleFlags) string {
	if len(endpoints) == 0 {
		return ""
	}
	messages := slices.Contains(endpoints, "messages")
	if messages && ParseAnthropicOverride(flags.AnthropicEndpointOverride) == AnthropicOverrideAnthropic {
		return "messages"
	}
	if slices.Contains(endpoints, "chat/completions") || slices.Contains(endpoints, "responses") {
		switch ParseEndpointOverride(flags.OpenAIEndpointOverride) {
		case OverrideChat:
			return "chat/completions"
		case OverrideResponses:
			return "responses"
		}
	}
	if messages && style == ai.APIStyleAnthropic {
		return "messages"
	}
	if slices.Contains(endpoints, "responses") {
		return "responses"
	}
	return endpoints[0]
}

// Resolve the limits and endpoints together so they always describe the same
// service. Only use the public alias for catalog lookup if no target is set.
func ruleModelInfo(cfg *config.Config, rule typ.Rule) (catalog.ModelInfo, *ModelMeta) {
	provider, model := cfg.PrimaryRuleService(rule)
	if provider == nil {
		return catalog.ModelInfo{}, nil
	}
	tm := cfg.GetTemplateManager()
	info, _ := tm.GetModelInfoForProvider(provider, model)
	// Match resolveMaxAllowed for explicit route budgets. Update the copy
	// so both native response fields and meta expose the same limit.
	if rule.Flags.MaxOutputTokens > 0 {
		info.MaxOutput = rule.Flags.MaxOutputTokens
	}
	endpoints := upstreamEndpoints(provider, info.OpenAIEndpointMode())
	return info, &ModelMeta{
		SupportedEndpoints: endpoints,
		PreferEndpoint:     preferredEndpoint(endpoints, provider.APIStyle, rule.Flags),
		MaxOutputTokens:    info.MaxOutput,
		ContextWindow:      info.Context,
		ThinkingLevels:     tm.EffectiveThinkingLevels(rule.Flags.ThinkingLevels, provider, model),
	}
}
