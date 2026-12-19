package client

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	anthropicOption "github.com/anthropics/anthropic-sdk-go/v2/option"
	anthropicstream "github.com/anthropics/anthropic-sdk-go/v2/packages/ssestream"
	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/internal/catalog"
	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/protocol/metaid"
	"github.com/tingly-dev/tingly-box/internal/protocol/msgparam"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// guard
var _ AnthropicClientInterface = (*ClaudeClient)(nil)

// ClaudeClient wraps AnthropicClient with Claude Code OAuth-specific behaviors.
// It creates an Anthropic SDK client directly with Claude Code headers and middleware,
// then embeds it for delegation.
//
// Claude Code (Claude Code OAuth) limitations:
// - Does NOT support /models endpoint (returns 404)
// - Requires special headers (applied via SDK options)
// - Requires tool prefix stripping (applied via middleware)
type ClaudeClient struct {
	*AnthropicClient
	native bool // claude_code_version selects the native profile (claude_version.go)
	// The wire variant lives on the embedded AnthropicClient (c.wire). WireV2,
	// built by NewClaudeClientV2: SDK-default version header, Bearer auth for
	// every credential shape, sampling extras stripped. Selection is held back —
	// see TODO(v2-rollout) in pool.go.
}

// NewClaudeClient creates a new Claude client wrapper.
// It builds an Anthropic SDK client with Claude Code specific headers and middleware,
// then wraps it in an AnthropicClient for delegation.
//
// ctx is the inbound request context: the pool constructs a client per request,
// so per-request flags resolved here (the claude_org_id rule flag via
// typ.GetRuleFlags) are correctly scoped to the request being served.
func NewClaudeClient(ctx context.Context, provider *typ.Provider, model string, sessionID typ.SessionID) (*ClaudeClient, error) {
	return newClaudeClientWithWire(ctx, provider, model, sessionID, WireV1)
}

// NewClaudeClientV2 creates the new-API-version (2026-10-21) variant of the
// Claude Code client wrapper, mirroring NewAnthropicClientV2 on the generic
// side. Differences from the classic NewClaudeClient wire:
//   - no pinned anthropic-version header — the SDK default (2026-10-21) stands;
//   - Authorization: Bearer for every credential shape (the v2 auth semantics;
//     the classic client sends x-api-key for non-OAuth tokens);
//   - temperature/top_p/top_k extras are stripped per-request (the 2026-10-21
//     wire rejects them).
//
// Everything else — Claude Code headers, beta signals, CCH middleware, session
// transport, tool-name remapping — is identical. The ?beta=true query is KEPT
// on this variant (see the comment at the WithQuery call in
// newClaudeClientWithWire).
//
// Implemented and unit-tested but NOT selected anywhere yet: the pool still
// routes Claude Code providers to NewClaudeClient. TODO(v2-rollout): see the
// Claude Code branch in pool.go GetAnthropicClient.
func NewClaudeClientV2(ctx context.Context, provider *typ.Provider, model string, sessionID typ.SessionID) (*ClaudeClient, error) {
	return newClaudeClientWithWire(ctx, provider, model, sessionID, WireV2)
}

// newClaudeClientWithWire builds the Claude client wrapper for the given wire
// variant (see NewClaudeClientV2 for what WireV2 changes).
func newClaudeClientWithWire(ctx context.Context, provider *typ.Provider, model string, sessionID typ.SessionID, wire AnthropicWire) (*ClaudeClient, error) {
	logrus.Debug("creating claude-client")

	apiBase := anthropicBaseURL(provider.APIBase)

	// Build base SDK options
	options := []anthropicOption.RequestOption{
		// The gateway's own ANTHROPIC_* environment must never be sent upstream.
		anthropicOption.WithoutEnvironmentDefaults(),
		anthropicOption.WithBaseURL(apiBase),
		anthropicOption.WithMaxRetries(0), // Disable automatic retries for 429 errors
	}

	// Check if this is an OAuth token
	isOAuthToken := IsClaudeOAuthToken(provider.GetAccessToken())

	// Apply Claude Code specific headers
	options = applyClaudeCodeHeaders(options, provider, sessionID.Value, isOAuthToken, typ.GetRuleFlags(ctx).ClaudeOrgID, wire)

	nativeVersion := claudeCodeNativeVersion(ctx)
	native := nativeVersion != ""
	if native {
		options = applyNativeClaudeCodeHeaders(options, nativeVersion, model, isOAuthToken)
	}

	// Keep ?beta=true on BOTH wire variants (classic and V2). Unlike the
	// generic Anthropic client — where the query is a classic-SDK egress
	// artifact that the v2 API drops (betaQuery in anthropic.go) — here it is
	// part of the Claude Code OAuth endpoint wire itself: the real claude-cli
	// sends /v1/messages?beta=true on OAuth traffic and Anthropic fingerprints
	// OAuth requests (see claudeCodeAllowedUpstreamBetas in
	// claude_round_tripper.go), so dropping it would change the request shape
	// the endpoint expects. WithQuery overwrites, so it stays a single value.
	options = append(options, anthropicOption.WithQuery("beta", "true"))

	// MENTION: must set timeout, otherwise nonstream and stream may work badly
	timeout := time.Duration(provider.Timeout) * time.Second
	if provider.Timeout <= 0 {
		timeout = time.Duration(constant.DefaultRequestTimeout) * time.Second
	}
	options = append(options, anthropicOption.WithRequestTimeout(timeout))

	// Session-bound pool transport, like the other vendor OAuth clients: it
	// honors provider.ProxyURL and does not inherit HTTP(S)_PROXY (the SDK's
	// default client would). No ruleFlagTransport, so the Claude Code UA
	// above stays decisive (.design/user-agent.md).
	httpClient := &http.Client{
		Transport: &claudeObservingTransport{
			next:     wrapWithLogging(createSessionBoundTransport(provider, sessionID), provider),
			provider: provider,
		},
	}
	options = append(options, anthropicOption.WithHTTPClient(httpClient))

	// Create SDK client
	anthropicClient := anthropic.NewClient(options...)

	// Wrap in AnthropicClient base
	base := &AnthropicClient{
		client:     anthropicClient,
		provider:   provider,
		httpClient: httpClient,
		wire:       wire,
		// The send path gates the Claude-Code-only body extras on the betas the
		// request will actually carry; this client pins the static header.
		// The native profile composes its own header per request and bypasses
		// the shared send path, so the value only matters for the legacy one.
		pinnedBetas: strings.Split(claudeCodeHeaderBetas(), ","),
	}

	return &ClaudeClient{AnthropicClient: base, native: native}, nil
}

// claudeCodeHeaderBetas is the static anthropic-beta value every Claude Code
// request carries (anthropicBeta plus the trailing oauth flag).
func claudeCodeHeaderBetas() string {
	baseBetas := strings.TrimRight(anthropicBeta, ",")
	// Ensure oauth is always present at the end
	if !strings.Contains(baseBetas, "oauth") {
		baseBetas = strings.TrimRight(baseBetas, ",")
		baseBetas = fmt.Sprintf("%s,%s", baseBetas, anthropicOAuthBeta)
	}
	return baseBetas
}

// applyClaudeCodeHeaders applies Claude Code specific headers via SDK options.
// orgOverride, when non-empty, replaces the login-time organization as the
// anthropic-organization-id value (the claude_org_id rule flag). wire
// selects the new-API-version header/auth shape (see NewClaudeClientV2).
func applyClaudeCodeHeaders(options []anthropicOption.RequestOption, provider *typ.Provider, sessionID string, isOAuthToken bool, orgOverride string, wire AnthropicWire) []anthropicOption.RequestOption {
	// Build beta header with all required flags
	baseBetas := claudeCodeHeaderBetas()

	// Auth header. OAuth tokens are always Bearer; a plain API key follows the
	// wire variant: x-api-key on the classic 2023-06-01 wire, Authorization
	// Bearer on the v2 wire (matching NewAnthropicClientV2).
	if isOAuthToken || wire == WireV2 {
		options = append(options, anthropicOption.WithHeader("Authorization", "Bearer "+provider.GetAccessToken()))
	} else {
		options = append(options, anthropicOption.WithHeader("x-api-key", provider.GetAccessToken()))
	}

	// Claude Code specific headers. anthropic-version is pinned only on the
	// classic wire; the v2 variant keeps the SDK default (2026-10-21).
	if wire == WireV1 {
		options = append(options, anthropicOption.WithHeader("anthropic-version", anthropicVersion))
	}
	options = append(options,
		anthropicOption.WithHeader("accept", acceptHeader),
		anthropicOption.WithHeader("anthropic-beta", baseBetas),
		anthropicOption.WithHeader("anthropic-dangerous-direct-browser-access", anthropicDangerousDirectBrowserAccess),
		anthropicOption.WithHeader("user-agent", claudeCLIUserAgent),
		anthropicOption.WithHeader("x-app", claudeXApp),
		anthropicOption.WithHeader("x-stainless-helper-method", stainlessHelperMethod),
		anthropicOption.WithHeader("x-stainless-retry-count", stainlessRetryCount),
		anthropicOption.WithHeader("x-stainless-runtime-version", stainlessRuntimeVersion),
		anthropicOption.WithHeader("x-stainless-package-version", stainlessPackageVersion),
		anthropicOption.WithHeader("x-stainless-runtime", stainlessRuntime),
		anthropicOption.WithHeader("x-stainless-lang", stainlessLang),
		anthropicOption.WithHeader("x-stainless-arch", stainlessArch()),
		anthropicOption.WithHeader("x-stainless-os", stainlessOS()),
		anthropicOption.WithHeader("x-stainless-timeout", stainlessTimeout),
	)

	// Organization attribution is opt-in via the claude_org_id rule flag:
	// unset (empty) attaches no organization header — the classic default;
	// "auto" attributes the request to the organization the OAuth token was
	// issued for (login-time capture), which org-bound entitlements (e.g.
	// Cyber Verification) rely on; any other value attributes the request to
	// that organization instead.
	var orgID string
	switch orgOverride {
	case "":
		// default: no organization header
	case typ.ClaudeOrgIDAuto:
		orgID = provider.OAuthDetail.GetExtraFieldString("organization_id")
	default:
		orgID = orgOverride
	}
	if orgID != "" {
		options = append(options, anthropicOption.WithHeader("anthropic-organization-id", orgID))
	}

	return options
}

// ===================================================================
// ClaudeClient interface methods
// ===================================================================

// ListModels returns the list of available models.
func (c *ClaudeClient) ListModels(ctx context.Context) (*ModelListResult, error) {
	return c.AnthropicClient.ListModels(ctx)
}

func (c *ClaudeClient) Guard(ctx context.Context, req *anthropic.MessageNewParams) (*AnthropicClient, map[string]string) {
	// The v2 wire rejects temperature/top_p/top_k; drop the extras up front so
	// both the native direct call and the delegated base call are covered.
	if c.wire == WireV2 {
		stripSamplingExtras(req)
	}
	// Apply thinking transformation for Claude Code OAuth. Thinking can be expressed
	// either through the thinking union (enabled/adaptive/disabled) or through
	// output_config.effort (the effort-based adaptive thinking used by newer models).
	// Only default to disabled when the client specified neither, otherwise we would
	// silently turn off effort-based thinking the client explicitly requested.
	// Mandatory-thinking models (catalog `mandatory`) reject thinking.type.disabled.
	model := req.Model
	thinkingSet := req.Thinking.OfEnabled != nil || req.Thinking.OfAdaptive != nil || req.Thinking.OfDisabled != nil

	if caps, _ := catalog.LookupClaudeThinkingCaps(model); caps.ThinkingMandatory {
		// Keep a client-supplied adaptive config (e.g. its display setting).
		if req.Thinking.OfAdaptive == nil {
			req.Thinking = anthropic.ThinkingConfigParamUnion{OfAdaptive: &anthropic.ThinkingConfigAdaptiveParam{}}
		}
	} else {
		if !thinkingSet && req.OutputConfig.Effort == "" {
			req.Thinking = anthropic.ThinkingConfigParamUnion{OfDisabled: &anthropic.ThinkingConfigDisabledParam{}}
		}
	}

	// Remap tool names towards Claude Code spelling (see claude_tool_names.go)
	reverseMap := remapRequestToolNames(req)

	// Inject session ID from metadata
	meta := metaid.ParseMetadataUserID(req.Metadata.UserID.String())
	if meta == nil {
		panic("invalid metadata")
	}
	options := append(c.AnthropicClient.Client().Options, anthropicOption.WithHeader("X-Claude-Code-Session-Id", meta.SessionID))
	if c.native {
		options = append(options, c.nativeRequestOptions(ctx, v1ClaudeBetaSignals(ctx, req, c.isOAuth()))...)
	}
	// Streaming responses bypass restoreToolNamesInMessage, so undo the rename
	// on the wire instead. No-op for non-streaming responses.
	if len(reverseMap) > 0 {
		options = append(options, anthropicOption.WithMiddleware(restoreToolNamesMiddleware(reverseMap)))
	}
	logrus.WithContext(ctx).Debugf("session: %s", meta.SessionID)
	logrus.WithContext(ctx).Debugf("metadata: %s", req.Metadata.UserID)

	// Create SDK client
	anthropicClient := anthropic.NewClient(options...)

	// Wrap in AnthropicClient base; carry the wire variant and the pinned beta
	// header so the delegated methods (BetaMessagesNew etc.) keep the same wire
	// behavior and gate the body extras on the same betas.
	base := &AnthropicClient{
		client:      anthropicClient,
		provider:    c.AnthropicClient.provider,
		wire:        c.wire,
		pinnedBetas: c.pinnedBetas,
	}

	return base, reverseMap
}

func (c *ClaudeClient) GuardBeta(ctx context.Context, req *anthropic.BetaMessageNewParams) (*AnthropicClient, map[string]string) {
	// The v2 wire rejects temperature/top_p/top_k; drop the extras up front so
	// both the native direct call and the delegated base call are covered.
	if c.wire == WireV2 {
		stripSamplingExtras(req)
	}
	// Apply thinking transformation for Claude Code OAuth. Thinking can be expressed
	// either through the thinking union (enabled/adaptive/disabled) or through
	// output_config.effort (the effort-based adaptive thinking used by newer models).
	// Only default to disabled when the client specified neither, otherwise we would
	// silently turn off effort-based thinking the client explicitly requested.
	// Mandatory-thinking models (catalog `mandatory`) reject thinking.type.disabled.
	model := string(req.Model)
	effortSet := req.OutputConfig.Effort != ""
	thinkingSet := req.Thinking.OfEnabled != nil || req.Thinking.OfAdaptive != nil || req.Thinking.OfDisabled != nil

	if caps, _ := catalog.LookupClaudeThinkingCaps(model); caps.ThinkingMandatory {
		// Keep a client-supplied adaptive config (e.g. its display setting).
		if req.Thinking.OfAdaptive == nil {
			req.Thinking = anthropic.BetaThinkingConfigParamUnion{OfAdaptive: &anthropic.BetaThinkingConfigAdaptiveParam{}}
		}
	} else {
		if !thinkingSet && !effortSet {
			req.Thinking = anthropic.BetaThinkingConfigParamUnion{OfDisabled: &anthropic.BetaThinkingConfigDisabledParam{}}
		}
	}

	// clear_thinking_20251015 is only valid when thinking is enabled or adaptive;
	// effort-based thinking counts as adaptive. An explicit disabled config wins even
	// if effort is also present. Drop the edit otherwise, since Anthropic rejects it
	// with "clear_thinking_20251015 requires `thinking` to be enabled or adaptive" —
	// which is what newer Claude Code clients hit when we force thinking off.
	thinkingActive := req.Thinking.OfDisabled == nil &&
		(req.Thinking.OfEnabled != nil || req.Thinking.OfAdaptive != nil || effortSet)
	if !thinkingActive {
		stripBetaClearThinkingEdit(req)
	}

	// Remap tool names towards Claude Code spelling (see claude_tool_names.go)
	reverseMap := remapBetaRequestToolNames(req)

	// Inject session ID from metadata
	meta := metaid.ParseMetadataUserID(req.Metadata.UserID.String())
	if meta == nil {
		panic("invalid metadata")
	}
	options := append(c.AnthropicClient.Client().Options, anthropicOption.WithHeader("X-Claude-Code-Session-Id", meta.SessionID))
	if c.native {
		sig := betaClaudeBetaSignals(ctx, req, c.isOAuth())
		options = append(options, c.nativeRequestOptions(ctx, sig)...)
		applyClaudeCodeBodyExtras(req, typ.GetClaudeCodeClientHints(ctx).BodyExtras, composeClaudeCodeBetas(sig))
		req.Betas = nil // the composed header is complete; avoid a second value
	}
	// Streaming responses bypass restoreBetaToolNamesInMessage, so undo the
	// rename on the wire instead. No-op for non-streaming responses.
	if len(reverseMap) > 0 {
		options = append(options, anthropicOption.WithMiddleware(restoreToolNamesMiddleware(reverseMap)))
	}
	logrus.WithContext(ctx).Debugf("session: %s", meta.SessionID)
	logrus.WithContext(ctx).Debugf("metadata: %s", req.Metadata.UserID)

	// Create SDK client
	anthropicClient := anthropic.NewClient(options...)

	// Wrap in AnthropicClient base; carry the wire variant and the pinned beta
	// header so the delegated methods (BetaMessagesNew etc.) keep the same wire
	// behavior and gate the body extras on the same betas.
	base := &AnthropicClient{
		client:      anthropicClient,
		provider:    c.AnthropicClient.provider,
		wire:        c.wire,
		pinnedBetas: c.pinnedBetas,
	}
	return base, reverseMap
}

// On the native profile the calls below bypass AnthropicClient's wrappers,
// which would append context-1m as a second anthropic-beta value.

// MessagesNew creates a new message request.
func (c *ClaudeClient) MessagesNew(ctx context.Context, req *anthropic.MessageNewParams) (*anthropic.Message, error) {
	guard, reverseMap := c.Guard(ctx, req)
	var msg *anthropic.Message
	var err error
	if c.native {
		msg, err = guard.client.Messages.New(ctx, *req)
	} else {
		msg, err = guard.MessagesNew(ctx, req)
	}
	if err != nil {
		return nil, err
	}
	restoreToolNamesInMessage(msg, reverseMap)
	return msg, nil
}

// MessagesNewStreaming creates a new streaming message request.
func (c *ClaudeClient) MessagesNewStreaming(ctx context.Context, req *anthropic.MessageNewParams) *anthropicstream.Stream[anthropic.MessageStreamEventUnion] {
	guard, _ := c.Guard(ctx, req)
	if c.native {
		return guard.client.Messages.NewStreaming(ctx, *req)
	}
	return guard.MessagesNewStreaming(ctx, req)
}

// BetaMessagesNew creates a new beta message request.
func (c *ClaudeClient) BetaMessagesNew(ctx context.Context, req *anthropic.BetaMessageNewParams) (*anthropic.BetaMessage, error) {
	guard, reverseMap := c.GuardBeta(ctx, req)
	var msg *anthropic.BetaMessage
	var err error
	if c.native {
		msg, err = guard.client.Beta.Messages.New(ctx, *req)
	} else {
		msg, err = guard.BetaMessagesNew(ctx, req)
	}
	if err != nil {
		return nil, err
	}
	restoreBetaToolNamesInMessage(msg, reverseMap)
	return msg, nil
}

// BetaMessagesNewStreaming creates a new beta streaming message request.
func (c *ClaudeClient) BetaMessagesNewStreaming(ctx context.Context, req *anthropic.BetaMessageNewParams) *anthropicstream.Stream[anthropic.BetaRawMessageStreamEventUnion] {
	guard, _ := c.GuardBeta(ctx, req)
	if c.native {
		return guard.client.Beta.Messages.NewStreaming(ctx, *req)
	}
	return guard.BetaMessagesNewStreaming(ctx, req)
}

// MessagesCountTokens counts tokens for a message request.
func (c *ClaudeClient) MessagesCountTokens(ctx context.Context, req *anthropic.MessageCountTokensParams) (*anthropic.MessageTokensCount, error) {
	if c.native {
		client := c.nativeCountTokensClient(ctx, string(req.Model))
		applyClaudeCodeMessageCountTokensExtras(req, typ.GetClaudeCodeClientHints(ctx).BodyExtras, c.nativeCountTokenBetas(ctx, string(req.Model)))
		return client.Messages.CountTokens(ctx, *req)
	}
	return c.AnthropicClient.MessagesCountTokens(ctx, req)
}

// BetaMessagesCountTokens counts tokens for a beta message request.
func (c *ClaudeClient) BetaMessagesCountTokens(ctx context.Context, req *anthropic.BetaMessageCountTokensParams) (*anthropic.BetaMessageTokensCount, error) {
	if c.native {
		client := c.nativeCountTokensClient(ctx, string(req.Model))
		req.Betas = nil
		applyClaudeCodeCountTokensExtras(req, typ.GetClaudeCodeClientHints(ctx).BodyExtras, c.nativeCountTokenBetas(ctx, string(req.Model)))
		return client.Beta.Messages.CountTokens(ctx, *req)
	}
	return c.AnthropicClient.BetaMessagesCountTokens(ctx, req)
}

// Close closes any resources held by the client.
func (c *ClaudeClient) Close() error {
	return c.AnthropicClient.Close()
}

// GetProvider returns the provider for this client.
func (c *ClaudeClient) GetProvider() *typ.Provider {
	return c.AnthropicClient.GetProvider()
}

// APIStyle returns the API style.
func (c *ClaudeClient) APIStyle() protocol.APIStyle {
	return c.AnthropicClient.APIStyle()
}

// Client returns the underlying Anthropic SDK client.
func (c *ClaudeClient) Client() *anthropic.Client {
	return c.AnthropicClient.Client()
}

// stripBetaClearThinkingEdit removes any clear_thinking_20251015 context-management
// edit from the request. The Anthropic API rejects this edit type when thinking is not
// enabled or adaptive, so it must be dropped whenever thinking is disabled — otherwise
// Claude Code OAuth traffic that ships the edit (while we force thinking off) fails with
// "clear_thinking_20251015 requires `thinking` to be enabled or adaptive".
func stripBetaClearThinkingEdit(req *anthropic.BetaMessageNewParams) {
	edits := req.ContextManagement.Edits
	if len(edits) == 0 {
		return
	}
	filtered := make([]anthropic.BetaContextManagementConfigEditUnionParam, 0, len(edits))
	for _, edit := range edits {
		if edit.OfClearThinking20251015 != nil {
			continue
		}
		filtered = append(filtered, edit)
	}
	req.ContextManagement.Edits = filtered
}

// remapRequestToolNames renames tool names in-place to their Claude Code
// equivalents. Returns a reverse map (outbound → original) for restoring names
// in the response.
//
// The plan is computed once from req.Tools and then applied to every site in
// the request that has to agree with it: the tool definitions, an explicit
// tool_choice pin, and the tool_use blocks of prior assistant turns. Folding a
// site independently would be wrong — planToolRenames deliberately skips a
// rename whose target collides with another tool in the same request, so an
// independent fold could pin tool_choice to a name that is not in tools[], or
// to a different tool that happens to own it.
func remapRequestToolNames(req *anthropic.MessageNewParams) map[string]string {
	if req == nil {
		return nil
	}
	names := make([]string, 0, len(req.Tools))
	for i := range req.Tools {
		if t := req.Tools[i].OfTool; t != nil {
			names = append(names, t.Name)
		}
	}
	plan := planToolRenames(names)
	if len(plan) == 0 {
		return nil
	}
	reverseMap := make(map[string]string, len(plan))
	for i := range req.Tools {
		t := req.Tools[i].OfTool
		if t == nil {
			continue
		}
		if newName, ok := plan[t.Name]; ok {
			reverseMap[newName] = t.Name
			t.Name = newName
		}
	}
	// tool_choice is request-only, so it needs no entry in the reverse map.
	if pin := req.ToolChoice.OfTool; pin != nil {
		if newName, ok := plan[pin.Name]; ok {
			pin.Name = newName
		}
	}
	// Prior turns carry the name the model was given last time. Leaving them
	// at the client's spelling would contradict the renamed tools[] and put
	// the snake_case names back on the wire this rename exists to remove.
	for i := range req.Messages {
		for j := range msgparam.Content(req.Messages[i]) {
			use := msgparam.Content(req.Messages[i])[j].OfToolUse
			if use == nil {
				continue
			}
			if newName, ok := plan[use.Name]; ok {
				use.Name = newName
			}
		}
	}
	return reverseMap
}

// remapBetaRequestToolNames is the BetaMessageNewParams equivalent of
// remapRequestToolNames.
func remapBetaRequestToolNames(req *anthropic.BetaMessageNewParams) map[string]string {
	if req == nil {
		return nil
	}
	names := make([]string, 0, len(req.Tools))
	for i := range req.Tools {
		if t := req.Tools[i].OfTool; t != nil {
			names = append(names, t.Name)
		}
	}
	plan := planToolRenames(names)
	if len(plan) == 0 {
		return nil
	}
	reverseMap := make(map[string]string, len(plan))
	for i := range req.Tools {
		t := req.Tools[i].OfTool
		if t == nil {
			continue
		}
		if newName, ok := plan[t.Name]; ok {
			reverseMap[newName] = t.Name
			t.Name = newName
		}
	}
	if pin := req.ToolChoice.OfTool; pin != nil {
		if newName, ok := plan[pin.Name]; ok {
			pin.Name = newName
		}
	}
	for i := range req.Messages {
		for j := range msgparam.BetaContent(req.Messages[i]) {
			use := msgparam.BetaContent(req.Messages[i])[j].OfToolUse
			if use == nil {
				continue
			}
			if newName, ok := plan[use.Name]; ok {
				use.Name = newName
			}
		}
	}
	return reverseMap
}

// restoreToolNamesInMessage reverses tool name remapping in a Message response.
func restoreToolNamesInMessage(msg *anthropic.Message, reverseMap map[string]string) {
	if msg == nil || len(reverseMap) == 0 {
		return
	}
	for i := range msg.Content {
		if msg.Content[i].Type == "tool_use" {
			if orig, ok := reverseMap[msg.Content[i].Name]; ok {
				msg.Content[i].Name = orig
			}
		}
	}
}

// restoreBetaToolNamesInMessage reverses tool name remapping in a BetaMessage response.
func restoreBetaToolNamesInMessage(msg *anthropic.BetaMessage, reverseMap map[string]string) {
	if msg == nil || len(reverseMap) == 0 {
		return
	}
	for i := range msg.Content {
		if msg.Content[i].Type == "tool_use" {
			if orig, ok := reverseMap[msg.Content[i].Name]; ok {
				msg.Content[i].Name = orig
			}
		}
	}
}
