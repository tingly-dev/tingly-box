package stream

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"sort"

	"github.com/tingly-dev/tingly-box/internal/protocol/ids"

	"github.com/gin-gonic/gin"
	"github.com/openai/openai-go/v4"
	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/internal/protocol"
)

// SendSSErrorEvent sends an error event through SSE
func SendSSErrorEvent(c *gin.Context, message, errorType string) {
	c.SSEvent("error", "{\"error\":{\"message\":\""+message+"\",\"type\":\""+errorType+"\"}}")
}

// SendSSErrorEventJSON sends a JSON error event through SSE
func SendSSErrorEventJSON(c *gin.Context, errorJSON []byte) {
	c.SSEvent("error", string(errorJSON))
}

// BuildErrorEvent builds Anthropic's standard stream error event map from
// err (message via protocol.UpstreamMessage). "type" is always
// "stream_error" — no call site ever varies it — so it's hardcoded; code is
// the part that does vary. Kept in this package rather than protocol: this
// is Anthropic's own wire shape, not a protocol-agnostic one (see
// .design/logging.md §5).
func BuildErrorEvent(err error, code string) map[string]interface{} {
	return map[string]interface{}{
		"type": "error",
		"error": map[string]interface{}{
			"message": protocol.UpstreamMessage(err),
			"type":    "stream_error",
			"code":    code,
		},
	}
}

// MarshalAndSendErrorEvent marshals and sends an error event
func MarshalAndSendErrorEvent(c *gin.Context, err error, code string) {
	errorEvent := BuildErrorEvent(err, code)
	errorJSON, marshalErr := json.Marshal(errorEvent)
	if marshalErr != nil {
		logrus.WithContext(c.Request.Context()).Debugf("Failed to marshal error event: %v", marshalErr)
		SendSSErrorEvent(c, "Failed to marshal error", "internal_error")
	} else {
		SendSSErrorEventJSON(c, errorJSON)
	}
}

// =============================================
// HTTP Error Response Helpers
// =============================================

// SendInvalidRequestBodyError sends an error response for invalid request body
func SendInvalidRequestBodyError(c *gin.Context, err error) {
	c.JSON(http.StatusBadRequest, protocol.ErrorResponse{
		Error: protocol.ErrorDetail{
			Message: "Invalid request body: " + err.Error(),
			Type:    "invalid_request_error",
		},
	})
}

// SendStreamingError sends an error response for streaming request failures.
// When the failure occurs before any SSE frame has been written (the caller
// guards this with conv.MessageStarted()), the HTTP status is still settable, so
// we propagate the upstream provider's status (401/429/4xx) instead of
// flattening every pre-stream failure into a 500.
func SendStreamingError(c *gin.Context, err error) {
	protocol.CaptureProbeError(c.Request, err, false)
	c.Error(protocol.LoggableUpstreamError(err)).SetType(gin.ErrorTypePublic) //nolint:errcheck
	failure := protocol.ClassifyUpstreamFailure(err, http.StatusInternalServerError)
	c.JSON(failure.Status, protocol.ErrorResponse{
		Error: protocol.ErrorDetail{
			Message: "Failed to create streaming request: " + failure.Message,
			Type:    "api_error",
		},
	})
}

// SendForwardingError sends an error response for request forwarding failures,
// propagating the upstream provider's HTTP status when the error carries one.
func SendForwardingError(c *gin.Context, err error) {
	protocol.CaptureProbeError(c.Request, err, false)
	c.Error(protocol.LoggableUpstreamError(err)).SetType(gin.ErrorTypePublic) //nolint:errcheck
	failure := protocol.ClassifyUpstreamFailure(err, http.StatusInternalServerError)
	c.JSON(failure.Status, protocol.ErrorResponse{
		Error: protocol.ErrorDetail{
			Message: "Failed to forward request: " + failure.Message,
			Type:    "api_error",
		},
	})
}

// SendInternalError sends an error response for internal errors
func SendInternalError(c *gin.Context, errMsg string) {
	c.Error(fmt.Errorf("%s", errMsg)).SetType(gin.ErrorTypePublic) //nolint:errcheck
	c.JSON(http.StatusInternalServerError, protocol.ErrorResponse{
		Error: protocol.ErrorDetail{
			Message: errMsg,
			Type:    "api_error",
			Code:    "streaming_unsupported",
		},
	})
}

// buildStreamState creates a streamState from Anthropic usage stats.
func buildStreamState(inputTokens, outputTokens int64) *streamState {
	s := newStreamState()
	s.inputTokens = inputTokens
	s.outputTokens = outputTokens
	return s
}

// setAnthropicSSEHeaders sets standard SSE headers for Anthropic streaming responses.
func setAnthropicSSEHeaders(c *gin.Context) {
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("Access-Control-Allow-Origin", "*")
	c.Header("Access-Control-Allow-Headers", "Cache-Control")
}

// sendMessageStart emits the message_start SSE event with the given id/model.
func sendMessageStart(c *gin.Context, flusher http.Flusher, model string, inputTokens int64) {
	event := newAnthropicMessageStartEvent(ids.Message(), model, inputTokens)
	sendAnthropicStreamEvent(c, eventTypeMessageStart, event, flusher)
}

// sendAnthropicStreamEvent sends one Anthropic SSE event.
// eventData may be a map or one of the typed wire event structs from
// anthropic_wire_events.go; both marshal to the same wire shapes.
// It also marks TTFT on the first content_block_delta event; MarkFirstToken is
// idempotent.
func sendAnthropicStreamEvent(c *gin.Context, eventType string, eventData any, flusher http.Flusher) {
	if isAnthropicContentDeltaEvent(eventType) {
		protocol.MarkFirstToken(c)
	}
	if eventType == eventTypeMessageDelta {
		recordAnthropicMessageDeltaStopReason(c, eventData)
	}

	eventJSON, err := json.Marshal(eventData)
	if err != nil {
		logrus.WithContext(c.Request.Context()).Errorf("Failed to marshal Anthropic stream event: %v", err)
		return
	}

	// Anthropic SSE format: event: <type>\ndata: <json>\n\n
	c.SSEvent(eventType, string(eventJSON))
	flusher.Flush()
}

// recordAnthropicMessageDeltaStopReason records the stop reason an Anthropic
// message_delta event delivers to the client for the output-token diagnostics
// (#2915).
func recordAnthropicMessageDeltaStopReason(c *gin.Context, eventData any) {
	m, ok := eventData.(map[string]interface{})
	if !ok {
		return
	}
	delta, ok := m["delta"].(map[string]interface{})
	if !ok {
		return
	}
	if reason, ok := delta["stop_reason"].(string); ok {
		protocol.RecordTranslatedStopReason(c, reason)
	}
}

// sendThinkingSignature sends a signature_delta for a thinking block before it is stopped.
// Anthropic extended thinking requires a signature before content_block_stop.
func sendThinkingSignature(c *gin.Context, index int, flusher http.Flusher) {
	// Generate a minimal placeholder signature (base64-encoded random bytes)
	sendContentBlockDelta(c, index, anthropicSignatureDelta(GenerateObfuscationString()), flusher)
}

// closeOpenBlock closes any currently open content block, emitting signature_delta first for
// thinking blocks. After this call the block is stopped and its state index reset to -1.
// If no block is open this is a no-op.
func closeOpenBlock(c *gin.Context, state *streamState, flusher http.Flusher) {
	// Thinking block takes priority (it must be stopped before anything else)
	if state.thinkingBlockIndex != -1 && !state.stoppedBlocks[state.thinkingBlockIndex] {
		sendThinkingSignature(c, state.thinkingBlockIndex, flusher)
		sendContentBlockStop(c, state, state.thinkingBlockIndex, flusher)
		state.thinkingBlockIndex = -1
		return
	}
	if state.reasoningSummaryBlockIndex != -1 && !state.stoppedBlocks[state.reasoningSummaryBlockIndex] {
		sendThinkingSignature(c, state.reasoningSummaryBlockIndex, flusher)
		sendContentBlockStop(c, state, state.reasoningSummaryBlockIndex, flusher)
		state.reasoningSummaryBlockIndex = -1
		return
	}
	if state.refusalBlockIndex != -1 && !state.stoppedBlocks[state.refusalBlockIndex] {
		sendContentBlockStop(c, state, state.refusalBlockIndex, flusher)
		state.refusalBlockIndex = -1
		return
	}
	if state.textBlockIndex != -1 && !state.stoppedBlocks[state.textBlockIndex] {
		sendContentBlockStop(c, state, state.textBlockIndex, flusher)
		state.textBlockIndex = -1
		return
	}
}

// sendStopEvents sends content_block_stop events for all active blocks in index order
func sendStopEvents(c *gin.Context, state *streamState, flusher http.Flusher) {
	// Collect block indices to stop
	var blockIndices []int
	if state.thinkingBlockIndex != -1 && !state.stoppedBlocks[state.thinkingBlockIndex] {
		blockIndices = append(blockIndices, state.thinkingBlockIndex)
	}
	if state.refusalBlockIndex != -1 && !state.stoppedBlocks[state.refusalBlockIndex] {
		blockIndices = append(blockIndices, state.refusalBlockIndex)
	}
	if state.reasoningSummaryBlockIndex != -1 && !state.stoppedBlocks[state.reasoningSummaryBlockIndex] {
		blockIndices = append(blockIndices, state.reasoningSummaryBlockIndex)
	}
	if state.textBlockIndex != -1 && !state.stoppedBlocks[state.textBlockIndex] {
		blockIndices = append(blockIndices, state.textBlockIndex)
	}
	for i := range state.pendingToolCalls {
		if !state.stoppedBlocks[i] {
			blockIndices = append(blockIndices, i)
		}
	}

	// Sort by index to stop in order
	sort.Ints(blockIndices)

	// Send stop events in sorted order and mark as stopped
	for _, idx := range blockIndices {
		// Thinking blocks need a signature_delta before content_block_stop
		if state.thinkingBlocks[idx] {
			sendThinkingSignature(c, idx, flusher)
		}
		sendContentBlockStop(c, state, idx, flusher)
	}
}

// sendMessageDelta sends message_delta event
func sendMessageDelta(c *gin.Context, state *streamState, stopReason string, flusher http.Flusher) {
	// Build delta with accumulated extras
	deltaMap := map[string]interface{}{
		"stop_reason":   stopReason,
		"stop_sequence": nil,
	}
	// Merge all collected extra fields
	maps.Copy(deltaMap, state.deltaExtras)

	usageMap := map[string]interface{}{
		"output_tokens": state.outputTokens,
	}
	if state.cacheTokens > 0 {
		usageMap["cache_read_input_tokens"] = state.cacheTokens
	}

	event := map[string]interface{}{
		"type":  eventTypeMessageDelta,
		"delta": deltaMap,
		"usage": usageMap,
	}
	sendAnthropicStreamEvent(c, eventTypeMessageDelta, event, flusher)
}

// sendMessageStop sends message_stop event
func sendMessageStop(c *gin.Context, messageID, model string, state *streamState, stopReason string, flusher http.Flusher) {
	sendAnthropicStreamEvent(c, eventTypeMessageStop, anthropicMessageStopEvent{Type: eventTypeMessageStop}, flusher)
}

// sendContentBlockStart sends a content_block_start event
func sendContentBlockStart(c *gin.Context, index int, block anthropicWireContentBlock, flusher http.Flusher) {
	event := anthropicContentBlockStartEvent{
		Type:         eventTypeContentBlockStart,
		Index:        index,
		ContentBlock: block,
	}
	sendAnthropicStreamEvent(c, eventTypeContentBlockStart, event, flusher)
}

// sendContentBlockDelta sends a content_block_delta event
func sendContentBlockDelta(c *gin.Context, index int, delta anthropicWireDelta, flusher http.Flusher) {
	event := anthropicContentBlockDeltaEvent{
		Type:  eventTypeContentBlockDelta,
		Index: index,
		Delta: delta,
	}
	sendAnthropicStreamEvent(c, eventTypeContentBlockDelta, event, flusher)
}

// sendContentBlockStop sends a content_block_stop event and marks the block as stopped
func sendContentBlockStop(c *gin.Context, state *streamState, index int, flusher http.Flusher) {
	event := anthropicContentBlockStopEvent{
		Type:  eventTypeContentBlockStop,
		Index: index,
	}
	sendAnthropicStreamEvent(c, eventTypeContentBlockStop, event, flusher)
	state.stoppedBlocks[index] = true
}

// sendAnthropicV1MessageStart sends a message_start event for a simple single-text-block response.
func sendAnthropicV1MessageStart(c *gin.Context, messageID, model string, flusher http.Flusher) {
	event := newAnthropicMessageStartEvent(messageID, model, 0)
	sendAnthropicStreamEvent(c, eventTypeMessageStart, event, flusher)
}

// sendAnthropicV1ContentBlockStart sends a content_block_start event at index 0 with an empty text block.
func sendAnthropicV1ContentBlockStart(c *gin.Context, flusher http.Flusher) {
	event := anthropicContentBlockStartEvent{
		Type:         eventTypeContentBlockStart,
		Index:        0,
		ContentBlock: anthropicTextBlockStart(),
	}
	sendAnthropicStreamEvent(c, eventTypeContentBlockStart, event, flusher)
}

// sendAnthropicV1ContentBlockDelta sends a text_delta content_block_delta event at index 0.
func sendAnthropicV1ContentBlockDelta(c *gin.Context, text string, flusher http.Flusher) {
	event := anthropicContentBlockDeltaEvent{
		Type:  eventTypeContentBlockDelta,
		Index: 0,
		Delta: anthropicTextDelta(text),
	}
	sendAnthropicStreamEvent(c, eventTypeContentBlockDelta, event, flusher)
}

// sendAnthropicV1ContentBlockStop sends a content_block_stop event at index 0.
func sendAnthropicV1ContentBlockStop(c *gin.Context, flusher http.Flusher) {
	event := anthropicContentBlockStopEvent{
		Type:  eventTypeContentBlockStop,
		Index: 0,
	}
	sendAnthropicStreamEvent(c, eventTypeContentBlockStop, event, flusher)
}

// sendAnthropicV1MessageStop sends a message_delta usage event followed by message_stop.
func sendAnthropicV1MessageStop(c *gin.Context, usage *protocol.TokenUsage, flusher http.Flusher) {
	if usage == nil {
		usage = protocol.ZeroTokenUsage()
	}
	deltaEvent := map[string]interface{}{
		"type": eventTypeMessageDelta,
		"delta": map[string]interface{}{
			"stop_reason":   anthropicStopReasonEndTurn,
			"stop_sequence": nil,
		},
		"usage": usage.ToAnthropicMessageDeltaUsageMap(),
	}
	sendAnthropicStreamEvent(c, eventTypeMessageDelta, deltaEvent, flusher)

	sendAnthropicStreamEvent(c, eventTypeMessageStop, anthropicMessageStopEvent{Type: eventTypeMessageStop}, flusher)
}

// SendAnthropicPolicyRefusal handles a policy block before the first byte.
// Claude Code retries a 400 api_error but stops on a permission error.
func SendAnthropicPolicyRefusal(c *gin.Context, err error) bool {
	var api *openai.Error
	if !errors.As(err, &api) || !protocol.IsCodexPolicyCode(api.Code) {
		return false
	}
	protocol.CaptureProbeError(c.Request, err, false)
	c.Error(protocol.LoggableUpstreamError(err)).SetType(gin.ErrorTypePublic)
	c.Header("x-should-retry", "false")
	c.JSON(http.StatusForbidden, gin.H{"type": "error", "error": protocol.ErrorDetail{
		Type: "permission_error", Message: api.Message, Code: api.Code,
	}})
	return true
}
