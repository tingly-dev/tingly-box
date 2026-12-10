package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/tingly-dev/tingly-box/ai"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// captureTransport records every request's User-Agent header (and the
// forwarded request, so tests can inspect header presence vs. absence).
type captureTransport struct {
	lastUA  string
	lastReq *http.Request
}

func (c *captureTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	c.lastUA = req.Header.Get("User-Agent")
	c.lastReq = req
	return &http.Response{
		StatusCode: 200,
		Header:     make(http.Header),
		Body:       http.NoBody,
		Request:    req,
	}, nil
}

// pinTransport simulates a vendor round-tripper: it force-sets a header on
// its way to the wire (inner chains run after the rule-flag layer).
type pinTransport struct {
	inner http.RoundTripper
	name  string
	value string
}

func (p *pinTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req.Header.Set(p.name, p.value)
	return p.inner.RoundTrip(req)
}

func apiKeyProvider() *typ.Provider {
	return &typ.Provider{UUID: "p1", AuthType: ai.AuthTypeAPIKey, Token: "sk-x"}
}

func newReq(t *testing.T, ctx context.Context, ua string) *http.Request {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, "GET", "http://example.test/v1/foo", nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	if ua != "" {
		req.Header.Set("User-Agent", ua)
	}
	return req
}

// ── User-Agent resolution ───────────────────────────────────────────────────
//
// ruleFlagTransport resolves a fixed precedence in one place:
//
//	rule/scenario custom_user_agent  >  inbound client UA  >  SDK default
//
// The tests below exercise every branch of that precedence plus the `none`
// strip sentinel, clone-before-mutate, and the nil-inner fallback.

func TestRuleFlagTransport_NoContextValue_PassesThrough(t *testing.T) {
	cap := &captureTransport{}
	wrapped := wrapWithRuleFlags(cap, apiKeyProvider(), true)
	// Simulate the SDK having already stamped its default UA on the request.
	req := newReq(t, context.Background(), "sdk-default/1.0")

	if _, err := wrapped.RoundTrip(req); err != nil {
		t.Fatalf("RoundTrip: %v", err)
	}
	if cap.lastUA != "sdk-default/1.0" {
		t.Errorf("UA = %q, want SDK default passthrough %q", cap.lastUA, "sdk-default/1.0")
	}
}

func TestRuleFlagTransport_RuleOverride(t *testing.T) {
	cap := &captureTransport{}
	wrapped := wrapWithRuleFlags(cap, apiKeyProvider(), true)
	ctx := typ.WithRuleFlags(context.Background(), typ.RuleFlags{CustomUserAgent: "RuleUA/1.0"})
	req := newReq(t, ctx, "sdk-default/1.0")

	if _, err := wrapped.RoundTrip(req); err != nil {
		t.Fatalf("RoundTrip: %v", err)
	}
	if cap.lastUA != "RuleUA/1.0" {
		t.Errorf("UA = %q, want rule override %q", cap.lastUA, "RuleUA/1.0")
	}
}

func TestRuleFlagTransport_ForwardsInboundClientUA(t *testing.T) {
	cap := &captureTransport{}
	wrapped := wrapWithRuleFlags(cap, apiKeyProvider(), true)
	// Client sent "cherry-studio/1.2"; SDK stamped its own default. With no rule
	// override, the inbound client UA must be forwarded so upstream sees the real
	// caller instead of the generic SDK UA.
	ctx := typ.WithClientUserAgent(context.Background(), "cherry-studio/1.2")
	req := newReq(t, ctx, "sdk-default/1.0")

	if _, err := wrapped.RoundTrip(req); err != nil {
		t.Fatalf("RoundTrip: %v", err)
	}
	if cap.lastUA != "cherry-studio/1.2" {
		t.Errorf("UA = %q, want inbound client UA %q", cap.lastUA, "cherry-studio/1.2")
	}
}

func TestRuleFlagTransport_RuleWinsOverClient(t *testing.T) {
	cap := &captureTransport{}
	wrapped := wrapWithRuleFlags(cap, apiKeyProvider(), true)
	// Both present: the rule/scenario override wins over the inbound client UA.
	ctx := typ.WithClientUserAgent(context.Background(), "cherry-studio/1.2")
	ctx = typ.WithRuleFlags(ctx, typ.RuleFlags{CustomUserAgent: "RuleUA/1.0"})
	req := newReq(t, ctx, "sdk-default/1.0")

	if _, err := wrapped.RoundTrip(req); err != nil {
		t.Fatalf("RoundTrip: %v", err)
	}
	if cap.lastUA != "RuleUA/1.0" {
		t.Errorf("UA = %q, want rule wins over client %q", cap.lastUA, "RuleUA/1.0")
	}
}

func TestRuleFlagTransport_NoneSentinelStripsEvenWithClientUA(t *testing.T) {
	cap := &captureTransport{}
	wrapped := wrapWithRuleFlags(cap, apiKeyProvider(), true)
	// The `none` sentinel is a rule/scenario value; it must strip the UA entirely
	// and still win over a present inbound client UA.
	ctx := typ.WithClientUserAgent(context.Background(), "cherry-studio/1.2")
	ctx = typ.WithRuleFlags(ctx, typ.RuleFlags{CustomUserAgent: typ.UserAgentNone})
	req := newReq(t, ctx, "sdk-default/1.0")

	if _, err := wrapped.RoundTrip(req); err != nil {
		t.Fatalf("RoundTrip: %v", err)
	}
	if cap.lastUA != "" {
		t.Errorf("UA = %q, want stripped (empty)", cap.lastUA)
	}
	// The header must be present-but-empty (not absent), otherwise net/http would
	// re-inject its default Go-http-client UA on the wire.
	if _, ok := cap.lastReq.Header["User-Agent"]; !ok {
		t.Error("expected User-Agent header present-but-empty, got absent")
	}
	// Caller's request must be untouched.
	if req.Header.Get("User-Agent") != "sdk-default/1.0" {
		t.Errorf("original request mutated: UA = %q", req.Header.Get("User-Agent"))
	}
}

func TestRuleFlagTransport_DoesNotMutateOriginalRequest(t *testing.T) {
	cap := &captureTransport{}
	wrapped := wrapWithRuleFlags(cap, apiKeyProvider(), true)
	ctx := typ.WithRuleFlags(context.Background(), typ.RuleFlags{CustomUserAgent: "RuleUA/1.0"})
	req := newReq(t, ctx, "sdk-default/1.0")

	if _, err := wrapped.RoundTrip(req); err != nil {
		t.Fatalf("RoundTrip: %v", err)
	}
	// Clone-before-mutate: the caller's request must keep its original header so
	// concurrent retries don't race on shared headers.
	if got := req.Header.Get("User-Agent"); got != "sdk-default/1.0" {
		t.Errorf("caller's req mutated: UA = %q, want %q", got, "sdk-default/1.0")
	}
}

func TestRuleFlagTransport_EmptyFlagsAreNoOp(t *testing.T) {
	cap := &captureTransport{}
	wrapped := wrapWithRuleFlags(cap, apiKeyProvider(), true)
	// Zero-value flags attached (the merge point attaches unconditionally), so
	// an existing SDK UA header is left untouched.
	ctx := typ.WithRuleFlags(context.Background(), typ.RuleFlags{})
	ctx = typ.WithClientUserAgent(ctx, "")
	req := newReq(t, ctx, "sdk-default/1.0")

	if _, err := wrapped.RoundTrip(req); err != nil {
		t.Fatalf("RoundTrip: %v", err)
	}
	if cap.lastUA != "sdk-default/1.0" {
		t.Errorf("UA = %q, want passthrough %q", cap.lastUA, "sdk-default/1.0")
	}
}

func TestRuleFlagTransport_NoResolveUA_IgnoresUAFlags(t *testing.T) {
	cap := &captureTransport{}
	// resolveUA=false (e.g. the generic Google chain): UA flags must not apply
	// even when present in ctx.
	wrapped := wrapWithRuleFlags(cap, apiKeyProvider(), false)
	ctx := typ.WithClientUserAgent(context.Background(), "cherry-studio/1.2")
	ctx = typ.WithRuleFlags(ctx, typ.RuleFlags{CustomUserAgent: "RuleUA/1.0"})
	req := newReq(t, ctx, "sdk-default/1.0")

	if _, err := wrapped.RoundTrip(req); err != nil {
		t.Fatalf("RoundTrip: %v", err)
	}
	if cap.lastUA != "sdk-default/1.0" {
		t.Errorf("UA = %q, want SDK default (UA resolution disabled)", cap.lastUA)
	}
}

func TestRuleFlagTransport_NilInnerFallsBackToDefault(t *testing.T) {
	// When inner is nil the transport must not panic; it falls back to
	// http.DefaultTransport. Exercise it against an httptest server.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	wrapped := wrapWithRuleFlags(nil, apiKeyProvider(), true)
	req, _ := http.NewRequest("GET", srv.URL, nil)
	resp, err := wrapped.RoundTrip(req)
	if err != nil {
		t.Fatalf("RoundTrip: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Errorf("status = %d, want 204", resp.StatusCode)
	}
}

// ── extra_headers ───────────────────────────────────────────────────────────

func newHeadersReq(t *testing.T, headers map[string]string) *http.Request {
	t.Helper()
	return newReq(t, typ.WithRuleFlags(context.Background(), typ.RuleFlags{ExtraHeaders: headers}), "")
}

func TestRuleFlagTransport_AppliesExtraHeaders(t *testing.T) {
	capture := &captureTransport{}
	rt := wrapWithRuleFlags(capture, apiKeyProvider(), true)

	if _, err := rt.RoundTrip(newHeadersReq(t, map[string]string{"X-Title": "tingly"})); err != nil {
		t.Fatal(err)
	}
	if got := capture.lastReq.Header.Get("X-Title"); got != "tingly" {
		t.Errorf("X-Title = %q, want tingly", got)
	}
}

func TestRuleFlagTransport_ExtraHeadersNonAPIKeyIsNoOp(t *testing.T) {
	capture := &captureTransport{}
	oauth := &typ.Provider{UUID: "p2", AuthType: ai.AuthTypeOAuth}
	rt := wrapWithRuleFlags(capture, oauth, false)
	if rt != http.RoundTripper(capture) {
		t.Fatal("a chain where no flag can apply must get the inner transport unchanged")
	}

	// Even ctx-carried rule headers cannot reach a non-api_key chain.
	if _, err := rt.RoundTrip(newHeadersReq(t, map[string]string{"X-Rule": "r"})); err != nil {
		t.Fatal(err)
	}
	if got := capture.lastReq.Header.Get("X-Rule"); got != "" {
		t.Errorf("X-Rule = %q, want unset on non-api_key provider", got)
	}
}

// TestRuleFlagTransport_VendorPinWins is the ordering invariant of
// .design/provider-flags.md §5.2: the rule-flag layer sits outside vendor
// round-trippers, which write later (closer to the wire) and therefore win on
// a name conflict. Moot for the api_key-only release, but it must hold from
// day one for a future OAuth rollout.
func TestRuleFlagTransport_VendorPinWins(t *testing.T) {
	capture := &captureTransport{}
	vendor := &pinTransport{inner: capture, name: "X-Vendor-Pin", value: "pinned"}
	rt := wrapWithRuleFlags(vendor, apiKeyProvider(), true)

	if _, err := rt.RoundTrip(newHeadersReq(t, map[string]string{
		"X-Vendor-Pin": "user-tries-to-override",
		"X-Title":      "tingly",
	})); err != nil {
		t.Fatal(err)
	}
	if got := capture.lastReq.Header.Get("X-Vendor-Pin"); got != "pinned" {
		t.Errorf("X-Vendor-Pin = %q, want pinned (vendor writes last)", got)
	}
	if got := capture.lastReq.Header.Get("X-Title"); got != "tingly" {
		t.Errorf("X-Title = %q, want tingly (non-conflicting header still applied)", got)
	}
}

// TestRuleFlagTransport_AppliesExtraHeadersVerbatim: user-driven config — the
// transport does not filter, even for gateway-adjacent names like
// Authorization. The user asked for it; the user owns it.
func TestRuleFlagTransport_AppliesExtraHeadersVerbatim(t *testing.T) {
	capture := &captureTransport{}
	rt := wrapWithRuleFlags(capture, apiKeyProvider(), true)

	req := newHeadersReq(t, map[string]string{
		"Authorization": "Bearer custom",
		"X-Title":       "fine",
	})
	req.Header.Set("Authorization", "Bearer original")
	if _, err := rt.RoundTrip(req); err != nil {
		t.Fatal(err)
	}
	if got := capture.lastReq.Header.Get("Authorization"); got != "Bearer custom" {
		t.Errorf("Authorization = %q, want the user-configured value", got)
	}
	if got := capture.lastReq.Header.Get("X-Title"); got != "fine" {
		t.Errorf("X-Title = %q, want fine", got)
	}
}

func TestRuleFlagTransport_ExtraHeadersDoNotMutateCallerRequest(t *testing.T) {
	capture := &captureTransport{}
	rt := wrapWithRuleFlags(capture, apiKeyProvider(), true)

	orig := newHeadersReq(t, map[string]string{"X-Title": "tingly"})
	if _, err := rt.RoundTrip(orig); err != nil {
		t.Fatal(err)
	}
	if got := orig.Header.Get("X-Title"); got != "" {
		t.Errorf("caller's request mutated: X-Title = %q", got)
	}
}

// ── combined precedence ─────────────────────────────────────────────────────

// TestRuleFlagTransport_UAWinsOverExtraHeaderUA pins the merged ordering: an
// extra_headers entry naming User-Agent loses to the UA resolution, matching
// the old two-transport stack (extra headers outermost, UA innermost).
func TestRuleFlagTransport_UAWinsOverExtraHeaderUA(t *testing.T) {
	capture := &captureTransport{}
	rt := wrapWithRuleFlags(capture, apiKeyProvider(), true)

	ctx := typ.WithRuleFlags(context.Background(), typ.RuleFlags{
		CustomUserAgent: "RuleUA/1.0",
		ExtraHeaders:    map[string]string{"User-Agent": "extra-header-ua"},
	})
	if _, err := rt.RoundTrip(newReq(t, ctx, "sdk-default/1.0")); err != nil {
		t.Fatal(err)
	}
	if capture.lastUA != "RuleUA/1.0" {
		t.Errorf("UA = %q, want the UA resolution to win over extra_headers", capture.lastUA)
	}
}

// TestWrapWithLogging_IsLoggingOnly pins the un-bundling: wrapWithLogging no
// longer smuggles a flag layer, so ctx-carried extra headers do NOT apply
// through it — mounting wrapWithRuleFlags is the constructors' explicit job.
func TestWrapWithLogging_IsLoggingOnly(t *testing.T) {
	capture := &captureTransport{}
	rt := wrapWithLogging(capture, apiKeyProvider())

	if _, err := rt.RoundTrip(newHeadersReq(t, map[string]string{"X-Title": "tingly"})); err != nil {
		t.Fatal(err)
	}
	if got := capture.lastReq.Header.Get("X-Title"); got != "" {
		t.Errorf("X-Title = %q, want unset (logging layer must not apply flags)", got)
	}
}

// ── inbound Anthropic client headers (X-App / anthropic-beta) ──────────────

func TestRuleFlagTransport_ForwardsInboundAnthropicHeaders(t *testing.T) {
	capture := &captureTransport{}
	rt := wrapWithAnthropicRuleFlags(capture, apiKeyProvider())

	ctx := typ.WithClientAnthropicHeaders(context.Background(), typ.ClientAnthropicHeaders{
		XApp:  "cli",
		Betas: []string{"claude-code-20250219", "interleaved-thinking-2025-05-14"},
	})
	orig := newReq(t, ctx, "sdk-default/1.0")
	if _, err := rt.RoundTrip(orig); err != nil {
		t.Fatalf("RoundTrip: %v", err)
	}
	if got := capture.lastReq.Header.Get("X-App"); got != "cli" {
		t.Errorf("X-App = %q, want %q", got, "cli")
	}
	wantBeta := "claude-code-20250219,interleaved-thinking-2025-05-14"
	if got := capture.lastReq.Header.Get("Anthropic-Beta"); got != wantBeta {
		t.Errorf("Anthropic-Beta = %q, want %q", got, wantBeta)
	}
	if orig.Header.Get("X-App") != "" || orig.Header.Get("Anthropic-Beta") != "" {
		t.Errorf("caller's request mutated: X-App=%q Anthropic-Beta=%q", orig.Header.Get("X-App"), orig.Header.Get("Anthropic-Beta"))
	}
}

func TestRuleFlagTransport_MergesAndDeduplicatesAnthropicBetas(t *testing.T) {
	capture := &captureTransport{}
	rt := wrapWithAnthropicRuleFlags(capture, apiKeyProvider())

	ctx := typ.WithClientAnthropicHeaders(context.Background(), typ.ClientAnthropicHeaders{
		Betas: []string{"claude-code-20250219", "interleaved-thinking-2025-05-14"},
	})
	req := newReq(t, ctx, "sdk-default/1.0")
	req.Header.Add("Anthropic-Beta", "interleaved-thinking-2025-05-14")
	req.Header.Add("Anthropic-Beta", "context-1m-2025-08-07")

	if _, err := rt.RoundTrip(req); err != nil {
		t.Fatalf("RoundTrip: %v", err)
	}
	want := "claude-code-20250219,interleaved-thinking-2025-05-14,context-1m-2025-08-07"
	if got := capture.lastReq.Header.Get("Anthropic-Beta"); got != want {
		t.Errorf("Anthropic-Beta = %q, want %q", got, want)
	}
	if vals := capture.lastReq.Header.Values("Anthropic-Beta"); len(vals) != 1 {
		t.Errorf("Anthropic-Beta header count = %d, want 1 (%v)", len(vals), vals)
	}
}

func TestRuleFlagTransport_ExtraHeadersWinOverInboundAnthropicHeaders(t *testing.T) {
	capture := &captureTransport{}
	rt := wrapWithAnthropicRuleFlags(capture, apiKeyProvider())

	ctx := typ.WithClientAnthropicHeaders(context.Background(), typ.ClientAnthropicHeaders{
		XApp:  "cli",
		Betas: []string{"claude-code-20250219"},
	})
	ctx = typ.WithRuleFlags(ctx, typ.RuleFlags{
		ExtraHeaders: map[string]string{
			"X-App":          "custom-app",
			"Anthropic-Beta": "custom-beta-2026-01-01",
		},
	})
	if _, err := rt.RoundTrip(newReq(t, ctx, "sdk-default/1.0")); err != nil {
		t.Fatalf("RoundTrip: %v", err)
	}
	if got := capture.lastReq.Header.Get("X-App"); got != "custom-app" {
		t.Errorf("X-App = %q, want extra_headers override %q", got, "custom-app")
	}
	if got := capture.lastReq.Header.Get("Anthropic-Beta"); got != "custom-beta-2026-01-01" {
		t.Errorf("Anthropic-Beta = %q, want extra_headers override %q", got, "custom-beta-2026-01-01")
	}
}

func TestRuleFlagTransport_AnthropicHeadersDisabledOnNonAPIKey(t *testing.T) {
	for _, authType := range []ai.AuthType{ai.AuthTypeGCPVertex, ai.AuthTypeOAuth, ai.AuthTypeVirtual} {
		t.Run(string(authType), func(t *testing.T) {
			capture := &captureTransport{}
			rt := wrapWithAnthropicRuleFlags(capture, &typ.Provider{UUID: "p-non-apikey", AuthType: authType})

			ctx := typ.WithClientAnthropicHeaders(context.Background(), typ.ClientAnthropicHeaders{
				XApp:  "cli",
				Betas: []string{"claude-code-20250219"},
			})
			if _, err := rt.RoundTrip(newReq(t, ctx, "sdk-default/1.0")); err != nil {
				t.Fatalf("RoundTrip: %v", err)
			}
			if got := capture.lastReq.Header.Get("X-App"); got != "" {
				t.Errorf("X-App = %q, want unset on %s provider", got, authType)
			}
			if got := capture.lastReq.Header.Get("Anthropic-Beta"); got != "" {
				t.Errorf("Anthropic-Beta = %q, want unset on %s provider", got, authType)
			}
		})
	}
}

func TestRuleFlagTransport_AnthropicHeadersDisabledOnGenericOpenAIChain(t *testing.T) {
	capture := &captureTransport{}
	rt := wrapWithRuleFlags(capture, apiKeyProvider(), true)

	ctx := typ.WithClientAnthropicHeaders(context.Background(), typ.ClientAnthropicHeaders{
		XApp:  "cli",
		Betas: []string{"claude-code-20250219"},
	})
	if _, err := rt.RoundTrip(newReq(t, ctx, "sdk-default/1.0")); err != nil {
		t.Fatalf("RoundTrip: %v", err)
	}
	if got := capture.lastReq.Header.Get("X-App"); got != "" {
		t.Errorf("X-App = %q, want unset on OpenAI chain", got)
	}
	if got := capture.lastReq.Header.Get("Anthropic-Beta"); got != "" {
		t.Errorf("Anthropic-Beta = %q, want unset on OpenAI chain", got)
	}
}

// TestAnthropicClient_ForwardsInboundAnthropicHeadersWithContext1M verifies the
// real NewAnthropicClient -> anthropicTransport -> wrapWithAnthropicRuleFlags
// wiring on the HTTP wire, including merging inbound anthropic-beta flags with
// context-1m-2025-08-07 added by withContext1MBeta.
func TestAnthropicClient_ForwardsInboundAnthropicHeadersWithContext1M(t *testing.T) {
	var gotHeaders http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeaders = r.Header.Clone()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"msg_test","type":"message","role":"assistant","model":"claude-sonnet-4-5","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`))
	}))
	defer srv.Close()

	provider := &typ.Provider{
		UUID:     "p-anthropic-wire",
		Name:     "relay",
		APIBase:  srv.URL,
		APIStyle: protocol.APIStyleAnthropic,
		AuthType: ai.AuthTypeAPIKey,
		Token:    "cr_test",
	}
	ac, err := NewAnthropicClient(provider, "claude-sonnet-4-5", typ.SessionID{})
	if err != nil {
		t.Fatalf("NewAnthropicClient: %v", err)
	}
	defer ac.Close()

	ctx := typ.WithClientUserAgent(context.Background(), "claude-cli/2.1.332 (external, cli)")
	ctx = typ.WithClientAnthropicHeaders(ctx, typ.ClientAnthropicHeaders{
		XApp:  "cli",
		Betas: []string{"claude-code-20250219", "interleaved-thinking-2025-05-14"},
	})
	ctx = typ.WithRuleFlags(ctx, typ.RuleFlags{Context1M: true})

	req := &anthropic.BetaMessageNewParams{
		Model:     "claude-sonnet-4-5",
		MaxTokens: 16,
		Messages:  []anthropic.BetaMessageParam{anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock("hi"))},
	}
	if _, err := ac.BetaMessagesNew(ctx, req); err != nil {
		t.Fatalf("BetaMessagesNew: %v", err)
	}

	if got := gotHeaders.Get("User-Agent"); got != "claude-cli/2.1.332 (external, cli)" {
		t.Errorf("User-Agent = %q, want %q", got, "claude-cli/2.1.332 (external, cli)")
	}
	if got := gotHeaders.Get("X-App"); got != "cli" {
		t.Errorf("X-App = %q, want %q", got, "cli")
	}
	wantBeta := "claude-code-20250219,interleaved-thinking-2025-05-14," + AnthropicContext1m
	if got := gotHeaders.Get("Anthropic-Beta"); got != wantBeta {
		t.Errorf("Anthropic-Beta = %q, want %q", got, wantBeta)
	}
}
