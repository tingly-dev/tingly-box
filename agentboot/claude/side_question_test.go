package claude

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/agentboot"
	"github.com/tingly-dev/tingly-box/agentboot/protocol"
)

// The side question is a host-initiated control request; its answer comes
// back in the control_response's response body, as Claude Code 2.1.259 emits
// it (verified against a live CLI through a scripted upstream).
func TestTransport_SideQuestionControl(t *testing.T) {
	tr := NewTransport()

	wire, ok := tr.EncodeControlRequest("btw-1", agentboot.SideQuestionRequest{Question: "what is 2+2?"}).(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "control_request", wire["type"])
	assert.Equal(t, "btw-1", wire["request_id"])
	body, _ := wire["request"].(map[string]any)
	assert.Equal(t, "side_question", body["subtype"])
	assert.Equal(t, "what is 2+2?", body["question"])

	var _ agentboot.ControlCancelRequestEncoder = tr
	cancel, ok := tr.EncodeControlCancelRequest("btw-1").(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "control_cancel_request", cancel["type"])
	assert.Equal(t, "btw-1", cancel["request_id"])

	var _ agentboot.SideQuestionReader = tr
	ev := protocol.NewEventFromMap(map[string]any{
		"type": "control_response",
		"response": map[string]any{
			"subtype":    "success",
			"request_id": "btw-1",
			"response": map[string]any{
				"response":  "4",
				"synthetic": false,
			},
		},
	})
	answer, err := tr.DecodeSideQuestion(tr.ControlResponseBody(ev))
	require.NoError(t, err)
	assert.Equal(t, agentboot.SideQuestionAnswer{Response: "4"}, answer)

	_, err = tr.DecodeSideQuestion(map[string]any{})
	assert.Error(t, err, "an answer without response text is an error, not an empty answer")
}

// Progress of a host-initiated control request belongs to no turn: the
// session must drop it before turn accounting.
func TestTransport_IsControlProgress(t *testing.T) {
	tr := NewTransport()
	var _ agentboot.ControlProgressDetector = tr
	assert.True(t, tr.IsControlProgress(protocol.NewEventFromMap(map[string]any{"type": "system", "subtype": "control_request_progress"})))
	assert.False(t, tr.IsControlProgress(protocol.NewEventFromMap(map[string]any{"type": "system", "subtype": "init"})))
	assert.False(t, tr.IsControlProgress(protocol.NewEventFromMap(map[string]any{"type": "assistant"})))
}
