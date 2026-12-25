// Package ai provides types for AI provider configuration and authentication.
// These types are used across multiple components and are part of the public API.
package ai

import (
	"encoding/json"
	"strings"
	"time"
)

// AuthType represents the authentication type for a provider
type AuthType string

const (
	AuthTypeAPIKey  AuthType = "api_key"
	AuthTypeOAuth   AuthType = "oauth"
	AuthTypeVirtual AuthType = "vmodel"
	// AuthTypeInfer marks the builtin Infer providers (local models served
	// in-process by tingly-infer); they carry no credential.
	AuthTypeInfer AuthType = "infer"

	// Multi-field credential auth types. These do not use a single bearer
	// token; their credentials live in Provider.Credential (a CredentialBundle)
	// and each carries its own request-signing mechanism.
	AuthTypeAWSSigV4  AuthType = "aws_sigv4"
	AuthTypeAzureKey  AuthType = "azure_key"
	AuthTypeGCPVertex AuthType = "gcp_sa"
)

// IsMultiFieldCredential reports whether the auth type stores its credentials
// in Provider.Credential rather than the single Token / OAuthDetail fields.
func (a AuthType) IsMultiFieldCredential() bool {
	switch a {
	case AuthTypeAWSSigV4, AuthTypeAzureKey, AuthTypeGCPVertex:
		return true
	}
	return false
}

// IsValid reports whether a is one of the defined auth types. Lives next to
// the constant block so adding a type can't miss the validity check.
func (a AuthType) IsValid() bool {
	switch a {
	case AuthTypeAPIKey, AuthTypeOAuth, AuthTypeVirtual, AuthTypeInfer,
		AuthTypeAWSSigV4, AuthTypeAzureKey, AuthTypeGCPVertex:
		return true
	}
	return false
}

// ProviderSource indicates whether a provider was created by a user or seeded
// by the system at startup. Builtin providers cannot be deleted or have their
// configuration mutated (only Enabled may be toggled).
type ProviderSource string

const (
	ProviderSourceUser    ProviderSource = "user"
	ProviderSourceBuiltin ProviderSource = "builtin"
)

// VModelDetail contains virtual-model provider configuration. A vmodel
// provider is dispatched like any other provider — official SDK, standard
// transport chain — with APIBase "vmodel://<protocol>" dialed by the client
// layer to the private in-process virtualserver listener (see vmodel/client,
// vmodel/virtualserver and .design/vmodel-transport.md). Models lists the protocol-specific model IDs
// enabled on this provider; an empty list means "all defaults registered for
// the matching protocol".
type VModelDetail struct {
	Models         []string `json:"models,omitempty"`
	LatencyProfile string   `json:"latency_profile,omitempty"`
}

// CredentialBundle holds the credential fields for multi-field auth types
// (AWS SigV4, Azure, GCP Vertex). Fields is a generic, schema-validated
// key/value map so new credential shapes can be added as data rather than new
// columns; consumers should read it through typed accessors.
type CredentialBundle struct {
	Fields map[string]string `json:"fields,omitempty"`
}

// Field returns the value for key, or "" if absent.
func (c *CredentialBundle) Field(key string) string {
	if c == nil {
		return ""
	}
	return c.Fields[key]
}

// OAuthDetail contains OAuth-specific authentication information
type OAuthDetail struct {
	AccessToken  string                 `json:"access_token"`           // OAuth access token
	Issuer       Issuer                 `json:"issuer"`                 // OAuth issuer: claude_code, github, google, etc. for token manager lookup
	UserID       string                 `json:"user_id"`                // OAuth user identifier
	RefreshToken string                 `json:"refresh_token"`          // Token for refreshing access token
	ExpiresAt    string                 `json:"expires_at"`             // Token expiration time (RFC3339)
	DeviceID     string                 `json:"device_id,omitempty"`    // Per-credential device id (e.g. Kimi's X-Msh-Device-Id). Bound at OAuth time and reused on refresh + inference.
	ExtraFields  map[string]interface{} `json:"extra_fields,omitempty"` // Any extra field for some special clients

	// Deprecated: Use Issuer instead. Kept for backward compatibility.
	ProviderType string `json:"provider_type"`
}

// UnmarshalJSON implements json.Unmarshaler for OAuthDetail to handle backward compatibility.
// It reads the deprecated provider_type field and maps it to Issuer.
func (o *OAuthDetail) UnmarshalJSON(data []byte) error {
	// Define a type alias to avoid infinite recursion
	type alias OAuthDetail
	tmp := struct {
		alias
	}{
		alias: alias(*o),
	}

	if err := json.Unmarshal(data, &tmp); err != nil {
		return err
	}

	// Copy fields back
	*o = OAuthDetail(tmp.alias)

	// Backward compatibility: if ProviderType is set but Issuer is not, copy ProviderType to Issuer
	if o.ProviderType != "" && o.Issuer == "" {
		o.Issuer = Issuer(o.ProviderType)
	}
	return nil
}

// MarshalJSON implements json.Marshaler for OAuthDetail.
// It writes both issuer (preferred) and provider_type (deprecated) for compatibility.
func (o *OAuthDetail) MarshalJSON() ([]byte, error) {
	// Define a type alias to avoid infinite recursion
	type alias OAuthDetail

	// Prefer Issuer for provider_type; fall back to ProviderType if Issuer is empty
	providerType := string(o.Issuer)
	if providerType == "" {
		providerType = o.ProviderType
	}

	tmp := struct {
		alias
		ProviderType string `json:"provider_type,omitempty"`
	}{
		alias:        alias(*o),
		ProviderType: providerType,
	}

	return json.Marshal(tmp)
}

// IsExpired checks if the OAuth token is expired
func (o *OAuthDetail) IsExpired() bool {
	if o == nil || o.ExpiresAt == "" {
		return false
	}
	// Parse RFC3339 timestamp and check if expired
	expiryTime, err := time.Parse(time.RFC3339, o.ExpiresAt)
	if err != nil {
		return false
	}
	return time.Now().Add(5 * time.Minute).After(expiryTime) // Consider expired if within 5 minutes
}

// GetExtraFieldString returns a string value from ExtraFields by key.
// Returns "" if the key is absent or the value is not a string.
func (o *OAuthDetail) GetExtraFieldString(key string) string {
	if o == nil || o.ExtraFields == nil {
		return ""
	}
	v, _ := o.ExtraFields[key].(string)
	return v
}

// GetIssuer returns the OAuth issuer, with backward compatibility for ProviderType.
// It returns Issuer if set, otherwise falls back to the deprecated ProviderType.
func (o *OAuthDetail) GetIssuer() Issuer {
	if o == nil {
		return ""
	}
	if o.Issuer != "" {
		return o.Issuer
	}
	// Backward compatibility: fall back to ProviderType
	return Issuer(o.ProviderType)
}

// Provider represents an AI model api key and provider configuration
type Provider struct {
	UUID          string   `json:"uuid"`
	Name          string   `json:"name"`
	APIBase       string   `json:"api_base"`
	APIStyle      APIStyle `json:"api_style"` // "openai" or "anthropic", defaults to "openai"
	Token         string   `json:"token"`     // API key for api_key auth type
	NoKeyRequired bool     `json:"no_key_required"`
	Enabled       bool     `json:"enabled"`
	ProxyURL      string   `json:"proxy_url"` // HTTP or SOCKS proxy URL (e.g., "http://localhost:7890" or "socks5://localhost:1080")
	// NOTE: there is deliberately no provider-level User-Agent override. The
	// outbound User-Agent is a request-path concern, not provider config: it is
	// decided by the request (rule/scenario custom_user_agent > inbound client
	// UA) on generic pass-through clients, and pinned by the vendor handshake on
	// specialized clients (Claude Code OAuth, Codex, Kimi, Gemini, Antigravity),
	// where the pin is decisive. See .design/user-agent.md.
	Timeout     int64    `json:"timeout,omitempty"`      // Request timeout in seconds (default: 1800 = 30 minutes)
	Tags        []string `json:"tags,omitempty"`         // Provider tags for categorization
	Models      []string `json:"models,omitempty"`       // Available models for this provider (cached)
	LastUpdated string   `json:"last_updated,omitempty"` // Last update timestamp

	// Dual-mode optional fields. Independent of APIBase/APIStyle.
	// When set, the dispatcher prefers the URL whose protocol natively matches
	// the inbound client request (no transform needed). Falls back to APIBase
	// + APIStyle when no dual URL is configured for the inbound style.
	APIBaseOpenAI    string `json:"api_base_openai,omitempty"`
	APIBaseAnthropic string `json:"api_base_anthropic,omitempty"`

	// Auth configuration
	AuthType     AuthType          `json:"auth_type"`               // api_key, oauth, vmodel, aws_sigv4, azure_key, gcp_sa
	OAuthDetail  *OAuthDetail      `json:"oauth_detail,omitempty"`  // OAuth credentials (only for oauth auth type)
	VModelDetail *VModelDetail     `json:"vmodel_detail,omitempty"` // Virtual-model config (only for vmodel auth type)
	Credential   *CredentialBundle `json:"credential,omitempty"`    // Multi-field credentials (only for multi-field auth types)
	Source       ProviderSource    `json:"source,omitempty"`        // "user" (default) or "builtin"

	// OpenAIEndpointMode declares which OpenAI endpoints this provider exposes.
	// Snapshotted from the provider's template at instantiation, or set on
	// OAuth completion. Routing reads this; users do not edit it
	// directly. See the OpenAIEndpointMode constants for semantics.
	OpenAIEndpointMode OpenAIEndpointMode `json:"openai_endpoint_mode,omitempty"`

	// Limits caps this account's concurrency / usage across every rule and
	// scope that routes to it. See .design/routing-limits.md.
	Limits *Limits `json:"limits,omitempty"`
}

// OpenAIEndpointMode declares this provider's support for the OpenAI Chat
// Completions and Responses APIs. The zero value defaults to Chat-only,
// which is the conservative assumption for the typical OpenAI-compatible
// vendor (most do not implement /responses).
type OpenAIEndpointMode string

const (
	EndpointModeUnknown OpenAIEndpointMode = ""

	// EndpointModeChat (the default) means the provider only exposes
	// /chat/completions. An incoming Responses request will be downgraded
	// to Chat if its features allow; otherwise the request is rejected.
	EndpointModeChat OpenAIEndpointMode = "chat"

	// EndpointModeResponses means the provider only exposes /responses
	// (e.g. Codex). All requests, including incoming Chat, route to
	// /responses; the response is converted back to the client's protocol.
	EndpointModeResponses OpenAIEndpointMode = "responses"

	// EndpointModeBoth means the provider implements both endpoints
	// (e.g. OpenAI proper for gpt-5 / o-series). The gateway mirrors the
	// client's incoming API so native semantics (reasoning blocks,
	// previous_response_id continuity, etc.) survive the round trip.
	EndpointModeBoth OpenAIEndpointMode = "both"
)

// OpenAIEndpointModeForIssuer returns the OpenAIEndpointMode that an OAuth
// provider should carry given its issuer. Codex exposes Responses only;
// Grok exposes both Chat and Responses. Other issuers default to Chat.
// Centralized so the OAuth web handler and the CLI flow agree on
// the same mapping and future issuer-specific defaults land in one place.
func OpenAIEndpointModeForIssuer(issuer Issuer) OpenAIEndpointMode {
	switch issuer {
	case IssuerCodex:
		return EndpointModeResponses
	case IssuerXAI:
		return EndpointModeBoth
	}
	return EndpointModeChat
}

// IsVirtual reports whether this provider is backed by the in-process vmodel
// service (reached over HTTP through the private vmodel:// listener) rather
// than a network upstream. Model listing and the provider UI use this; the
// dispatch path does not special-case it.
func (p *Provider) IsVirtual() bool {
	return p != nil && p.AuthType == AuthTypeVirtual
}

// The builtin Infer providers (.design/infer-extension.md §0): one per local
// engine, with fixed ids so rules that point at them survive the switch being
// turned off and on. Their APIBase is never dialled as a URL; the part after
// "infer://" names the engine.
const (
	InferEngineLlama = "llama"
	InferEngineMLX   = "mlx"

	InferLlamaUUID = "infer-llama"
	InferLlamaName = "tingly-infer-llama"
	InferLlamaBase = "infer://" + InferEngineLlama

	InferMLXUUID = "infer-mlx"
	InferMLXName = "tingly-infer-mlx"
	InferMLXBase = "infer://" + InferEngineMLX
)

// IsInfer reports whether this provider is dispatched to the in-process Infer
// engine instead of an HTTP client.
func (p *Provider) IsInfer() bool {
	return p != nil && strings.HasPrefix(p.APIBase, "infer://")
}

// InferEngine is the local engine an Infer provider serves ("llama", "mlx"),
// or "" for any other provider.
func (p *Provider) InferEngine() string {
	if !p.IsInfer() {
		return ""
	}
	return strings.TrimPrefix(p.APIBase, "infer://")
}

// IsBuiltin reports whether this provider was seeded by the system and is
// therefore protected from deletion/mutation.
func (p *Provider) IsBuiltin() bool {
	return p != nil && p.Source == ProviderSourceBuiltin
}

// ResolveStyle returns a provider with APIBase and APIStyle set to the best-fit
// endpoint for the given clientStyle. Returns p unchanged if no remapping is
// needed, otherwise returns a shallow clone so callers never mutate the
// original.
//
// Dual-mode providers (api_key auth with both APIBaseOpenAI and
// APIBaseAnthropic set) expose two base URLs for the same credentials.
// When clientStyle matches one of those URLs, it is selected and no
// protocol translation is required. When neither matches, the primary
// APIBase/APIStyle is kept, preserving backward-compatible behaviour for
// single-protocol providers.
func (p *Provider) ResolveStyle(clientStyle APIStyle) *Provider {
	if p == nil {
		return nil
	}
	baseURL, style := p.ResolveEndpoint(clientStyle)
	if baseURL == p.APIBase && style == p.APIStyle {
		return p
	}
	clone := *p
	clone.APIBase = baseURL
	clone.APIStyle = style
	return &clone
}

// HasDualURL reports whether the provider has a dual URL configured for
// the given inbound client style.
func (p *Provider) HasDualURL(clientStyle APIStyle) bool {
	if p == nil {
		return false
	}
	switch clientStyle {
	case APIStyleOpenAI:
		return p.APIBaseOpenAI != ""
	case APIStyleAnthropic:
		return p.APIBaseAnthropic != ""
	}
	return false
}

// IsDual reports whether the provider has BOTH dual URLs configured.
// OAuth providers are not dual unless their issuer's credential is a plain API
// key valid on both endpoints (see IssuerSupportsDual).
func (p *Provider) IsDual() bool {
	if p == nil || !p.dualEligible() {
		return false
	}
	return p.APIBaseOpenAI != "" && p.APIBaseAnthropic != ""
}

// dualEligible reports whether this provider's auth type allows dual URLs.
// A bearer minted by an OAuth issuer is normally scoped to one protocol
// endpoint, so OAuth providers are excluded — except for issuers whose
// "token" is really a static API key the vendor accepts on both endpoints.
func (p *Provider) dualEligible() bool {
	if p.AuthType != AuthTypeOAuth {
		return true
	}
	return IssuerSupportsDual(p.OAuthIssuer())
}

// IssuerSupportsDual reports whether an OAuth issuer's credential may drive
// a dual-URL provider. ZCode resolves the coding plan's api_key.secret, which
// api.z.ai / open.bigmodel.cn accept on both /api/anthropic and
// /api/coding/paas/v4; every other issuer's bearer is bound to one endpoint.
func IssuerSupportsDual(issuer Issuer) bool {
	anthropicBase, openaiBase := DualEndpoints(issuer)
	return anthropicBase != "" && openaiBase != ""
}

// ResolveEndpoint returns the (baseURL, providerStyle) pair to use for an
// inbound request whose client protocol is clientStyle. When a matching
// dual URL exists, it is preferred (so no protocol translation is needed).
// Otherwise the legacy APIBase + APIStyle pair is returned, preserving
// backward-compatible single-protocol behavior.
func (p *Provider) ResolveEndpoint(clientStyle APIStyle) (string, APIStyle) {
	if p == nil {
		return "", ""
	}
	if p.dualEligible() {
		switch clientStyle {
		case APIStyleOpenAI:
			if p.APIBaseOpenAI != "" {
				return p.APIBaseOpenAI, APIStyleOpenAI
			}
		case APIStyleAnthropic:
			if p.APIBaseAnthropic != "" {
				return p.APIBaseAnthropic, APIStyleAnthropic
			}
		}
	}
	return p.APIBase, p.APIStyle
}

// VModelSentinelToken satisfies the SDK's non-empty APIKey check for vmodel
// providers. It is sent to the private virtualserver listener, which ignores
// credentials; it never reaches a network upstream.
const VModelSentinelToken = "EMPTY"

// GetAccessToken returns the access token based on auth type
func (p *Provider) GetAccessToken() string {
	if p == nil {
		return ""
	}
	switch p.AuthType {
	case AuthTypeOAuth:
		if p.OAuthDetail != nil {
			return p.OAuthDetail.AccessToken
		}
	case AuthTypeVirtual:
		return VModelSentinelToken
	case AuthTypeAPIKey, "":
		// Default to api_key for backward compatibility
		return p.Token
	}
	return ""
}

// IsOAuth reports whether the provider authenticates via OAuth.
func (p *Provider) IsOAuth() bool {
	return p != nil && p.AuthType == AuthTypeOAuth
}

// IsAPIKey reports whether the provider authenticates with a plain token.
// An empty auth type means api_key for backward compatibility (see
// GetAccessToken).
func (p *Provider) IsAPIKey() bool {
	return p != nil && (p.AuthType == AuthTypeAPIKey || p.AuthType == "")
}

// OAuthIssuer returns the issuer of an OAuth provider, or "" for non-OAuth
// providers and OAuth rows without detail. Collapses the ubiquitous
// `AuthType == oauth && OAuthDetail != nil && GetIssuer() == X` compound into
// `OAuthIssuer() == X`.
func (p *Provider) OAuthIssuer() Issuer {
	if p != nil && p.AuthType == AuthTypeOAuth && p.OAuthDetail != nil {
		return p.OAuthDetail.GetIssuer()
	}
	return ""
}

// IsMultiFieldCredential reports whether the provider stores its credentials
// in Credential (a CredentialBundle) rather than the Token / OAuthDetail
// fields.
func (p *Provider) IsMultiFieldCredential() bool {
	return p != nil && p.AuthType.IsMultiFieldCredential()
}

// IsOAuthExpired checks if the OAuth token is expired (only valid for oauth auth type)
func (p *Provider) IsOAuthExpired() bool {
	if p == nil {
		return false
	}
	if p.AuthType == AuthTypeOAuth && p.OAuthDetail != nil {
		return p.OAuthDetail.IsExpired()
	}
	return false
}

// IsOAuthToken checks if the current access token is an OAuth token
// by detecting the sk-ant-oat prefix. This provides runtime detection
// independent of the AuthType field.
func (p *Provider) IsOAuthToken() bool {
	if p == nil {
		return false
	}
	token := p.GetAccessToken()
	if token == "" {
		return false
	}
	// Claude OAuth tokens start with sk-ant-oat
	const oAuthPrefix = "sk-ant-oat"
	if len(token) >= len(oAuthPrefix) {
		return token[:len(oAuthPrefix)] == oAuthPrefix
	}
	return false
}

// IsClaudeCodeProvider checks if this provider is using Claude Code OAuth
func (p *Provider) IsClaudeCodeProvider() bool {
	if p == nil {
		return false
	}
	if p.AuthType == AuthTypeOAuth && p.OAuthDetail != nil {
		return p.OAuthDetail.GetIssuer() == IssuerClaudeCode
	}
	return false
}

// IsCodexProvider checks if this provider is using Codex OAuth
func (p *Provider) IsCodexProvider() bool {
	if p == nil {
		return false
	}
	if p.AuthType == AuthTypeOAuth && p.OAuthDetail != nil {
		return p.OAuthDetail.GetIssuer() == IssuerCodex
	}
	if p.APIBase == CodexAPIBase {
		return true
	}
	return false
}
