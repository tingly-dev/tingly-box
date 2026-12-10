package client

import (
	"net/http"
	"strings"

	"github.com/tingly-dev/tingly-box/internal/typ"
)

// ruleFlagTransport is the single outbound consumer of the request's resolved
// rule flags (typ.GetRuleFlags): every flag that materializes as a wire header
// is applied here, in one place, instead of one transport per flag.
//
// Which flags apply on which chain is a plain judgment call inside RoundTrip
// and at the mount sites — no capability framework:
//
//   - extra_headers: api_key providers only (release gate, mirroring the API
//     validation gate). Vendor/OAuth/multi-field-credential chains never see
//     rule-configured headers.
//   - inbound Anthropic headers (X-App, anthropic-beta): generic api_key
//     Anthropic pass-through chains only (wrapWithAnthropicRuleFlags). Explicit
//     extra_headers override these values; Vertex/OAuth/Bedrock and OpenAI/Google
//     chains never forward them.
//   - custom_user_agent + inbound client UA forwarding: only chains mounted
//     with resolveUA=true (the generic OpenAI and non-OAuth Anthropic
//     pass-through chains). Vendor-specialized chains (Claude Code OAuth,
//     Codex, Kimi, Gemini, Antigravity) never mount this transport at all, so
//     their pinned handshake UA stays decisive (see .design/user-agent.md).
//
// Flags that cannot be expressed as a late header rewrite stay at the SDK
// layer by design, reading the same typ.GetRuleFlags: context_1m rides the
// SDK Betas field / per-call header option (anthropic.go) so it also reaches
// the Claude OAuth chain, and claude_org_id is resolved at client
// construction (claude_client.go).
type ruleFlagTransport struct {
	inner http.RoundTripper
	// resolveUA marks a generic pass-through chain: resolve the UA precedence
	// (rule/scenario custom_user_agent > inbound client UA > SDK default) at
	// this layer. Chains whose UA is owned elsewhere mount with false.
	resolveUA bool
	// applyExtraHeaders is the api_key release gate, decided once at wrap time
	// (the provider is fixed for the transport's lifetime).
	applyExtraHeaders bool
	// forwardAnthropicHeaders enables forwarding inbound X-App and
	// anthropic-beta headers on generic api_key Anthropic pass-through chains
	// (mounted via wrapWithAnthropicRuleFlags).
	forwardAnthropicHeaders bool
}

// wrapWithRuleFlags mounts the rule-flag layer on a client transport chain.
// Mount it on pass-through chains only; vendor round-tripper chains stay
// unwrapped so no rule flag can reach into a vendor handshake.
//
// Mount inventory (authoritative): NewOpenAIClient (openai.go, resolveUA=true),
// anthropicTransport (anthropic.go non-OAuth branch, resolveUA=true +
// forwardAnthropicHeaders for api_key; reused by the Vertex chain where
// IsAPIKey is false), NewGoogleClient (google.go, resolveUA=false). Nothing
// else mounts it.
//
// Returns inner unchanged when no flag can ever apply on this chain
// (non-api_key provider and no UA resolution) — same zero-cost no-op the old
// per-flag wrappers provided.
func wrapWithRuleFlags(inner http.RoundTripper, provider *typ.Provider, resolveUA bool) http.RoundTripper {
	return wrapWithRuleFlagsWithOptions(inner, provider, resolveUA, false)
}

// wrapWithAnthropicRuleFlags mounts ruleFlagTransport for generic Anthropic
// pass-through chains, forwarding inbound X-App and anthropic-beta headers
// when provider is api_key (non-api_key providers such as Vertex gcp_sa or
// vmodel keep forwarding disabled).
func wrapWithAnthropicRuleFlags(inner http.RoundTripper, provider *typ.Provider) http.RoundTripper {
	return wrapWithRuleFlagsWithOptions(inner, provider, true, true)
}

func wrapWithRuleFlagsWithOptions(inner http.RoundTripper, provider *typ.Provider, resolveUA bool, allowAnthropicHeaders bool) http.RoundTripper {
	applyExtraHeaders := provider != nil && provider.IsAPIKey()
	forwardAnthropicHeaders := applyExtraHeaders && allowAnthropicHeaders
	if !resolveUA && !applyExtraHeaders {
		return inner
	}
	return &ruleFlagTransport{
		inner:                   inner,
		resolveUA:               resolveUA,
		applyExtraHeaders:       applyExtraHeaders,
		forwardAnthropicHeaders: forwardAnthropicHeaders,
	}
}

func (t *ruleFlagTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	inner := t.inner
	if inner == nil {
		inner = http.DefaultTransport
	}

	ctx := req.Context()
	flags := typ.GetRuleFlags(ctx)

	// Inbound Anthropic headers (X-App / anthropic-beta): generic api_key
	// Anthropic pass-through chains only.
	var anthropicHeaders typ.ClientAnthropicHeaders
	if t.forwardAnthropicHeaders {
		anthropicHeaders = typ.GetClientAnthropicHeaders(ctx)
	}

	// extra_headers: api_key providers only. Applied verbatim — user-driven
	// config, no filtering.
	var extra map[string]string
	if t.applyExtraHeaders {
		extra = flags.ExtraHeaders
	}

	// UA: an explicit rule/scenario override wins; otherwise forward the
	// inbound client's own UA; otherwise leave whatever the SDK stamped (兜底).
	var ua string
	if t.resolveUA {
		ua = flags.CustomUserAgent
		if ua == "" {
			ua = typ.GetClientUserAgent(ctx)
		}
	}

	if anthropicHeaders.IsZero() && len(extra) == 0 && ua == "" {
		return inner.RoundTrip(req)
	}

	// Clone before mutating so concurrent retries never race on shared headers.
	req = req.Clone(ctx)

	// Precedence: inbound Anthropic headers < rule extra_headers < UA
	// resolution. Explicit extra_headers override forwarded X-App /
	// Anthropic-Beta, and inner vendor round-trippers still write last.
	if anthropicHeaders.XApp != "" && req.Header.Get("X-App") == "" {
		req.Header.Set("X-App", anthropicHeaders.XApp)
	}
	if len(anthropicHeaders.Betas) > 0 {
		if merged := mergeAnthropicBetas(anthropicHeaders.Betas, req.Header.Values("Anthropic-Beta")); merged != "" {
			req.Header.Set("Anthropic-Beta", merged)
		}
	}

	// Extra headers second, UA third: on a User-Agent name conflict the UA
	// resolution wins, same precedence the old two-transport stack produced
	// (extra headers outermost, UA innermost). Inner chains still write after
	// this layer and win any remaining conflict by ordering.
	for name, value := range extra {
		req.Header.Set(name, value)
	}
	if ua == typ.UserAgentNone {
		// Sentinel (rule/scenario only): strip the User-Agent entirely. net/http
		// omits the header when it is present-but-empty, but injects the default
		// Go-http-client/<ver> when it is absent — so "" is the only way to send
		// a request carrying no User-Agent at all.
		req.Header.Set("User-Agent", "")
	} else if ua != "" {
		req.Header.Set("User-Agent", ua)
	}
	return inner.RoundTrip(req)
}

// mergeAnthropicBetas merges inbound anthropic-beta flags with any existing
// Anthropic-Beta header values on the outbound request (such as
// context-1m-2025-08-07 added by the SDK), preserving order and deduplicating.
func mergeAnthropicBetas(inbound []string, existingHeaderValues []string) string {
	seen := make(map[string]struct{}, len(inbound)+len(existingHeaderValues))
	merged := make([]string, 0, len(inbound)+len(existingHeaderValues))
	appendFlag := func(raw string) {
		for _, part := range strings.Split(raw, ",") {
			flag := strings.TrimSpace(part)
			if flag == "" {
				continue
			}
			if _, ok := seen[flag]; ok {
				continue
			}
			seen[flag] = struct{}{}
			merged = append(merged, flag)
		}
	}
	for _, flag := range inbound {
		appendFlag(flag)
	}
	for _, val := range existingHeaderValues {
		appendFlag(val)
	}
	return strings.Join(merged, ",")
}
