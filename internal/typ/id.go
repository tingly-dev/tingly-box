package typ

import (
	"context"
	"encoding/json"
)

// SessionSource identifies where a session ID was resolved from.
type SessionSource string

const (
	SessionSourceUser   SessionSource = "user" // Anthropic metadata.user_id
	SessionSourceHeader SessionSource = "hdr"  // X-Tingly-Session-ID header
	SessionSourceIP     SessionSource = "ip"   // ClientIP fallback
)

// SessionID carries a resolved session identifier with its source.
// IPBackup is always populated (when available) as a fallback for rate limiting or logging.
type SessionID struct {
	Source   SessionSource `json:"source"`
	Value    string        `json:"value"`
	IPBackup string        `json:"ip_backup,omitempty"` // Always store client IP when available
}

// IsIPFallback returns true for client-IP fallback sessions (no better session available).
// IP-fallback sessions should not be used for per-user client scoping.
func (s SessionID) IsIPFallback() bool { return s.Source == SessionSourceIP }

// IsEmpty returns true for zero value (no session resolved).
func (s SessionID) IsEmpty() bool { return s.Value == "" }

// GetIP returns the IP address if available, first trying IPBackup then Value (for IP-fallback).
func (s SessionID) GetIP() string {
	if s.IPBackup != "" {
		return s.IPBackup
	}
	if s.Source == SessionSourceIP {
		return s.Value
	}
	return ""
}

// String returns the JSON-encoded representation, e.g. {"source":"user","value":"abc","ip_backup":"1.2.3.4"}.
func (s SessionID) String() string {
	bs, _ := json.Marshal(s)
	return string(bs)
}

// ClientKey uniquely identifies a cached client in the ClientPool.
// For OAuth providers with a real user session, SessionID is included to
// isolate per-user OAuth credentials. For API-key providers or IP-fallback
// sessions, SessionID is omitted so clients are shared at provider level.
type ClientKey struct {
	ProviderUUID string    `json:"provider_uuid"`
	Model        string    `json:"model"`
	SessionID    SessionID `json:"session_id,omitempty"`
}

// String returns a stable string for use as map key.
func (k ClientKey) String() string {
	bs, _ := json.Marshal(k)
	return string(bs)
}

// IsSessionScoped returns true when this key is bound to a specific user session.
func (k ClientKey) IsSessionScoped() bool { return k.SessionID.Value != "" }

// NewClientKey builds a ClientKey applying OAuth session-scoping rules.
// sessionID is only included in the key when:
//   - typ.AuthType == AuthTypeOAuth
//   - session is not empty
//   - session is not an IP-fallback (which would create one key per IP)
func NewClientKey(provider *Provider, model string, session SessionID) ClientKey {
	if provider.AuthType == AuthTypeOAuth && !session.IsEmpty() && !session.IsIPFallback() {
		return ClientKey{
			ProviderUUID: provider.UUID,
			Model:        model,
			SessionID:    session,
		}
	}
	return ClientKey{
		ProviderUUID: provider.UUID,
		Model:        model,
	}
}

// TransportKey uniquely identifies a cached HTTP transport.
// The key is based on provider + session (for OAuth providers) so that:
// - API-key providers share transports across sessions (TCP connection pool reuse)
// - OAuth providers get per-session transports for proper isolation
//
// Note: ProxyURL is NOT part of the key because it's a provider configuration,
// not a separate dimension for connection pooling. When a provider's proxy changes,
// the old transport should be invalidated and a new one created.
type TransportKey struct {
	ProviderUUID string    `json:"provider_uuid"`
	SessionID    SessionID `json:"session_id,omitempty"` // Included for per-session OAuth providers
}

// String returns a stable string for use as map key.
func (k TransportKey) String() string {
	bs, _ := json.Marshal(k)
	return string(bs)
}

// IsSessionScoped returns true when this key is bound to a specific user session.
func (k TransportKey) IsSessionScoped() bool { return k.SessionID.Value != "" }

// Context key type for session ID in context.
// Using unexported type prevents context key collisions.
type contextKey string

const SessionIDKey contextKey = "session_id"

// RuleFlagsKey carries the request's resolved RuleFlags (the merge of rule +
// scenario + auto-applied flags done by ResolveRuleFlagsWithScenario) down to
// the outbound client layer. One key for the whole flag set: consumers read
// the field they care about via GetRuleFlags(ctx).X instead of each flag
// minting its own context key.
const RuleFlagsKey contextKey = "rule_flags"

// UserAgentNone is the sentinel custom_user_agent value that strips the
// outbound User-Agent header entirely (the request is sent with no User-Agent),
// as opposed to an empty value which means "do not override". Some upstreams
// accept — or even prefer — requests without a User-Agent, so this gives
// operators an explicit "send nothing" option distinct from "leave default".
const UserAgentNone = "none"

// WithSessionID adds a sessionID to the context.
// This allows sessionID to be propagated through the call chain
// without explicit parameter passing.
func WithSessionID(ctx context.Context, sessionID SessionID) context.Context {
	return context.WithValue(ctx, SessionIDKey, sessionID)
}

// GetSessionID retrieves the sessionID from the context.
// Returns empty SessionID if not found in context.
func GetSessionID(ctx context.Context) SessionID {
	if ctx == nil {
		return SessionID{}
	}
	if sid, ok := ctx.Value(SessionIDKey).(SessionID); ok {
		return sid
	}
	return SessionID{}
}

// WithRuleFlags attaches the resolved RuleFlags for this request so the
// outbound client layer (ruleFlagTransport, SDK-level readers) can consume
// them at request time.
func WithRuleFlags(ctx context.Context, flags RuleFlags) context.Context {
	return context.WithValue(ctx, RuleFlagsKey, flags)
}

// GetRuleFlags returns the request's resolved RuleFlags, or the zero value
// when none were attached (every flag reads as unset).
func GetRuleFlags(ctx context.Context) RuleFlags {
	if ctx == nil {
		return RuleFlags{}
	}
	if flags, ok := ctx.Value(RuleFlagsKey).(RuleFlags); ok {
		return flags
	}
	return RuleFlags{}
}

// ClientUserAgentKey carries the *inbound* client's User-Agent header down to
// the outbound HTTP transport so it can be forwarded upstream. This is a
// request fact, not a rule flag, so it stays a separate key from RuleFlagsKey;
// ruleFlagTransport resolves the precedence between it and
// RuleFlags.CustomUserAgent.
const ClientUserAgentKey contextKey = "client_user_agent"

// WithClientUserAgent attaches the inbound client's User-Agent so an outbound
// HTTP transport may forward it upstream when nothing else overrides the UA.
// Empty values are not attached (no client UA to forward).
func WithClientUserAgent(ctx context.Context, ua string) context.Context {
	if ua == "" {
		return ctx
	}
	return context.WithValue(ctx, ClientUserAgentKey, ua)
}

// GetClientUserAgent returns the inbound client's User-Agent, or "" if none.
func GetClientUserAgent(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if ua, ok := ctx.Value(ClientUserAgentKey).(string); ok {
		return ua
	}
	return ""
}

// ClaudeCodeClientHints are inbound Claude Code request facts the Claude
// OAuth chain may replay upstream on a native profile.
type ClaudeCodeClientHints struct {
	Betas             []string // inbound anthropic-beta; only an allowlist is replayed
	AgentID           string   // x-claude-code-agent-id
	ParentAgentID     string   // x-claude-code-parent-agent-id
	RequestClass      string   // x-claude-code-request-class
	AgentType         string   // x-claude-code-agent-type
	BackgroundSession bool     // x-app: cli-bg

	FirstPartyRequestClass string // x-claude-1p-request-class
	PromptID               string // x-claude-code-prompt-id

	// BodyExtras are the inbound body members the typed SDK params cannot
	// carry (see client.claudeCodeBodyExtraFields); raw JSON by member name.
	// "cache_control" holds the top-level object, of which only the members
	// the SDK type lacks are replayed.
	BodyExtras map[string]json.RawMessage
}

// IsZero reports whether no hint was captured.
func (h ClaudeCodeClientHints) IsZero() bool {
	return len(h.Betas) == 0 && h.AgentID == "" && h.ParentAgentID == "" && h.RequestClass == "" && h.AgentType == "" && !h.BackgroundSession &&
		h.FirstPartyRequestClass == "" && h.PromptID == "" && len(h.BodyExtras) == 0
}

// ClaudeCodeClientHintsKey is the context key for ClaudeCodeClientHints.
const ClaudeCodeClientHintsKey contextKey = "claude_code_client_hints"

// WithClaudeCodeClientHints attaches hints; a zero value is not attached.
func WithClaudeCodeClientHints(ctx context.Context, hints ClaudeCodeClientHints) context.Context {
	if hints.IsZero() {
		return ctx
	}
	return context.WithValue(ctx, ClaudeCodeClientHintsKey, hints)
}

// GetClaudeCodeClientHints returns the attached hints, or the zero value.
func GetClaudeCodeClientHints(ctx context.Context) ClaudeCodeClientHints {
	if ctx == nil {
		return ClaudeCodeClientHints{}
	}
	if h, ok := ctx.Value(ClaudeCodeClientHintsKey).(ClaudeCodeClientHints); ok {
		return h
	}
	return ClaudeCodeClientHints{}
}

// ForwardedAnthropicBetas are the anthropic-beta values the client transport
// will add to the outgoing request (the inbound allowlist a proxy forwards; see
// the forwardedAnthropicBetas transport in #3201). They are attached to the
// context because a send-time body gate runs before the transport writes the
// header, so it cannot see them otherwise; the gate unions them with the
// request's own betas.
type ForwardedAnthropicBetas struct {
	Betas []string
}

// ForwardedAnthropicBetasKey is the context key for ForwardedAnthropicBetas.
const ForwardedAnthropicBetasKey contextKey = "forwarded_anthropic_betas"

// WithForwardedAnthropicBetas attaches betas; an empty value is not attached.
func WithForwardedAnthropicBetas(ctx context.Context, betas []string) context.Context {
	if len(betas) == 0 {
		return ctx
	}
	return context.WithValue(ctx, ForwardedAnthropicBetasKey, ForwardedAnthropicBetas{Betas: betas})
}

// GetForwardedAnthropicBetas returns the betas attached by the transport, or
// nil. Nothing attaches them until the transport forwarding lands (#3201); the
// zero value keeps the gate's behaviour unchanged.
func GetForwardedAnthropicBetas(ctx context.Context) []string {
	if ctx == nil {
		return nil
	}
	if h, ok := ctx.Value(ForwardedAnthropicBetasKey).(ForwardedAnthropicBetas); ok {
		return h.Betas
	}
	return nil
}

// AnthropicInboundHeaders are the inbound Anthropic-protocol request headers
// the generic api_key Anthropic client may replay upstream (x-app and the
// anthropic-beta values). Attached only when the inbound protocol is Anthropic;
// the client transport applies the beta allowlist (see client/rule_flag_transport.go).
type AnthropicInboundHeaders struct {
	XApp  string
	Betas []string
}

// AnthropicInboundHeadersKey is the context key for AnthropicInboundHeaders.
const AnthropicInboundHeadersKey contextKey = "anthropic_inbound_headers"

// WithAnthropicInboundHeaders attaches h; an empty value is not attached.
func WithAnthropicInboundHeaders(ctx context.Context, h AnthropicInboundHeaders) context.Context {
	if h.XApp == "" && len(h.Betas) == 0 {
		return ctx
	}
	return context.WithValue(ctx, AnthropicInboundHeadersKey, h)
}

// GetAnthropicInboundHeaders returns the attached headers, or the zero value.
func GetAnthropicInboundHeaders(ctx context.Context) AnthropicInboundHeaders {
	if ctx == nil {
		return AnthropicInboundHeaders{}
	}
	h, _ := ctx.Value(AnthropicInboundHeadersKey).(AnthropicInboundHeaders)
	return h
}

// ClaudeOrgIDAuto is the sentinel claude_org_id value that attaches the
// organization captured at OAuth login
// (OAuthDetail.ExtraFields["organization_id"]) as anthropic-organization-id.
// Sending the organization is opt-in: an unset (empty) flag attaches no
// organization header at all, preserving the classic behavior.
const ClaudeOrgIDAuto = "auto"

// ClaudeCodeBodyExtraFields are the top-level request members Claude Code
// sends that the SDK's typed params drop (they hold a fixed field list). Each
// is replayed to a Claude OAuth upstream only together with the beta that
// enables it (client.claudeCodeBodyExtraBetas).
var ClaudeCodeBodyExtraFields = []string{"resumption", "program_use_case_id", "thread", "cache_control", "safeguards"}

// ExtractClaudeCodeBodyExtras picks the ClaudeCodeBodyExtraFields present in
// a raw Messages request body. It returns nil when none is present.
func ExtractClaudeCodeBodyExtras(body []byte) map[string]json.RawMessage {
	var all map[string]json.RawMessage
	if json.Unmarshal(body, &all) != nil {
		return nil
	}
	var out map[string]json.RawMessage
	for _, name := range ClaudeCodeBodyExtraFields {
		if v, ok := all[name]; ok && len(v) > 0 && string(v) != "null" {
			if out == nil {
				out = map[string]json.RawMessage{}
			}
			out[name] = v
		}
	}
	return out
}
