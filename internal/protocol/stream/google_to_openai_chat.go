package stream

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"google.golang.org/genai"

	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/protocol/ids"
	"github.com/tingly-dev/tingly-box/internal/protocol/nonstream"
	protocolusage "github.com/tingly-dev/tingly-box/internal/protocol/usage"
)

// HandleGoogleToOpenAIStreamResponse processes Google streaming events and converts them to OpenAI format
func HandleGoogleToOpenAIStreamResponse(c *gin.Context, stream iter.Seq2[*genai.GenerateContentResponse, error], responseModel string) (*protocol.TokenUsage, error) {
	logrus.WithContext(c.Request.Context()).Info("Starting Google to OpenAI streaming response handler")
	defer func() {
		if r := recover(); r != nil {
			logrus.WithContext(c.Request.Context()).Errorf("Panic in Google to OpenAI streaming handler: %v", r)
			if c.Writer != nil {
				c.Writer.WriteHeader(http.StatusInternalServerError)
				c.Writer.Write([]byte("data: {\"error\":{\"message\":\"Internal streaming error\",\"type\":\"internal_error\"}}\n\n"))
				if flusher, ok := c.Writer.(http.Flusher); ok {
					flusher.Flush()
				}
			}
		}
		logrus.WithContext(c.Request.Context()).Info("Finished Google to OpenAI streaming response handler")
	}()

	// Set SSE headers
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("Access-Control-Allow-Origin", "*")

	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		return nil, errors.New("Streaming not supported by this connection")
	}

	// Track streaming state
	var (
		chatID     = fmt.Sprintf("chatcmpl-%d", time.Now().Unix())
		created    = time.Now().Unix()
		toolCalls  []map[string]interface{}
		hasStarted bool
		usage      *protocol.TokenUsage
	)

	// Process the stream
	for googleResp, err := range stream {
		// Check context cancellation
		select {
		case <-c.Request.Context().Done():
			logrus.WithContext(c.Request.Context()).Debug("Client disconnected, stopping Google to OpenAI stream")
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
			if hasStarted {
				sendOpenAIStreamError(c, protocol.UpstreamMessage(err), "stream_error")
				flusher.Flush()
			}
			return usage, err
		}

		if u := protocolusage.FromGoogle(googleResp.UsageMetadata); u != nil {
			usage = u
		}

		// Send initial chunk if not already sent
		if !hasStarted {
			// First SSE byte for this stream — open the failover gate so
			// buffered output flushes and later writes pass straight through.
			protocol.CommitFirstChunk(c)
			chunk := map[string]interface{}{
				"id":      chatID,
				"object":  "chat.completion.chunk",
				"created": created,
				"model":   responseModel,
				"choices": []map[string]interface{}{
					{
						"index":         0,
						"delta":         map[string]interface{}{"role": "assistant"},
						"finish_reason": nil,
					},
				},
			}
			sendOpenAIStreamChunkForce(c, chunk)
			hasStarted = true
		}

		// Process candidates
		if len(googleResp.Candidates) > 0 {
			candidate := googleResp.Candidates[0]

			// Extract content
			if candidate.Content != nil {
				for _, part := range candidate.Content.Parts {
					// Handle text parts
					if part.Text != "" && !part.Thought {
						// Send text delta
						chunk := map[string]interface{}{
							"id":      chatID,
							"object":  "chat.completion.chunk",
							"created": created,
							"model":   responseModel,
							"choices": []map[string]interface{}{
								{
									"index": 0,
									"delta": map[string]interface{}{
										"content": part.Text,
									},
									"finish_reason": nil,
								},
							},
						}
						sendOpenAIStreamChunkForce(c, chunk)
					}

					// Handle function calls
					if part.FunctionCall != nil {
						callID := part.FunctionCall.ID
						if callID == "" {
							callID = ids.Call()
						}
						toolCall := map[string]interface{}{
							"index": len(toolCalls),
							"id":    callID,
							"type":  "function",
							"function": map[string]interface{}{
								"name": part.FunctionCall.Name,
							},
						}
						// Marshal args to JSON string
						if argsBytes, err := json.Marshal(part.FunctionCall.Args); err == nil {
							toolCall["function"].(map[string]interface{})["arguments"] = string(argsBytes)
						}
						toolCalls = append(toolCalls, toolCall)

						// Send tool_calls delta
						chunk := map[string]interface{}{
							"id":      chatID,
							"object":  "chat.completion.chunk",
							"created": created,
							"model":   responseModel,
							"choices": []map[string]interface{}{
								{
									"index": 0,
									"delta": map[string]interface{}{
										"tool_calls": []map[string]interface{}{toolCall},
									},
									"finish_reason": nil,
								},
							},
						}
						sendOpenAIStreamChunkForce(c, chunk)
					}
				}
			}

			// Check for finish reason
			if candidate.FinishReason != "" {
				finishReason := nonstream.MapGoogleFinishReasonToOpenAI(candidate.FinishReason)

				// If there were tool calls, set finish reason accordingly
				if len(toolCalls) > 0 && finishReason == "stop" {
					finishReason = "tool_calls"
				}

				// Send final chunk with finish reason and usage
				chunk := map[string]interface{}{
					"id":      chatID,
					"object":  "chat.completion.chunk",
					"created": created,
					"model":   responseModel,
					"choices": []map[string]interface{}{
						{
							"index":         0,
							"delta":         map[string]interface{}{},
							"finish_reason": finishReason,
						},
					},
				}

				// Add usage if available
				if usage != nil {
					chunk["usage"] = usage.ToOpenAIChatUsageMap()
				}

				sendOpenAIStreamChunkForce(c, chunk)
				// Send final [DONE] message
				c.Writer.Write([]byte("data: [DONE]\n\n"))
				flusher.Flush()
				return usage, nil
			}
		}
	}

	err := fmt.Errorf("Google stream ended without a finish reason")
	if hasStarted {
		sendOpenAIStreamError(c, err.Error(), "stream_error")
		flusher.Flush()
	}
	return usage, err
}
