package protocolserver_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/packages/ssestream"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/internal/obs"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/protocol/stage"
	"github.com/tingly-dev/tingly-box/internal/protocolserver"
	"github.com/tingly-dev/tingly-box/internal/protocolserver/recordingtest"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// ---- Tier 3: light E2E for the plain Anthropic streaming path ----
//
// Goal: confirm that handleAnthropicStreamResponseV1Beta still calls
// AttachRecorderHooks (and therefore that a streamed response gets
// recorded via the new HandleContext.streamAssembler path).
//
// This test calls handleAnthropicStreamResponseV1Beta directly with a
// synthetic ssestream.Stream rather than spinning up the full gin router
// + httptest upstream + routing pipeline. The wiring assertion is the
// same and the test is ~150 lines lighter.
//
// Shared helpers (recordingtest.MemExporter, recordingtest.NewStreamableRecorder,
// recordingtest.CtxWithTimeout, recordingtest.NewRecordingTestHandler) live in
// internal/server/recordingtest — a plain package rather than a _test.go file,
// since internal/server/recording's own tests (hook_external_test.go) need the
// exact same helpers and Go test files (even in an external _test package)
// are never importable from another package.

func TestAnthropicV1BetaStream_Recorded(t *testing.T) {
	const scenario = typ.RuleScenario("test")

	h, sink, mem := recordingtest.NewRecordingTestHandler(t, scenario, obs.RecordModeStagedRequestResponse)

	// Gin context with CloseNotify-capable writer (gin.Context.Stream needs it).
	gin.SetMode(gin.TestMode)
	w := recordingtest.NewStreamableRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages?beta=true", nil)

	provider := &typ.Provider{Name: "anthropic-test-prov"}

	// Recorder built via the production entry point.
	recorder := h.EnsureProtocolRecorder(c, string(scenario), provider, "actual-stream-model", obs.RecordModeStagedRequestResponse, nil)
	require.NotNil(t, recorder)

	// Synthetic SSE event sequence. The Stream decoder will JSON-unmarshal
	// each event's Data into a *BetaRawMessageStreamEventUnion.
	events := []ssestream.Event{
		{Type: "message_start", Data: []byte(`{"type":"message_start","message":{"id":"msg_e2e","type":"message","role":"assistant","model":"actual-stream-model","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":3,"output_tokens":0}}}`)},
		{Type: "content_block_start", Data: []byte(`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`)},
		{Type: "content_block_delta", Data: []byte(`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"streamed "}}`)},
		{Type: "content_block_delta", Data: []byte(`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"reply"}}`)},
		{Type: "content_block_stop", Data: []byte(`{"type":"content_block_stop","index":0}`)},
		{Type: "message_delta", Data: []byte(`{"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"input_tokens":3,"output_tokens":17}}`)},
		{Type: "message_stop", Data: []byte(`{"type":"message_stop"}`)},
	}
	var stageEvents []stage.Event
	for _, event := range events {
		var value anthropic.BetaRawMessageStreamEventUnion
		require.NoError(t, json.Unmarshal(event.Data, &value))
		stageEvents = append(stageEvents, stage.Event{Value: value})
	}

	req := &anthropic.BetaMessageNewParams{Model: anthropic.Model("actual-stream-model")}

	// The Anthropic client edge of the Stage pipeline is the function under
	// test. If AttachRecorderHooks were dropped, the assertion below
	// (assembled body in FinalResponse) would fail.
	h.ServeStageAnthropic(c, staticStreamEndpoint{events: stageEvents}, protocolserver.StageAnthropicAttempt{
		Client: protocol.TypeAnthropicBeta, Request: req, Provider: provider,
		ActualModel: string(req.Model), ResponseModel: "proxy-stream-model", Streaming: true,
	})

	require.NoError(t, sink.ForceFlush(recordingtest.CtxWithTimeout(t)))

	records := mem.Snapshot()
	require.Len(t, records, 1, "exactly one recording must be emitted by the streaming handler")

	rec := records[0]
	assert.Equal(t, string(scenario), rec.Scenario)

	// Response-side recording is paused: emit's FinalResponse branch is
	// commented out (recorder.go / .design/recording.md §3.5). The stream
	// assembly machinery (AttachRecorderHooks) still runs and fills the
	// recorder internally — restore the assertions below when the response
	// path is reworked and the emit branch is un-commented (Phase 4):
	//
	//	require.NotNil(t, rec.FinalResponse, "FinalResponse must be populated by AttachRecorderHooks")
	//	body := rec.FinalResponse.Body
	//	require.NotNil(t, body, "FinalResponse.Body must contain the assembled message")
	//	assert.Equal(t, "msg_e2e", body["id"], "assembled message id must reach the recording")
	//	assert.Equal(t, "actual-stream-model", body["model"],
	//		"AttachRecorderHooks must override the recorded body's model to actualModel")
	//	assert.Equal(t, "end_turn", body["stop_reason"])
	//	content, ok := body["content"].([]interface{})
	//	require.True(t, ok)
	//	require.Len(t, content, 1)
	//	block, ok := content[0].(map[string]interface{})
	//	require.True(t, ok)
	//	assert.Equal(t, "streamed reply", block["text"], "stream deltas must be assembled by HandleContext.streamAssembler")
	//	usage, ok := body["usage"].(map[string]interface{})
	//	require.True(t, ok)
	//	assert.EqualValues(t, 17, usage["output_tokens"], "usage from message_delta must propagate via assembler internal tracking")
	assert.Nil(t, rec.FinalResponse, "response-side recording is paused — FinalResponse must not be emitted")
}

// staticStreamEndpoint streams a fixed Beta event sequence.
type staticStreamEndpoint struct{ events []stage.Event }

func (staticStreamEndpoint) Protocol() protocol.APIType { return protocol.TypeAnthropicBeta }

func (staticStreamEndpoint) Complete(context.Context, stage.Call) (*stage.Response, error) {
	return nil, errors.New("static endpoint streams only")
}

func (e staticStreamEndpoint) Stream(context.Context, stage.Call) (stage.EventStream, error) {
	return &staticEventStream{events: e.events}, nil
}

type staticEventStream struct {
	events []stage.Event
	next   int
}

func (s *staticEventStream) Next(context.Context) (stage.Event, error) {
	if s.next >= len(s.events) {
		return stage.Event{}, io.EOF
	}
	s.next++
	return s.events[s.next-1], nil
}

func (s *staticEventStream) Close() error               { return nil }
func (s *staticEventStream) Result() stage.StreamResult { return stage.StreamResult{} }
