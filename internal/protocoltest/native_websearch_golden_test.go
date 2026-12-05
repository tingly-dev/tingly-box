package protocoltest

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/internal/mcp/runtime"
	mcptools "github.com/tingly-dev/tingly-box/internal/mcp/tools"
	"github.com/tingly-dev/tingly-box/internal/protocol"
)

// Golden snapshots of what an Anthropic client receives for native web_search.
// Each case scripts the upstream with vmodel, sends a fixed request and pins
// the client-bound bytes (JSON or SSE) in testdata/golden/native_websearch/.
// To add a case: add a row below and run
//
//	go test ./internal/protocoltest -run TestGoldenNativeWebSearch -update
//
// then review the new files. IDs, timestamps and random padding are
// normalized by normalizeGolden (golden_test.go), so only real wire changes
// show up in a diff.
func TestGoldenNativeWebSearch(t *testing.T) {
	wire := runtime.NormalizeToolName(mcptools.ServerWebtoolsSourceID, mcptools.BuiltinWebSearchToolName)
	chat := ProtocolPair{Source: protocol.TypeAnthropicBeta, Target: protocol.TypeOpenAIChat}
	cases := []struct {
		name string
		pair ProtocolPair
		tc   nativeWebCase
	}{
		{"served_ok", chat, nativeWebCase{tools: []string{"web_search"}, selected: mcptools.BuiltinWebSearchToolName, key: "k", call: wire}},
		{"served_backend_error", chat, nativeWebCase{tools: []string{"web_search"}, selected: mcptools.BuiltinWebSearchToolName, key: "k", backend: "error", call: wire}},
		{"unserved_called", chat, nativeWebCase{tools: []string{"web_search"}, call: "web_search"}},
		{"unserved_not_called", chat, nativeWebCase{tools: []string{"web_search"}}},
	}
	for _, c := range cases {
		for _, streaming := range []bool{false, true} {
			mode := "json"
			if streaming {
				mode = "sse"
			}
			t.Run(fmt.Sprintf("%s/%s", c.name, mode), func(t *testing.T) {
				res := runNativeWeb(t, c.pair, streaming, c.tc)
				assertGolden(t, fmt.Sprintf("native_websearch/%s.%s", c.name, mode), normalizeGolden(goldenJSON([]byte(res.raw)))+"\n")
			})
		}
	}

	// Anthropic upstream: the native tool and its blocks pass through untouched.
	for _, streaming := range []bool{false, true} {
		mode := "json"
		if streaming {
			mode = "sse"
		}
		t.Run("passthrough/"+mode, func(t *testing.T) {
			_, raw := sendNativeSearch(t, protocol.TypeAnthropicBeta, protocol.TypeAnthropicBeta, streaming)
			require.NotEmpty(t, raw)
			assertGolden(t, "native_websearch/passthrough."+mode, normalizeGolden(goldenJSON([]byte(raw)))+"\n")
		})
	}
}
