package stream

import (
	"errors"
	"net/http"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"
	anthropicstream "github.com/anthropics/anthropic-sdk-go/v2/packages/ssestream"
	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"google.golang.org/genai"

	"github.com/tingly-dev/tingly-box/internal/protocol/nonstream"
)

// HandleAnthropicToGoogleStreamResponse processes Anthropic streaming events and converts them to Google format
func HandleAnthropicToGoogleStreamResponse(c *gin.Context, stream *anthropicstream.Stream[anthropic.MessageStreamEventUnion], responseModel string) error {
	logrus.WithContext(c.Request.Context()).Info("Starting Anthropic to Google streaming response handler")
	defer func() {
		if r := recover(); r != nil {
			logrus.WithContext(c.Request.Context()).Errorf("Panic in Anthropic to Google streaming handler: %v", r)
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
				logrus.WithContext(c.Request.Context()).Errorf("Error closing Anthropic stream: %v", err)
			}
		}
		logrus.WithContext(c.Request.Context()).Info("Finished Anthropic to Google streaming response handler")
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
	var (
		currentContent   strings.Builder
		currentToolCalls []map[string]interface{}
		outputTokens     int64
	)

	// Process the stream
	for stream.Next() {
		event := stream.Current()

		switch event.Type {
		case "content_block_delta":
			// Text delta - send as Google chunk
			if event.Delta.Type == "text_delta" && event.Delta.Text != "" {
				currentContent.WriteString(event.Delta.Text)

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

		case "content_block_start":
			if event.ContentBlock.Type == "tool_use" {
				// New tool use block
				currentToolCalls = append(currentToolCalls, map[string]interface{}{
					"id":   event.ContentBlock.ID,
					"name": event.ContentBlock.Name,
					"args": event.ContentBlock.Input,
				})

				// Send with tool call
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

		case "message_delta":
			// Message delta (includes usage info)
			if event.Usage.OutputTokens != 0 {
				outputTokens = event.Usage.OutputTokens
			}

		case "message_stop":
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
						FinishReason: nonstream.MapAnthropicFinishReasonToGoogle("end_turn"),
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
		logrus.WithContext(c.Request.Context()).Errorf("Anthropic stream error: %v", err)
		return nil
	}

	return nil
}
