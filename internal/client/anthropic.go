package client

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	anthropicOption "github.com/anthropics/anthropic-sdk-go/v2/option"
	anthropicstream "github.com/anthropics/anthropic-sdk-go/v2/packages/ssestream"
	"github.com/tingly-dev/tingly-box/internal/constant"

	"github.com/tingly-dev/tingly-box/ai"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// ClaudeCodeSystemHeader is a special system message for Claude Code OAuth subscriptions
const ClaudeCodeSystemHeader = "You are Claude Code, Anthropic's official CLI for Claude."
const ClaudeCodeSystemBody = "You are a file search specialist for Claude Code, Anthropic's official CLI for Claude. You excel at thoroughly navigating and exploring codebases.\n\n"

// AnthropicClientInterface defines the contract for Anthropic-compatible clients.
// Both AnthropicClient and ClaudeClient (for Claude Code OAuth) implement this interface.
type AnthropicClientInterface interface {
	// Core API methods
	MessagesNew(ctx context.Context, req *anthropic.MessageNewParams) (*anthropic.Message, error)
	MessagesNewStreaming(ctx context.Context, req *anthropic.MessageNewParams) *anthropicstream.Stream[anthropic.MessageStreamEventUnion]
	BetaMessagesNew(ctx context.Context, req *anthropic.BetaMessageNewParams) (*anthropic.BetaMessage, error)
	BetaMessagesNewStreaming(ctx context.Context, req *anthropic.BetaMessageNewParams) *anthropicstream.Stream[anthropic.BetaRawMessageStreamEventUnion]
	MessagesCountTokens(ctx context.Context, req *anthropic.MessageCountTokensParams) (*anthropic.MessageTokensCount, error)
	BetaMessagesCountTokens(ctx context.Context, req *anthropic.BetaMessageCountTokensParams) (*anthropic.BetaMessageTokensCount, error)

	// Utility methods
	ListModels(ctx context.Context) (*ModelListResult, error)
	Close() error
	GetProvider() *typ.Provider
	APIStyle() protocol.APIStyle
	Client() *anthropic.Client
}

// AnthropicClient wraps the Anthropic SDK client
type AnthropicClient struct {
	client     anthropic.Client
	provider   *typ.Provider
	debugMode  bool
	httpClient *http.Client
	// wire selects the API wire version (see AnthropicWire). WireV2 keeps the
	// SDK's default version header, authenticates with Authorization: Bearer,
	// skips the classic ?beta=true routing query, and strips the
	// temperature/top_p/top_k sampling extras the v2 wire rejects. WireV1
	// (2023-06-01) keeps every classic behavior unchanged.
	wire AnthropicWire
	// pinnedBetas are the anthropic-beta flags this client sends on every
	// request (the Claude Code fixed header). The send path gates the
	// Claude-Code-only body extras on them; generic clients leave it empty.
	pinnedBetas []string
	// forwardsInboundBetas marks a client whose transport replays inbound
	// anthropic-beta values (the generic api_key chain), so the send methods
	// tell the body gate about them (withForwardedBetas).
	forwardsInboundBetas bool
}

// NewAnthropicClient creates a new Anthropic client wrapper over the standard
// transport chain for its auth type.
func NewAnthropicClient(provider *typ.Provider, model string, sessionID typ.SessionID, extraOptions ...anthropicOption.RequestOption) (*AnthropicClient, error) {
	// Note: Claude Code OAuth providers never reach this constructor —
	// ClientPool.GetAnthropicClient routes them to NewClaudeClient. So the
	// transport here only ever serves generic Anthropic providers.
	var transport http.RoundTripper
	if provider.AuthType == typ.AuthTypeOAuth {
		// OAuth provider that is not Claude Code (the Claude Code issuer is
		// dispatched to NewClaudeClient upstream). Use a session-bound
		// transport so proxy_url is respected and env proxy is not inherited —
		// same guarantee as the non-OAuth path below.
		transport = createSessionBoundTransport(provider, sessionID)
	} else {
		// Generic non-OAuth Anthropic provider. The single ruleFlagTransport
		// resolves the same fixed UA precedence as the generic OpenAI client
		// (rule/scenario custom_user_agent > inbound client UA > SDK default)
		// and applies extra_headers on api_key providers. There is deliberately
		// no provider-level UA layer (see .design/user-agent.md). OAuth issuers
		// above keep their dedicated transport chain unchanged because
		// vendor-specific round-trippers pin the handshake UA themselves — that
		// pin is decisive and must not be overwritten by the rule or client UA.
		//
		// Use the transport pool instead of http.DefaultTransport so that env
		// proxy variables (HTTP_PROXY / HTTPS_PROXY) are not inherited when no
		// proxy is explicitly configured for the provider.
		transport = anthropicTransport(provider, model, sessionID)
	}
	c, err := newAnthropicClientWithTransport(provider, provider.APIBase, transport, WireV1, extraOptions...)
	if err != nil {
		return nil, err
	}
	c.forwardsInboundBetas = provider.IsAPIKey() // same gate as anthropicProviderTransportChain
	return c, nil
}

// NewAnthropicClientV2 creates the new-API-version (2026-10-21) variant of the
// Anthropic client wrapper. It shares the transport chain and lifecycle with
// the classic client but differs on the wire:
//   - no pinned anthropic-version header (SDK default 2026-10-21);
//   - Authorization: Bearer via the SDK's WithAPIKey instead of the classic
//     x-api-key header;
//   - no per-call ?beta=true query — the v2 API has no such routing.
//
// Intended for the official Anthropic API; third-party providers keep the
// classic client.
func NewAnthropicClientV2(provider *typ.Provider, model string, sessionID typ.SessionID, extraOptions ...anthropicOption.RequestOption) (*AnthropicClient, error) {
	// Same transport assembly as the classic client: the only differences
	// between the two variants are header/query/auth wire details, not
	// proxying, UA resolution or session binding.
	var transport http.RoundTripper
	if provider.AuthType == typ.AuthTypeOAuth {
		transport = createSessionBoundTransport(provider, sessionID)
	} else {
		transport = anthropicTransport(provider, model, sessionID)
	}
	c, err := newAnthropicClientWithTransport(provider, provider.APIBase, transport, WireV2, extraOptions...)
	if err != nil {
		return nil, err
	}
	c.forwardsInboundBetas = provider.IsAPIKey() // same gate as anthropicProviderTransportChain
	return c, nil
}

// anthropicBaseURL normalizes a provider APIBase for the Anthropic SDK, which
// appends /v1 itself.
func anthropicBaseURL(apiBase string) string {
	return strings.TrimSuffix(strings.TrimRight(apiBase, "/"), "/v1")
}

// newAnthropicClientWithTransport builds the SDK client for baseURL on an
// already assembled transport. Constructors that need a non-pooled base or a
// rewritten base URL (e.g. vmodel) call this directly. wire selects the API
// wire variant (see AnthropicWire; WireV2 is the new-API-version wire).
func newAnthropicClientWithTransport(provider *typ.Provider, baseURL string, transport http.RoundTripper, wire AnthropicWire, extraOptions ...anthropicOption.RequestOption) (*AnthropicClient, error) {
	options := []anthropicOption.RequestOption{
		// Provider credentials come only from the provider record; the gateway's
		// own ANTHROPIC_* environment must never be sent upstream.
		anthropicOption.WithoutEnvironmentDefaults(),
		anthropicOption.WithBaseURL(anthropicBaseURL(baseURL)),
		anthropicOption.WithMaxRetries(0), // Disable automatic retries for 429 errors in test environments
	}
	// The v2 SDK defaults to the 2026-10-21 API version, which drops
	// temperature/top_p/top_k; the classic ecosystem this gateway serves is on
	// the old version, so the classic client pins the header. The V2 wire
	// variant keeps the SDK's 2026-10-21 default instead.
	if wire == WireV1 {
		options = append(options,
			anthropicOption.WithHeader("anthropic-version", anthropicVersion))
	}
	// Multi-field credential providers (Bedrock / Vertex) carry no bearer token;
	// their cloud adapter option (appended last) installs its own auth. Setting
	// an empty key header would only plant a stray x-api-key header.
	if !provider.IsMultiFieldCredential() {
		if wire == WireV2 {
			// v2's WithAPIKey sends Authorization: Bearer — the new-API-version
			// auth shape. The classic branch below keeps x-api-key for the
			// 2023-06-01 ecosystem.
			options = append(options, anthropicOption.WithAPIKey(provider.GetAccessToken()))
		} else {
			// v2's WithAPIKey sends Authorization: Bearer; the classic ecosystem
			// this client serves (2023-06-01) expects x-api-key.
			options = append(options, anthropicOption.WithHeader("x-api-key", provider.GetAccessToken()))
		}
	}

	if isTrustedRouter(baseURL) {
		options = append(options, anthropicOption.WithHeader("X-Title", appTitle))
	}

	// context-1m is NOT injected here: it's a request-body/header concern
	// applied per-call in the Beta/Messages methods (withContext1MBeta /
	// context1MHeaderOpts) from the resolved rule flags (typ.GetRuleFlags), so
	// it reaches both this generic client and ClaudeClient without a dedicated
	// transport.
	httpClient := &http.Client{
		Transport: probeErrorBodyTransport{inner: transport},
	}
	options = append(options, anthropicOption.WithHTTPClient(httpClient))

	// MENTION: extra will be applied at last to confirm override
	options = append(options, extraOptions...)

	// MENTION: must set timeout, otherwise nonstream and stream may work badly
	timeout := time.Duration(provider.Timeout) * time.Second
	if provider.Timeout <= 0 {
		timeout = time.Duration(constant.DefaultRequestTimeout) * time.Second
	}
	options = append(options, anthropicOption.WithRequestTimeout(timeout))

	anthropicClient := anthropic.NewClient(options...)

	return &AnthropicClient{
		client:     anthropicClient,
		provider:   provider,
		httpClient: httpClient,
		wire:       wire,
	}, nil
}

// anthropicTransport builds the transport chain generic Anthropic providers
// use: pooled session-bound base (provider proxy_url honored, env proxy not
// inherited), rule-flag layer, advisor loopback stamp, logging. Shared with the
// Vertex path, which must rebuild this chain under its OAuth transport (see
// vertexAnthropicOptions).
func anthropicTransport(provider *typ.Provider, model string, sessionID typ.SessionID) http.RoundTripper {
	base := GetGlobalTransportPool().GetTransport(provider.UUID, model, provider.ProxyURL, ai.Issuer(""), sessionID)
	return anthropicProviderTransportChain(base, provider)
}

// ProviderType returns the provider type
func (c *AnthropicClient) APIStyle() protocol.APIStyle {
	return protocol.APIStyleAnthropic
}

// Close closes any resources held by the client
func (c *AnthropicClient) Close() error {
	if c.httpClient != nil && c.httpClient != http.DefaultClient {
		c.httpClient.CloseIdleConnections()
	}
	return nil
}

// Client returns the underlying Anthropic SDK client
func (c *AnthropicClient) Client() *anthropic.Client {
	return &c.client
}

// HttpClient returns the underlying HTTP client for passthrough/proxy operations
func (c *AnthropicClient) HttpClient() *http.Client {
	return c.httpClient
}

// withContext1MBeta appends Anthropic's context-1m beta to a beta request's
// Betas when the request's resolved rule flags carry Context1M (set by the
// gateway from the context_1m rule / [1m] alias). Deduped, so a client that
// already sent it is left untouched. The SDK serializes Betas into the
// anthropic-beta header via WithHeaderAdd *after* the client's base options, so
// this also reaches ClaudeClient — its static anthropic-beta header gets the
// value appended. Consumed at the SDK layer, not in a transport — see the
// ruleFlagTransport doc for why.
func withContext1MBeta(ctx context.Context, betas []anthropic.AnthropicBeta) []anthropic.AnthropicBeta {
	if !typ.GetRuleFlags(ctx).Context1M {
		return betas
	}
	if slices.Contains(betas, anthropic.AnthropicBetaContext1m2025_08_07) {
		return betas
	}
	return append(betas, anthropic.AnthropicBetaContext1m2025_08_07)
}

// context1MHeaderOpts carries the context-1m beta via the anthropic-beta header
// for the non-beta Messages API, whose params have no Betas field. No-op
// without the 1M flag.
func context1MHeaderOpts(ctx context.Context) []anthropicOption.RequestOption {
	if !typ.GetRuleFlags(ctx).Context1M {
		return nil
	}
	return []anthropicOption.RequestOption{anthropicOption.WithHeaderAdd("anthropic-beta", AnthropicContext1m)}
}

// MessagesNew creates a new message request
func (c *AnthropicClient) MessagesNew(ctx context.Context, req *anthropic.MessageNewParams) (*anthropic.Message, error) {
	ctx = c.withForwardedBetas(ctx)
	c.stripSamplingExtrasV2(req)
	c.gateClaudeCodeMessageExtras(ctx, req)
	return c.client.Messages.New(ctx, *req, context1MHeaderOpts(ctx)...)
}

// MessagesNewStreaming creates a new streaming message request
func (c *AnthropicClient) MessagesNewStreaming(ctx context.Context, req *anthropic.MessageNewParams) *anthropicstream.Stream[anthropic.MessageStreamEventUnion] {
	ctx = c.withForwardedBetas(ctx)
	c.stripSamplingExtrasV2(req)
	c.gateClaudeCodeMessageExtras(ctx, req)
	return c.client.Messages.NewStreaming(ctx, *req, context1MHeaderOpts(ctx)...)
}

// MessagesCountTokens counts tokens for a message request
func (c *AnthropicClient) MessagesCountTokens(ctx context.Context, req *anthropic.MessageCountTokensParams) (*anthropic.MessageTokensCount, error) {
	ctx = c.withForwardedBetas(ctx)
	c.gateClaudeCodeMessageCountTokensExtras(ctx, req)
	return c.client.Messages.CountTokens(ctx, *req, context1MHeaderOpts(ctx)...)
}

// betaQuery keeps the classic beta egress wire shape. The v1 SDK carried
// ?beta=true on beta endpoints (the v2 SDK does not); Anthropic's official
// API ignores it, but some compatible providers route on it.
func betaQuery() anthropicOption.RequestOption {
	return anthropicOption.WithQuery("beta", "true")
}

func (c *AnthropicClient) BetaMessagesCountTokens(ctx context.Context, req *anthropic.BetaMessageCountTokensParams) (*anthropic.BetaMessageTokensCount, error) {
	ctx = c.withForwardedBetas(ctx)
	req.Betas = withContext1MBeta(ctx, req.Betas)
	c.gateClaudeCodeCountTokensExtras(ctx, req)
	betaOpts := []anthropicOption.RequestOption{betaQuery()}
	if c.wire == WireV2 {
		// V2 API has no ?beta=true routing; drop the classic query.
		betaOpts = nil
	}
	return c.client.Beta.Messages.CountTokens(ctx, *req, betaOpts...)
}

// BetaMessagesNew creates a new beta message request
func (c *AnthropicClient) BetaMessagesNew(ctx context.Context, req *anthropic.BetaMessageNewParams) (*anthropic.BetaMessage, error) {
	ctx = c.withForwardedBetas(ctx)
	req.Betas = withContext1MBeta(ctx, req.Betas)
	betaOpts := []anthropicOption.RequestOption{betaQuery()}
	if c.wire == WireV2 {
		// V2 API has no ?beta=true routing; drop the classic query.
		betaOpts = nil
	}
	c.stripSamplingExtrasV2(req)
	c.gateClaudeCodeBodyExtras(ctx, req)
	return c.client.Beta.Messages.New(ctx, *req, betaOpts...)
}

// BetaMessagesNewStreaming creates a new beta streaming message request
func (c *AnthropicClient) BetaMessagesNewStreaming(ctx context.Context, req *anthropic.BetaMessageNewParams) *anthropicstream.Stream[anthropic.BetaRawMessageStreamEventUnion] {
	ctx = c.withForwardedBetas(ctx)
	req.Betas = withContext1MBeta(ctx, req.Betas)
	betaOpts := []anthropicOption.RequestOption{betaQuery()}
	if c.wire == WireV2 {
		// V2 API has no ?beta=true routing; drop the classic query.
		betaOpts = nil
	}
	c.stripSamplingExtrasV2(req)
	c.gateClaudeCodeBodyExtras(ctx, req)
	return c.client.Beta.Messages.NewStreaming(ctx, *req, betaOpts...)
}

// withForwardedBetas records, for the body gate, the inbound betas the
// transport will add to anthropic-beta at RoundTrip time: a field whose beta is
// forwarded must survive the gate. No-op on clients that do not forward, and
// when a rule's extra_headers replaces anthropic-beta (the inbound values never
// reach the wire then).
func (c *AnthropicClient) withForwardedBetas(ctx context.Context) context.Context {
	if !c.forwardsInboundBetas {
		return ctx
	}
	for name := range typ.GetRuleFlags(ctx).ExtraHeaders {
		if strings.EqualFold(name, "anthropic-beta") {
			return ctx
		}
	}
	return typ.WithForwardedAnthropicBetas(ctx, allowlistedBetas(typ.GetAnthropicInboundHeaders(ctx).Betas))
}

// gateClaudeCodeBodyExtras strips the gateway-only and beta-gated body members
// a broad decode could keep, replaying a gated member only when this request
// actually carries its beta, and clears the v2-typed members without their
// beta. The native Claude Code profile does this itself with its composed
// header; every other path — the legacy Claude client, generic Anthropic API-key
// providers, Bedrock/Vertex — lands here, so no field outlives its beta on any
// upstream.
func (c *AnthropicClient) gateClaudeCodeBodyExtras(ctx context.Context, req *anthropic.BetaMessageNewParams) {
	applyClaudeCodeBodyExtras(req, typ.GetClaudeCodeClientHints(ctx).BodyExtras, c.sentClaudeCodeBetas(ctx, req.Betas))
}

// gateClaudeCodeMessageExtras is the v1-Messages counterpart; its params carry
// no Betas field, so the final header is the pinned flags plus context-1m and
// anything the transport will forward.
func (c *AnthropicClient) gateClaudeCodeMessageExtras(ctx context.Context, req *anthropic.MessageNewParams) {
	betas := append([]string{}, c.pinnedBetas...)
	if typ.GetRuleFlags(ctx).Context1M {
		betas = append(betas, AnthropicContext1m)
	}
	betas = append(betas, typ.GetForwardedAnthropicBetas(ctx)...)
	applyClaudeCodeMessageExtras(req, typ.GetClaudeCodeClientHints(ctx).BodyExtras, betas)
}

// gateClaudeCodeCountTokensExtras is the count_tokens counterpart.
func (c *AnthropicClient) gateClaudeCodeCountTokensExtras(ctx context.Context, req *anthropic.BetaMessageCountTokensParams) {
	applyClaudeCodeCountTokensExtras(req, typ.GetClaudeCodeClientHints(ctx).BodyExtras, c.sentClaudeCodeBetas(ctx, req.Betas))
}

// gateClaudeCodeMessageCountTokensExtras is the v1 count_tokens counterpart.
func (c *AnthropicClient) gateClaudeCodeMessageCountTokensExtras(ctx context.Context, req *anthropic.MessageCountTokensParams) {
	betas := append([]string{}, c.pinnedBetas...)
	if typ.GetRuleFlags(ctx).Context1M {
		betas = append(betas, AnthropicContext1m)
	}
	betas = append(betas, typ.GetForwardedAnthropicBetas(ctx)...)
	applyClaudeCodeMessageCountTokensExtras(req, typ.GetClaudeCodeClientHints(ctx).BodyExtras, betas)
}

// sentClaudeCodeBetas is the beta set a request will carry in its
// anthropic-beta header: the client's pinned flags, the per-request ones, and
// the ones the transport will add (ForwardedAnthropicBetas, e.g. #3201's
// inbound allowlist). The body gate must see the transport's too: a field whose
// beta is added after the gate would otherwise be stripped.
func (c *AnthropicClient) sentClaudeCodeBetas(ctx context.Context, reqBetas []anthropic.AnthropicBeta) []string {
	betas := make([]string, 0, len(c.pinnedBetas)+len(reqBetas))
	betas = append(betas, c.pinnedBetas...)
	for _, b := range reqBetas {
		betas = append(betas, string(b))
	}
	return append(betas, typ.GetForwardedAnthropicBetas(ctx)...)
}

// stripSamplingExtrasV2 drops temperature / top_p / top_k from the request's
// extra fields on the V2 wire. The decode wrappers restore those sampling
// params into extras (protocol.RestoreSamplingExtras) so the classic
// 2023-06-01 wire still carries them; the 2026-10-21 wire rejects them
// outright, so the V2 client must not send them. No-op on the classic client.
func (c *AnthropicClient) stripSamplingExtrasV2(req interface {
	ExtraFields() map[string]any
	SetExtraFields(map[string]any)
}) {
	if c.wire == WireV1 {
		return
	}
	stripSamplingExtras(req)
}

// stripSamplingExtras is the unconditional form of stripSamplingExtrasV2, for
// callers that already know they are on the V2 wire (e.g. ClaudeClientV2's
// Guard entry points). See stripSamplingExtrasV2 for why this exists.
func stripSamplingExtras(req interface {
	ExtraFields() map[string]any
	SetExtraFields(map[string]any)
}) {
	extras := req.ExtraFields()
	if len(extras) == 0 {
		return
	}
	stripped := make(map[string]any, len(extras))
	for k, v := range extras {
		switch k {
		case "temperature", "top_p", "top_k":
			continue
		}
		stripped[k] = v
	}
	req.SetExtraFields(stripped)
}

// GetProvider returns the provider for this client
func (c *AnthropicClient) GetProvider() *typ.Provider {
	return c.provider
}

// ListModels returns the list of available models from the Anthropic API
func (c *AnthropicClient) ListModels(ctx context.Context) (*ModelListResult, error) {
	// Bedrock / Vertex expose only the messages endpoint, not the Anthropic
	// /v1/models list; use the template model list instead.
	if c.provider.IsMultiFieldCredential() {
		return nil, &ErrModelsEndpointNotSupported{
			Provider: c.provider.Name,
			Reason:   "cloud-credential providers use template model lists",
		}
	}
	res, err := c.client.Models.List(ctx, anthropic.ModelListParams{})
	if err != nil {
		return nil, err
	}

	var models []string
	for _, model := range res.Data {
		models = append(models, model.ID)
	}

	if len(models) == 0 {
		return &ModelListResult{Raw: res}, fmt.Errorf("no models found in provider response")
	}

	return &ModelListResult{Models: models, Raw: res}, nil
}
