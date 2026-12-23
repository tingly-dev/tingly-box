package stream

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"google.golang.org/genai"

	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/protocol/ids"
	"github.com/tingly-dev/tingly-box/internal/protocol/nonstream"
	protocolusage "github.com/tingly-dev/tingly-box/internal/protocol/usage"
)

// HandleGoogleToAnthropicBetaStreamResponse processes Google streaming events and converts them to Anthropic beta format.
// Returns UsageStat containing token usage information for tracking.
func HandleGoogleToAnthropicBetaStreamResponse(c *gin.Context, stream iter.Seq2[*genai.GenerateContentResponse, error], responseModel string) (*protocol.TokenUsage, error) {
	logrus.WithContext(c.Request.Context()).Info("Starting Google to Anthropic beta streaming response handler")
	defer func() {
		if r := recover(); r != nil {
			logrus.WithContext(c.Request.Context()).Errorf("Panic in Google to Anthropic beta streaming handler: %v", r)
			if c.Writer != nil {
				c.Writer.WriteHeader(http.StatusInternalServerError)
				c.Writer.Write([]byte("event: error\ndata: {\"error\":{\"message\":\"Internal streaming error\",\"type\":\"internal_error\"}}\n\n"))
				if flusher, ok := c.Writer.(http.Flusher); ok {
					flusher.Flush()
				}
			}
		}
		logrus.WithContext(c.Request.Context()).Info("Finished Google to Anthropic beta streaming response handler")
	}()

	// Set SSE headers
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("Access-Control-Allow-Origin", "*")

	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		return protocol.ZeroTokenUsage(), errors.New("streaming not supported by this connection")
	}

	// Generate message ID for Anthropic beta format
	messageID := ids.Message()

	// Track streaming state
	var (
		textBlockIndex = -1
		toolBlockIndex = -1
		hasTool        = false
		usage          = protocol.ZeroTokenUsage()
	)

	// Prime the upstream before committing headers so authentication and
	// other pre-stream failures retain their HTTP status and can fail over.
	next, stop := iter.Pull2(stream)
	defer stop()
	first, firstErr, ok := next()
	if firstErr != nil {
		return usage, firstErr
	}
	if !ok {
		return usage, fmt.Errorf("Google stream ended without a finish reason")
	}
	stream = func(yield func(*genai.GenerateContentResponse, error) bool) {
		if !yield(first, nil) {
			return
		}
		for {
			value, err, more := next()
			if !more || !yield(value, err) {
				return
			}
		}
	}

	// Send message_start event first.
	// First SSE byte for this stream — open the failover gate so buffered
	// output flushes and subsequent writes pass straight through.
	protocol.CommitFirstChunk(c)
	sendAnthropicStreamEvent(c, eventTypeMessageStart, newAnthropicMessageStartEvent(messageID, responseModel, 0), flusher)

	// Process the stream
	for googleResp, err := range stream {
		// Check context cancellation
		select {
		case <-c.Request.Context().Done():
			logrus.WithContext(c.Request.Context()).Debug("Client disconnected, stopping Google to Anthropic beta stream")
			return usage, nil
		default:
		}

		if err != nil {
			// Check if it was a client cancellation
			if errors.Is(err, context.Canceled) {
				logrus.WithContext(c.Request.Context()).Debug("Google stream canceled by client")
				return usage, nil
			}
			logrus.WithContext(c.Request.Context()).Errorf("Google stream error: %v", err)
			errorEvent := BuildErrorEvent(err, "stream_failed")
			sendAnthropicStreamEvent(c, "error", errorEvent, flusher)
			return usage, err
		}

		// Process candidates
		if len(googleResp.Candidates) > 0 {
			candidate := googleResp.Candidates[0]

			// Extract content
			if candidate.Content != nil {
				for _, part := range candidate.Content.Parts {
					// Handle text parts
					if part.Text != "" && !part.Thought {
						// Send content_block_start for text on first occurrence
						if textBlockIndex == -1 {
							toolBlockIndex++
							textBlockIndex = toolBlockIndex
							sendAnthropicStreamEvent(c, eventTypeContentBlockStart, anthropicContentBlockStartEvent{
								Type:         eventTypeContentBlockStart,
								Index:        textBlockIndex,
								ContentBlock: anthropicTextBlockStart(),
							}, flusher)
						}

						// Send content_block_delta with text
						sendAnthropicStreamEvent(c, eventTypeContentBlockDelta, anthropicContentBlockDeltaEvent{
							Type:  eventTypeContentBlockDelta,
							Index: textBlockIndex,
							Delta: anthropicTextDelta(part.Text),
						}, flusher)
					}

					// Handle function calls
					if part.FunctionCall != nil {
						if textBlockIndex != -1 {
							sendAnthropicStreamEvent(c, eventTypeContentBlockStop, anthropicContentBlockStopEvent{Type: eventTypeContentBlockStop, Index: textBlockIndex}, flusher)
							textBlockIndex = -1
						}
						toolBlockIndex++
						hasTool = true
						callID := part.FunctionCall.ID
						if callID == "" {
							callID = ids.New("toolu_")
						}
						// Send content_block_start for tool_use
						sendAnthropicStreamEvent(c, eventTypeContentBlockStart, anthropicContentBlockStartEvent{
							Type:         eventTypeContentBlockStart,
							Index:        toolBlockIndex,
							ContentBlock: anthropicToolUseBlockStartWithInput(callID, part.FunctionCall.Name, part.FunctionCall.Args),
						}, flusher)

						// Send content_block_stop for this tool block
						sendAnthropicStreamEvent(c, eventTypeContentBlockStop, anthropicContentBlockStopEvent{
							Type:  eventTypeContentBlockStop,
							Index: toolBlockIndex,
						}, flusher)
					}
				}
			}

			// Check for finish reason
			if candidate.FinishReason != "" {
				stopReason := nonstream.MapGoogleFinishReasonToAnthropicBeta(candidate.FinishReason)
				if hasTool && candidate.FinishReason == genai.FinishReasonStop {
					stopReason = "tool_use"
				}

				// Send content_block_stop for text if applicable
				if textBlockIndex != -1 {
					sendAnthropicStreamEvent(c, eventTypeContentBlockStop, anthropicContentBlockStopEvent{
						Type:  eventTypeContentBlockStop,
						Index: textBlockIndex,
					}, flusher)
				}

				// Collect usage info
				if googleResp.UsageMetadata != nil {
					usage = protocolusage.FromGoogle(googleResp.UsageMetadata)
				}

				// Send message_delta with stop reason and usage
				messageDeltaEvent := map[string]interface{}{
					"type": eventTypeMessageDelta,
					"delta": map[string]interface{}{
						"stop_reason":   string(stopReason),
						"stop_sequence": "",
					},
					"usage": usage.ToAnthropicMessageDeltaUsageMap(),
				}
				sendAnthropicStreamEvent(c, eventTypeMessageDelta, messageDeltaEvent, flusher)

				// Send message_stop
				messageStopEvent := map[string]interface{}{
					"type": eventTypeMessageStop,
					"message": map[string]interface{}{
						"id":            messageID,
						"type":          "message",
						"role":          "assistant",
						"content":       []interface{}{},
						"model":         responseModel,
						"stop_reason":   string(stopReason),
						"stop_sequence": "",
						"usage":         usage.ToAnthropicMessageDeltaUsageMap(),
					},
				}
				sendAnthropicStreamEvent(c, eventTypeMessageStop, messageStopEvent, flusher)

				// Send final simple data with type (without event, aka empty)
				c.SSEvent("", map[string]interface{}{"type": eventTypeMessageStop})
				flusher.Flush()
				return usage, nil
			}
		}

		// Track usage
		if googleResp.UsageMetadata != nil {
			usage = protocolusage.FromGoogle(googleResp.UsageMetadata)
		}
	}

	err := fmt.Errorf("Google stream ended without a finish reason")
	sendAnthropicStreamEvent(c, "error", BuildErrorEvent(err, "stream_failed"), flusher)
	return usage, err
}
