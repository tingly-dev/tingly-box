package nonstream

import (
	"encoding/json"
	"fmt"

	"github.com/openai/openai-go/v4"
	"github.com/tingly-dev/tingly-box/internal/protocol/ids"
	"github.com/tingly-dev/tingly-box/internal/protocol/toolnamespace"
	"github.com/tingly-dev/tingly-box/internal/protocol/usage"
	"github.com/tingly-dev/tingly-box/internal/protocol/wire"
	"google.golang.org/genai"
)

// GoogleFunctionCallArguments converts a complete Google function call.
func GoogleFunctionCallArguments(call *genai.FunctionCall) (string, error) {
	if call == nil || call.Name == "" || len(call.PartialArgs) != 0 || (call.WillContinue != nil && *call.WillContinue) {
		return "", fmt.Errorf("unsupported incomplete Google function call")
	}
	if call.Args == nil {
		return "{}", nil
	}
	raw, err := json.Marshal(call.Args)
	return string(raw), err
}

// BuildGoogleResponses translates Google output into the existing Responses wire
// contract. Thought text isn't ordinary assistant output and is not exposed.
func BuildGoogleResponses(resp *genai.GenerateContentResponse, model string, namespaces toolnamespace.Index) (wire.ResponsesWireResponse, error) {
	if resp == nil {
		return wire.ResponsesWireResponse{}, fmt.Errorf("empty Google response")
	}
	chat := &openai.ChatCompletion{}
	if len(resp.Candidates) > 0 && resp.Candidates[0] != nil {
		candidate := resp.Candidates[0]
		finish := MapGoogleFinishReasonToResponsesChat(candidate.FinishReason)
		if finish == "" {
			return wire.ResponsesWireResponse{}, fmt.Errorf("Google response has no terminal finish reason")
		}
		choice := openai.ChatCompletionChoice{FinishReason: finish}
		seen := map[string]bool{}
		if candidate.Content != nil {
			for _, part := range candidate.Content.Parts {
				if part == nil {
					continue
				}
				if !part.Thought {
					choice.Message.Content += part.Text
				}
				if part.FunctionCall != nil {
					args, err := GoogleFunctionCallArguments(part.FunctionCall)
					if err != nil {
						return wire.ResponsesWireResponse{}, err
					}
					id := part.FunctionCall.ID
					if id == "" {
						id = ids.Call()
					}
					if seen[id] {
						return wire.ResponsesWireResponse{}, fmt.Errorf("duplicate Google function call ID")
					}
					seen[id] = true
					var call openai.ChatCompletionMessageToolCallUnion
					raw, _ := json.Marshal(map[string]any{"id": id, "type": "function", "function": map[string]string{"name": part.FunctionCall.Name, "arguments": args}})
					if err := json.Unmarshal(raw, &call); err != nil {
						return wire.ResponsesWireResponse{}, err
					}
					choice.Message.ToolCalls = append(choice.Message.ToolCalls, call)
				}
			}
		}
		chat.Choices = append(chat.Choices, choice)
	} else if resp.PromptFeedback != nil && resp.PromptFeedback.BlockReason != "" {
		chat.Choices = append(chat.Choices, openai.ChatCompletionChoice{FinishReason: "content_filter"})
	} else {
		return wire.ResponsesWireResponse{}, fmt.Errorf("Google response has no candidate")
	}
	result := ConvertChatToResponsesWire(chat, model, model, namespaces)
	result.Usage = usage.ToResponsesUsageWire(usage.FromGoogle(resp.UsageMetadata))
	return result, nil
}

// MapGoogleFinishReasonToResponsesChat preserves incomplete semantics when
// adapting Google into the existing Responses event state machine.
func MapGoogleFinishReasonToResponsesChat(reason genai.FinishReason) string {
	switch reason {
	case genai.FinishReasonStop:
		return "stop"
	case genai.FinishReasonMaxTokens:
		return "length"
	case "", genai.FinishReasonContinuation:
		return ""
	default:
		return "content_filter"
	}
}
