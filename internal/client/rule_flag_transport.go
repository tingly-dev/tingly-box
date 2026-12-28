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
	// forwardAnthropicHeaders replays the inbound x-app header and allowlisted
	// anthropic-beta values (typ.GetAnthropicInboundHeaders, attached only for
	// Anthropic-protocol inbound). Set only by the generic Anthropic client's
	// api_key chain; OpenAI/Google chains and the Claude OAuth chain never see it.
	forwardAnthropicHeaders bool
	// firstParty marks an official Anthropic upstream (isOfficialAnthropicHost);
	// it additionally lets the auto-mode beta through.
	firstParty bool
}

// forwardedAnthropicBetas is the allowlist of inbound anthropic-beta values the
// generic api_key chain replays. Relays that enforce claude_code_only match on
// x-app plus the Claude Code beta set, so these are the capability betas Claude
// Code itself sends that are safe on any Anthropic-compatible upstream:
//
//   - claude-code-20250219: identifies the Claude Code client to such relays.
//   - interleaved-thinking-2025-05-14: thinking between tool calls.
//   - context-management-2025-06-27: context editing / clearing.
//   - prompt-caching-scope-2026-01-05: cache scoping fields in the body.
//   - effort-2025-11-24: output_config.effort in the body.
//   - structured-outputs-2025-12-15: structured output fields in the body.
//
// Deliberately excluded: oauth-* (subscription auth, meaningless with an API
// key), context-1m (owned by the context_1m rule flag, added at the SDK layer)
// and every unlisted/unknown beta, which an upstream may reject with 400.
var forwardedAnthropicBetas = map[string]struct{}{
	"claude-code-20250219":            {},
	"interleaved-thinking-2025-05-14": {},
	"context-management-2025-06-27":   {},
	"prompt-caching-scope-2026-01-05": {},
	"effort-2025-11-24":               {},
	"structured-outputs-2025-12-15":   {},
}

// allowlistedBetas returns the inbound values the generic api_key chain forwards.
//
// firstParty marks an official Anthropic upstream: only there is the auto-mode
// beta (betaDangerousToolUse) forwarded, since a third-party upstream rejects
// the beta and the safeguards field it enables.
func allowlistedBetas(inbound []string, firstParty bool) []string {
	var out []string
	for _, b := range inbound {
		if _, ok := forwardedAnthropicBetas[b]; ok {
			out = append(out, b)
		} else if firstParty && b == betaDangerousToolUse {
			out = append(out, b)
		}
	}
	return out
}

// mergeBetas adds the allowlisted inbound betas to the request's existing
// anthropic-beta values (e.g. context-1m added by the SDK), deduplicated.
func mergeBetas(req *http.Request, inbound []string, firstParty bool) {
	seen := map[string]struct{}{}
	var merged []string
	for _, v := range req.Header.Values("anthropic-beta") {
		for _, b := range strings.Split(v, ",") {
			if b = strings.TrimSpace(b); b != "" {
				if _, dup := seen[b]; !dup {
					seen[b] = struct{}{}
					merged = append(merged, b)
				}
			}
		}
	}
	for _, b := range allowlistedBetas(inbound, firstParty) {
		if _, dup := seen[b]; !dup {
			seen[b] = struct{}{}
			merged = append(merged, b)
		}
	}
	if len(merged) > 0 {
		req.Header.Set("anthropic-beta", strings.Join(merged, ","))
	}
}

// wrapWithRuleFlags mounts the rule-flag layer on a client transport chain.
// Mount it on pass-through chains only; vendor round-tripper chains stay
// unwrapped so no rule flag can reach into a vendor handshake.
//
// Mount inventory (authoritative): NewOpenAIClient (openai.go, resolveUA=true),
// anthropicTransport (anthropic.go non-OAuth branch, resolveUA=true; reused by
// the Vertex chain), NewGoogleClient (google.go, resolveUA=false). Nothing
// else mounts it.
//
// Returns inner unchanged when no flag can ever apply on this chain
// (non-api_key provider and no UA resolution) — same zero-cost no-op the old
// per-flag wrappers provided.
func wrapWithRuleFlags(inner http.RoundTripper, provider *typ.Provider, resolveUA bool) http.RoundTripper {
	applyExtraHeaders := provider != nil && provider.IsAPIKey()
	if !resolveUA && !applyExtraHeaders {
		return inner
	}
	return &ruleFlagTransport{inner: inner, resolveUA: resolveUA, applyExtraHeaders: applyExtraHeaders}
}

func (t *ruleFlagTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	inner := t.inner
	if inner == nil {
		inner = http.DefaultTransport
	}

	ctx := req.Context()
	flags := typ.GetRuleFlags(ctx)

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

	var fwd typ.AnthropicInboundHeaders
	if t.forwardAnthropicHeaders {
		fwd = typ.GetAnthropicInboundHeaders(ctx)
	}

	if len(extra) == 0 && ua == "" && fwd.XApp == "" && len(fwd.Betas) == 0 {
		return inner.RoundTrip(req)
	}

	// Clone before mutating so concurrent retries never race on shared headers.
	req = req.Clone(ctx)

	// Extra headers first, UA second: on a User-Agent name conflict the UA
	// resolution wins, same precedence the old two-transport stack produced
	// (extra headers outermost, UA innermost). Inner chains still write after
	// this layer and win any remaining conflict by ordering.
	// Forwarded inbound headers go before extra_headers so a rule's
	// extra_headers (Set below) always win.
	if fwd.XApp != "" {
		req.Header.Set("x-app", fwd.XApp)
	}
	if len(fwd.Betas) > 0 {
		mergeBetas(req, fwd.Betas, t.firstParty)
	}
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
