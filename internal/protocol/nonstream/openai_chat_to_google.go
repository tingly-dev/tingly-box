package nonstream

import (
	"encoding/json"

	"github.com/openai/openai-go/v4"
	"google.golang.org/genai"
)

// HandleOpenAIToGoogle converts OpenAI ChatCompletion to Google format
func HandleOpenAIToGoogle(openaiResp *openai.ChatCompletion) *genai.GenerateContentResponse {
	if openaiResp == nil {
		return nil
	}

	googleResp := &genai.GenerateContentResponse{
		Candidates:    []*genai.Candidate{},
		UsageMetadata: &genai.GenerateContentResponseUsageMetadata{},
	}

	// Build candidate from first choice
	if len(openaiResp.Choices) > 0 {
		choice := openaiResp.Choices[0]
		candidate := &genai.Candidate{
			Content: &genai.Content{
				Role:  "model",
				Parts: []*genai.Part{},
			},
			FinishReason: MapOpenAIFinishReasonToGoogle(choice.FinishReason),
			Index:        0,
		}

		// Add text content
		if choice.Message.Content != "" {
			candidate.Content.Parts = append(candidate.Content.Parts, genai.NewPartFromText(choice.Message.Content))
		}

		// Add tool calls
		if len(choice.Message.ToolCalls) > 0 {
			for _, toolCall := range choice.Message.ToolCalls {
				var argsInput map[string]interface{}
				if toolCall.Function.Arguments != "" {
					_ = json.Unmarshal([]byte(toolCall.Function.Arguments), &argsInput)
				}

				candidate.Content.Parts = append(candidate.Content.Parts, &genai.Part{
					FunctionCall: &genai.FunctionCall{
						ID:   toolCall.ID,
						Name: toolCall.Function.Name,
						Args: argsInput,
					},
				})
			}
		}

		googleResp.Candidates = append(googleResp.Candidates, candidate)
	}

	// Add usage metadata
	googleResp.UsageMetadata.PromptTokenCount = int32(openaiResp.Usage.PromptTokens)
	googleResp.UsageMetadata.CandidatesTokenCount = int32(openaiResp.Usage.CompletionTokens)
	googleResp.UsageMetadata.TotalTokenCount = int32(openaiResp.Usage.TotalTokens)

	return googleResp
}

func MapOpenAIFinishReasonToGoogle(reason string) genai.FinishReason {
	switch reason {
	case "stop":
		return genai.FinishReasonStop
	case "length":
		return genai.FinishReasonMaxTokens
	case "content_filter":
		return genai.FinishReasonSafety
	case "tool_calls":
		return genai.FinishReasonStop
	default:
		return genai.FinishReasonOther
	}
}
