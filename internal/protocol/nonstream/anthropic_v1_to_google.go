package nonstream

import (
	"encoding/json"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"google.golang.org/genai"
)

// HandleAnthropicToGoogle converts Anthropic Message to Google format
func HandleAnthropicToGoogle(anthropicResp *anthropic.Message) *genai.GenerateContentResponse {
	if anthropicResp == nil {
		return nil
	}

	googleResp := &genai.GenerateContentResponse{
		Candidates:    []*genai.Candidate{},
		UsageMetadata: &genai.GenerateContentResponseUsageMetadata{},
	}

	candidate := &genai.Candidate{
		Content: &genai.Content{
			Role:  "model",
			Parts: []*genai.Part{},
		},
		FinishReason: MapAnthropicFinishReasonToGoogle(string(anthropicResp.StopReason)),
		Index:        0,
	}

	// Process content blocks
	for _, block := range anthropicResp.Content {
		if block.Type == "text" {
			candidate.Content.Parts = append(candidate.Content.Parts, genai.NewPartFromText(block.Text))
		} else if block.Type == "tool_use" {
			var argsInput map[string]interface{}
			_ = json.Unmarshal(block.Input, &argsInput)

			candidate.Content.Parts = append(candidate.Content.Parts, &genai.Part{
				FunctionCall: &genai.FunctionCall{
					ID:   block.ID,
					Name: block.Name,
					Args: argsInput,
				},
			})
		}
	}

	googleResp.Candidates = append(googleResp.Candidates, candidate)

	// Add usage metadata
	googleResp.UsageMetadata.PromptTokenCount = int32(anthropicResp.Usage.InputTokens)
	googleResp.UsageMetadata.CandidatesTokenCount = int32(anthropicResp.Usage.OutputTokens)
	googleResp.UsageMetadata.TotalTokenCount = int32(anthropicResp.Usage.InputTokens + anthropicResp.Usage.OutputTokens)

	return googleResp
}

func MapAnthropicFinishReasonToGoogle(reason string) genai.FinishReason {
	switch reason {
	case "end_turn":
		return genai.FinishReasonStop
	case "max_tokens":
		return genai.FinishReasonMaxTokens
	case "tool_use":
		return genai.FinishReasonStop
	case "content_filter":
		return genai.FinishReasonSafety
	default:
		return genai.FinishReasonOther
	}
}
