package protocolserver

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/protocol/msgparam"
)

func TestAnthropicBetaMessagesRequest_UnmarshalJSON(t *testing.T) {
	dict := map[string]interface{}{
		"stream": true,
		"thinking": map[string]any{
			"type": "adaptive",
		},
	}

	jsonString, _ := json.Marshal(dict)

	var req protocol.AnthropicBetaMessagesRequest
	if err := json.Unmarshal(jsonString, &req); err != nil {
		t.Fatalf("Failed to deserialize rawBody into BetaMessageNewParams: %v", err)
	}

	if req.Stream != true {
		t.Fatal("Failed to deserialize rawBody into BetaMessageNewParams")
	}

	assert.NotNil(t, req.Thinking.OfAdaptive, "Failed to deserialize thinking into BetaMessageNewParams")
}

// TestDecodeClaudeCodeCapture decodes the request bodies of real Claude Code
// runs (vmodel/examples/capture: one as a gateway sees it, one as sent to
// api.anthropic.com) into the request types the gateway uses: the beta and
// V1 SDK params and protocol.AnthropicBetaMessagesRequest. It replaces the
// TestBetaDecode/TestDecode pair that read an empty fixture and skipped.
func TestDecodeClaudeCodeCapture(t *testing.T) {
	for _, cell := range []string{"oauth-proxy", "oauth-direct"} {
		raw, err := os.ReadFile(filepath.Join("..", "..", "vmodel", "examples", "capture", "claude-code-2.1.329", cell, "raw", "conn-0001.in"))
		require.NoError(t, err)
		_, body, ok := strings.Cut(string(raw), "\r\n\r\n")
		require.True(t, ok, "no head/body separator in %s", cell)

		t.Run(cell+"/beta", func(t *testing.T) {
			var req anthropic.BetaMessageNewParams
			require.NoError(t, json.Unmarshal([]byte(body), &req))
			assert.Equal(t, "claude-sonnet-4-6", string(req.Model))
			assert.NotNil(t, req.Thinking.OfAdaptive)
			assert.NotEmpty(t, req.System)
			assert.Len(t, req.Tools, 12)
			require.Len(t, req.Messages, 1)
			assert.Equal(t, "user", msgparam.BetaRole(req.Messages[0]))
			assert.NotEmpty(t, msgparam.BetaContent(req.Messages[0]))
		})
		t.Run(cell+"/v1", func(t *testing.T) {
			var req anthropic.MessageNewParams
			require.NoError(t, json.Unmarshal([]byte(body), &req))
			assert.Equal(t, "claude-sonnet-4-6", string(req.Model))
			assert.NotEmpty(t, req.System)
			require.Len(t, req.Messages, 1)
			assert.Equal(t, "user", msgparam.Role(req.Messages[0]))
			assert.NotEmpty(t, msgparam.Content(req.Messages[0]))
		})
		t.Run(cell+"/gateway-request", func(t *testing.T) {
			var req protocol.AnthropicBetaMessagesRequest
			require.NoError(t, json.Unmarshal([]byte(body), &req))
			assert.True(t, req.Stream)
			assert.NotNil(t, req.Thinking.OfAdaptive)
		})
	}
}
