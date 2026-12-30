package nonstream

import (
	"encoding/json"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"google.golang.org/genai"

	"github.com/tingly-dev/tingly-box/internal/protocol/ids"
	protocolusage "github.com/tingly-dev/tingly-box/internal/protocol/usage"
)

// HandleGoogleToAnthropicBeta converts Google GenerateContentResponse to Anthropic beta format
func HandleGoogleToAnthropicBeta(googleResp *genai.GenerateContentResponse, responseModel string) anthropic.BetaMessage {
	if googleResp == nil {
		return anthropic.BetaMessage{}
	}

	// Build response JSON
	responseJSON := map[string]interface{}{
		"id":            ids.Message(),
		"type":          "message",
		"role":          "assistant",
		"content":       []map[string]interface{}{},
		"model":         responseModel,
		"stop_reason":   anthropic.BetaStopReasonEndTurn,
		"stop_sequence": "",
		"usage": map[string]interface{}{
			"input_tokens":  0,
			"output_tokens": 0,
		},
	}

	var contentBlocks []map[string]interface{}

	// Process first candidate
	if len(googleResp.Candidates) > 0 {
		candidate := googleResp.Candidates[0]

		if candidate.Content != nil {
			for _, part := range candidate.Content.Parts {
				if part.Text != "" {
					contentBlocks = append(contentBlocks, map[string]interface{}{
						"type": "text",
						"text": part.Text,
					})
				}

				if part.FunctionCall != nil {
					contentBlocks = append(contentBlocks, map[string]interface{}{
						"type":  "tool_use",
						"id":    part.FunctionCall.ID,
						"name":  part.FunctionCall.Name,
						"input": part.FunctionCall.Args,
					})
				}
			}
		}

		// Map stop reason
		responseJSON["stop_reason"] = MapGoogleFinishReasonToAnthropicBeta(candidate.FinishReason)
	}

	responseJSON["content"] = contentBlocks

	// Add usage info if available. Gemini's prompt count includes the cached
	// content; Anthropic's input_tokens leaves the cache reads out.
	if usage := protocolusage.FromGoogle(googleResp.UsageMetadata); usage != nil {
		responseJSON["usage"] = usage.ToAnthropicUsageMap()
	}

	// Marshal and unmarshal to create proper BetaMessage struct
	jsonBytes, _ := json.Marshal(responseJSON)
	var msg anthropic.BetaMessage
	json.Unmarshal(jsonBytes, &msg)

	return msg
}

func MapGoogleFinishReasonToAnthropicBeta(reason genai.FinishReason) anthropic.BetaStopReason {
	switch reason {
	case genai.FinishReasonStop:
		return anthropic.BetaStopReasonEndTurn
	case genai.FinishReasonMaxTokens:
		return anthropic.BetaStopReasonMaxTokens
	case genai.FinishReasonSafety:
		return anthropic.BetaStopReasonRefusal
	case genai.FinishReasonRecitation, genai.FinishReasonLanguage, genai.FinishReasonOther,
		genai.FinishReasonBlocklist, genai.FinishReasonProhibitedContent, genai.FinishReasonSPII,
		genai.FinishReasonMalformedFunctionCall, genai.FinishReasonUnexpectedToolCall,
		genai.FinishReasonImageSafety, genai.FinishReasonImageProhibitedContent,
		genai.FinishReasonImageRecitation, genai.FinishReasonImageOther, genai.FinishReasonNoImage,
		// FinishReasonContinuation is an intermediate hop marker the SDK clears
		// before yielding a response when automatic continuation is enabled
		// (the default since go-genai v1.74.0) — should never reach here.
		genai.FinishReasonContinuation:
		return anthropic.BetaStopReasonEndTurn
	default:
		return anthropic.BetaStopReasonEndTurn
	}
}
