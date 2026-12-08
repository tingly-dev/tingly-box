package stream

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/openai/openai-go/v4"
	openaistream "github.com/openai/openai-go/v4/packages/ssestream"
	"github.com/sirupsen/logrus"
	"google.golang.org/genai"

	"github.com/tingly-dev/tingly-box/internal/protocol/nonstream"
)

// HandleOpenAIToGoogleStreamResponse processes OpenAI streaming events and converts them to Google format
// This handler writes Google-format streaming responses to the gin.Context
func HandleOpenAIToGoogleStreamResponse(c *gin.Context, stream *openaistream.Stream[openai.ChatCompletionChunk], responseModel string) error {
	logrus.WithContext(c.Request.Context()).Debug("Starting OpenAI to Google streaming response handler")
	defer func() {
		if r := recover(); r != nil {
			logrus.WithContext(c.Request.Context()).Errorf("Panic in OpenAI to Google streaming handler: %v", r)
			if c.Writer != nil {
				c.Writer.WriteHeader(http.StatusInternalServerError)
				c.Writer.Write([]byte("error: Internal streaming error\n"))
				if flusher, ok := c.Writer.(http.Flusher); ok {
					flusher.Flush()
				}
			}
		}
		if stream != nil {
			if err := stream.Close(); err != nil {
				logrus.WithContext(c.Request.Context()).Errorf("Error closing OpenAI stream: %v", err)
			}
		}
		logrus.WithContext(c.Request.Context()).Info("Finished OpenAI to Google streaming response handler")
	}()

	// Set SSE headers
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("Access-Control-Allow-Origin", "*")

	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		return errors.New("Streaming not supported by this connection")
	}

	// Google format sends GenerateContentResponse objects as JSON
	// Each chunk contains incremental content

	// Track streaming state
	var (
		currentContent   strings.Builder
		currentToolCalls []map[string]interface{}
		outputTokens     int64
	)

	// Process the stream
	for stream.Next() {
		chunk := stream.Current()

		// Check if we have choices
		if len(chunk.Choices) == 0 {
			if chunk.Usage.CompletionTokens > 0 {
				outputTokens = chunk.Usage.CompletionTokens
			}
			continue
		}

		choice := chunk.Choices[0]
		delta := choice.Delta

		// Handle content delta
		if delta.Content != "" {
			currentContent.WriteString(delta.Content)

			// Send incremental response
			googleResp := &genai.GenerateContentResponse{
				Candidates: []*genai.Candidate{
					{
						Content: &genai.Content{
							Role: "model",
							Parts: []*genai.Part{
								genai.NewPartFromText(currentContent.String()),
							},
						},
						FinishReason: "",
						Index:        0,
					},
				},
			}
			sendGoogleStreamChunk(c, googleResp, flusher)
		}

		// Handle tool_calls delta
		if len(delta.ToolCalls) > 0 {
			for _, toolCall := range delta.ToolCalls {
				// For simplicity, send the current state of tool calls
				// In a more complex implementation, you'd track incremental updates
				var argsInput map[string]interface{}
				if toolCall.Function.Arguments != "" {
					_ = json.Unmarshal([]byte(toolCall.Function.Arguments), &argsInput)
				}

				currentToolCalls = append(currentToolCalls, map[string]interface{}{
					"id":   toolCall.ID,
					"name": toolCall.Function.Name,
					"args": argsInput,
				})

				// Send incremental response with tool calls
				parts := []*genai.Part{}
				if currentContent.Len() > 0 {
					parts = append(parts, genai.NewPartFromText(currentContent.String()))
				}
				for _, tc := range currentToolCalls {
					if name, ok := tc["name"].(string); ok {
						if args, ok := tc["args"].(map[string]interface{}); ok {
							if id, ok := tc["id"].(string); ok {
								parts = append(parts, &genai.Part{
									FunctionCall: &genai.FunctionCall{
										ID:   id,
										Name: name,
										Args: args,
									},
								})
							}
						}
					}
				}

				googleResp := &genai.GenerateContentResponse{
					Candidates: []*genai.Candidate{
						{
							Content: &genai.Content{
								Role:  "model",
								Parts: parts,
							},
							FinishReason: "",
							Index:        0,
						},
					},
				}
				sendGoogleStreamChunk(c, googleResp, flusher)
			}
		}

		// Track usage
		if chunk.Usage.CompletionTokens > 0 {
			outputTokens = chunk.Usage.CompletionTokens
		}

		// Handle finish_reason (last chunk)
		if choice.FinishReason != "" {
			// Send final response with finish reason
			parts := []*genai.Part{}
			if currentContent.Len() > 0 {
				parts = append(parts, genai.NewPartFromText(currentContent.String()))
			}
			for _, tc := range currentToolCalls {
				if name, ok := tc["name"].(string); ok {
					if args, ok := tc["args"].(map[string]interface{}); ok {
						if id, ok := tc["id"].(string); ok {
							parts = append(parts, &genai.Part{
								FunctionCall: &genai.FunctionCall{
									ID:   id,
									Name: name,
									Args: args,
								},
							})
						}
					}
				}
			}

			googleResp := &genai.GenerateContentResponse{
				Candidates: []*genai.Candidate{
					{
						Content: &genai.Content{
							Role:  "model",
							Parts: parts,
						},
						FinishReason: nonstream.MapOpenAIFinishReasonToGoogle(choice.FinishReason),
						Index:        0,
					},
				},
				UsageMetadata: &genai.GenerateContentResponseUsageMetadata{
					CandidatesTokenCount: int32(outputTokens),
				},
			}
			sendGoogleStreamChunk(c, googleResp, flusher)
			return nil
		}
	}

	// Check for stream errors
	if err := stream.Err(); err != nil {
		logrus.WithContext(c.Request.Context()).Errorf("OpenAI stream error: %v", err)
		return nil
	}

	return nil
}
