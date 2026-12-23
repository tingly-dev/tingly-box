package protocolserver

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/protocol/transform"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// chainNames runs the (zero-config) chain builder and returns the ordered
// transform names. A bare ProtocolHandler has nil deps, so recording and MCP are off —
// leaving the canonical base order plus whatever rule transforms are slotted in.
func chainNames(t *testing.T, preBase, preVendor []transform.Transform) []string {
	t.Helper()
	return planChainNames(&attemptPlan{
		Source: protocol.TypeOpenAIChat, Target: protocol.TypeOpenAIChat,
		PreBase: preBase, PreVendor: preVendor,
	})
}

func planChainNames(plan *attemptPlan) []string {
	h := &ProtocolHandler{}
	chain := h.buildTransformChain(nil, plan)

	var names []string
	for _, tr := range chain.GetTransforms() {
		names = append(names, tr.Name())
	}
	return names
}

// TestBuildTransformChain_BaseOrder pins the canonical base order with no rule
// transforms: protocol convert → output limit/Anthropic budget repair →
// normalize → vendor finalize. output_limit is always present; at MaxAllowed 0
// (unknown model) it caps nothing.
func TestBuildTransformChain_BaseOrder(t *testing.T) {
	names := chainNames(t, nil, nil)
	assert.Equal(t, []string{"base_convert", "output_limit", "consistency_normalize", "vendor_adjust"}, names)
}

// TestBuildTransformChain_PreVendorBeforeVendor is the regression guard for the
// core fix: rule preVendor transforms (target-shape transforms) must run after
// Consistency and BEFORE Vendor, so Vendor remains the final, immutable step
// facing the provider.
func TestBuildTransformChain_PreVendorBeforeVendor(t *testing.T) {
	preVendor := []transform.Transform{
		transform.NewRuleThinkingTransform(typ.ThinkingEffortHigh),
		transform.NewOpenAIMaxTokensRewriteTransform(true, false),
	}
	names := chainNames(t, nil, preVendor)

	consistency := slices.Index(names, "consistency_normalize")
	vendor := slices.Index(names, "vendor_adjust")
	thinking := slices.Index(names, "rule_thinking")
	maxTokens := slices.Index(names, "openai_max_tokens_rewrite")

	require.NotEqual(t, -1, consistency)
	require.NotEqual(t, -1, vendor)
	require.NotEqual(t, -1, thinking)
	require.NotEqual(t, -1, maxTokens)

	// preVendor transforms sit after Consistency...
	assert.Greater(t, thinking, consistency, "rule_thinking must run after consistency_normalize")
	assert.Greater(t, maxTokens, consistency, "openai_max_tokens_rewrite must run after consistency_normalize")
	// ...and strictly before Vendor — nothing mutates the request after Vendor.
	assert.Less(t, thinking, vendor, "rule_thinking must run before vendor_adjust")
	assert.Less(t, maxTokens, vendor, "openai_max_tokens_rewrite must run before vendor_adjust")
}

// TestBuildTransformChain_PreBaseBeforeBase verifies the inbound slot: pre-Base
// rule transforms run before protocol conversion so they see the client shape.
func TestBuildTransformChain_PreBaseBeforeBase(t *testing.T) {
	preBase := []transform.Transform{transform.NewOpenAICursorCompatTransform()}
	names := chainNames(t, preBase, nil)

	cursor := slices.Index(names, "openai_cursor_compat")
	base := slices.Index(names, "base_convert")

	require.NotEqual(t, -1, base)
	assert.Equal(t, 0, cursor, "pre-Base rule transform must be first in the chain")
	assert.Less(t, cursor, base, "pre-Base rule transform must run before base_convert")
}

// TestBuildTransformChain_OutputLimitPlacement pins where the plan's token
// limits land (.design/protocol-stage-pipeline.md): the Anthropic
// max_tokens fill acts on the client shape, first in the chain; the model's
// output limit acts on the upstream-bound shape, right after conversion and
// before Consistency validates it.
func TestBuildTransformChain_OutputLimitPlacement(t *testing.T) {
	names := planChainNames(&attemptPlan{
		Source: protocol.TypeAnthropicBeta, Target: protocol.TypeAnthropicBeta,
		PreBase:          []transform.Transform{transform.NewOpenAICursorCompatTransform()},
		MaxAllowed:       8192,
		DefaultMaxTokens: 4096,
	})
	assert.Equal(t, []string{
		"max_tokens_default", "openai_cursor_compat", "base_convert",
		"output_limit", "consistency_normalize", "vendor_adjust",
	}, names)
}

func TestMCPServesPair(t *testing.T) {
	chat, responses := protocol.TypeOpenAIChat, protocol.TypeOpenAIResponses
	for _, tc := range []struct {
		source, target protocol.APIType
		want           bool
	}{
		{protocol.TypeAnthropicBeta, responses, true},
		{protocol.TypeAnthropicV1, chat, true},
		{chat, protocol.TypeAnthropicBeta, true},
		{responses, protocol.TypeAnthropicBeta, true},
		{chat, chat, true}, // the generic tool loop
		{chat, responses, false},
		{responses, chat, false},
		{responses, responses, false},
	} {
		assert.Equal(t, tc.want, mcpServesPair(tc.source, tc.target), "%s -> %s", tc.source, tc.target)
	}
}

func TestNoteMCPSkippedHeaderOnlyForDebugRouting(t *testing.T) {
	for _, debug := range []bool{false, true} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
		if debug {
			c.Request.Header.Set("X-Tingly-Debug-Routing", "1")
		}
		noteMCPSkipped(c, protocol.TypeOpenAIResponses, protocol.TypeOpenAIChat)
		got := w.Header().Get("X-Tingly-MCP")
		if debug {
			assert.Contains(t, got, "skipped")
		} else {
			assert.Empty(t, got)
		}
	}
}
