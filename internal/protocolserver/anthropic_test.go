package protocolserver

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/tingly-dev/tingly-box/internal/protocol"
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
