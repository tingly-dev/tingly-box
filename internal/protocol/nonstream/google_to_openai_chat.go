package nonstream

import (
	"encoding/json"
	"fmt"
	"time"

	"google.golang.org/genai"

	"github.com/tingly-dev/tingly-box/internal/protocol/ids"
	protocolusage "github.com/tingly-dev/tingly-box/internal/protocol/usage"
)

// HandleGoogleToOpenAI converts Google GenerateContentResponse to OpenAI format
func HandleGoogleToOpenAI(googleResp *genai.GenerateContentResponse, responseModel string) map[string]interface{} {
	if googleResp == nil {
		return nil
	}

	// Get first candidate's content
	var textContent string
	var toolCalls []map[string]interface{}
	finishReason := "stop"

	if len(googleResp.Candidates) > 0 {
		candidate := googleResp.Candidates[0]

		// Extract text content
		if candidate.Content != nil {
			for _, part := range candidate.Content.Parts {
				if part.Text != "" && !part.Thought {
					textContent += part.Text
				}

				// Handle function calls
				if part.FunctionCall != nil {
					callID := part.FunctionCall.ID
					if callID == "" {
						callID = ids.Call()
					}
					toolCall := map[string]interface{}{
						"id":   callID,
						"type": "function",
						"function": map[string]interface{}{
							"name": part.FunctionCall.Name,
						},
					}
					// Marshal args to JSON string
					if argsBytes, err := json.Marshal(part.FunctionCall.Args); err == nil {
						toolCall["function"].(map[string]interface{})["arguments"] = string(argsBytes)
					}
					toolCalls = append(toolCalls, toolCall)
				}
			}
		}

		// Map finish reason
		finishReason = MapGoogleFinishReasonToOpenAI(candidate.FinishReason)
	}

	// Build message
	message := make(map[string]interface{})
	message["role"] = "assistant"

	if textContent != "" {
		message["content"] = textContent
	}
	if len(toolCalls) > 0 {
		message["tool_calls"] = toolCalls
		if finishReason == "stop" {
			finishReason = "tool_calls"
		}
	}

	// Build response
	response := map[string]interface{}{
		"id":      fmt.Sprintf("chatcmpl-%d", time.Now().Unix()),
		"object":  "chat.completion",
		"created": time.Now().Unix(),
		"model":   responseModel,
		"choices": []map[string]interface{}{
			{
				"index":         0,
				"message":       message,
				"finish_reason": finishReason,
			},
		},
		"usage": map[string]interface{}{
			"prompt_tokens":     0,
			"completion_tokens": 0,
			"total_tokens":      0,
		},
	}

	// Add usage info if available
	if usage := protocolusage.FromGoogle(googleResp.UsageMetadata); usage != nil {
		response["usage"] = usage.ToOpenAIChatUsageMap()
	}

	return response
}

func MapGoogleFinishReasonToOpenAI(reason genai.FinishReason) string {
	switch reason {
	case genai.FinishReasonStop:
		return "stop"
	case genai.FinishReasonMaxTokens:
		return "length"
	case genai.FinishReasonSafety:
		return "content_filter"
	case genai.FinishReasonRecitation, genai.FinishReasonLanguage, genai.FinishReasonOther,
		genai.FinishReasonBlocklist, genai.FinishReasonProhibitedContent, genai.FinishReasonSPII,
		genai.FinishReasonMalformedFunctionCall, genai.FinishReasonUnexpectedToolCall,
		genai.FinishReasonImageSafety, genai.FinishReasonImageProhibitedContent,
		genai.FinishReasonImageRecitation, genai.FinishReasonImageOther, genai.FinishReasonNoImage,
		// FinishReasonContinuation is an intermediate hop marker the SDK clears
		// before yielding a response when automatic continuation is enabled
		// (the default since go-genai v1.74.0) — should never reach here.
		genai.FinishReasonContinuation:
		return "stop"
	default:
		return "stop"
	}
}
