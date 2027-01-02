package nonstream

import (
	"net/http"
	"time"

	"github.com/tingly-dev/tingly-box/internal/protocol/ids"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/openai/openai-go/v4"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/protocol/toolnamespace"
	"github.com/tingly-dev/tingly-box/internal/protocol/usage"
	"github.com/tingly-dev/tingly-box/internal/protocol/wire"
)

// HandleOpenAIChatToResponses writes an OpenAI Chat response as Responses API format.
// Corresponds to stream.HandleOpenAIChatToResponsesStream.
func HandleOpenAIChatToResponses(hc *protocol.HandleContext, resp *openai.ChatCompletion, requestModel string) (*protocol.TokenUsage, error) {
	wireResp := ConvertChatToResponsesWire(resp, hc.ResponseModel, requestModel, hc.Namespaces)
	// Record both the raw Chat finish_reason and the translated Responses
	// termination for the output-token diagnostics (#2915).
	if resp != nil && len(resp.Choices) > 0 {
		protocol.RecordUpstreamTerminationFromGin(hc.GinContext, string(resp.Choices[0].FinishReason))
	}
	protocol.RecordTranslatedStopReason(hc.GinContext, responsesWireTerminationReason(wireResp))
	hc.GinContext.JSON(http.StatusOK, wireResp.ToMap())
	return usage.FromOpenAIChatCompletion(resp.Usage), nil
}

// HandleAnthropicBetaToResponses writes an Anthropic Beta response as Responses API format.
// Corresponds to stream.HandleAnthropicBetaToOpenAIResponsesStream.
func HandleAnthropicBetaToResponses(hc *protocol.HandleContext, resp *anthropic.BetaMessage, requestModel string) (*protocol.TokenUsage, error) {
	wireResp := ConvertAnthropicBetaToResponsesWire(resp, hc.ResponseModel, requestModel, hc.Namespaces)
	// Record the upstream stop_reason (this path reaches an Anthropic provider
	// directly) and the translated Responses termination (#2915).
	if resp != nil {
		protocol.RecordUpstreamTerminationFromGin(hc.GinContext, string(resp.StopReason))
	}
	protocol.RecordTranslatedStopReason(hc.GinContext, responsesWireTerminationReason(wireResp))
	hc.GinContext.JSON(http.StatusOK, wireResp.ToMap())
	return usage.FromAnthropicBetaMessage(resp.Usage), nil
}

// responsesWireTerminationReason folds a Responses wire response's status and
// incomplete_details into the single translated termination reason (#2915).
func responsesWireTerminationReason(resp wire.ResponsesWireResponse) string {
	incompleteReason := ""
	if resp.IncompleteDetails != nil {
		incompleteReason = resp.IncompleteDetails.Reason
	}
	return protocol.ResponsesTerminationReason(incompleteReason, resp.Status)
}

// BuildResponsesPayloadFromChat converts a Chat completion response to Responses API format.
func BuildResponsesPayloadFromChat(resp *openai.ChatCompletion, responseModel, actualModel string, namespaces toolnamespace.Index) map[string]any {
	return ConvertChatToResponsesWire(resp, responseModel, actualModel, namespaces).ToMap()
}

// ConvertChatToResponsesWire builds the typed Responses API output contract
// without routing protocol conversion through generic maps or JSON decoding.
func ConvertChatToResponsesWire(resp *openai.ChatCompletion, responseModel, actualModel string, namespaces toolnamespace.Index) wire.ResponsesWireResponse {
	model := responseModel
	if model == "" {
		model = actualModel
	}

	finishReason := ""
	messageContent := ""
	if len(resp.Choices) > 0 {
		messageContent = resp.Choices[0].Message.Content
		finishReason = string(resp.Choices[0].FinishReason)
	}

	status, incompleteReason := chatFinishReasonToResponsesStatus(finishReason)
	itemStatus := status

	output := []wire.ResponsesOutputItemWire{}
	if messageContent != "" {
		output = append(output, wire.ResponsesOutputItemWire{
			// The real Responses API always assigns output items an id;
			// strict clients (AI SDK zod) require it.
			ID:     ids.Message(),
			Type:   "message",
			Role:   "assistant",
			Status: itemStatus,
			Content: []wire.ResponsesContentPartWire{
				// The real Responses API always includes annotations on
				// output_text; strict clients (AI SDK zod) require it.
				{Type: "output_text", Text: messageContent, Annotations: []any{}},
			},
		})
	}
	if len(resp.Choices) > 0 {
		for _, toolCall := range resp.Choices[0].Message.ToolCalls {
			arguments := toolCall.Function.Arguments
			namespace, name := namespaces.Restore(toolCall.Function.Name)
			output = append(output, wire.ResponsesOutputItemWire{
				ID:        ids.FunctionCall(),
				CallID:    toolCall.ID,
				Type:      "function_call",
				Name:      name,
				Namespace: namespace,
				Arguments: &arguments,
				Status:    itemStatus,
			})
		}
	}

	// The canonical type owns the Responses usage shape, including the cache
	// read/write and reasoning detail a client would otherwise read as zeros.
	usageWire := usage.ToResponsesUsageWire(usage.FromOpenAIChatCompletion(resp.Usage))

	result := wire.ResponsesWireResponse{
		ID:        ids.Response(),
		Object:    "response",
		CreatedAt: time.Now().Unix(),
		Model:     model,
		Status:    status,
		Output:    output,
		Usage:     usageWire,
	}
	if incompleteReason != "" {
		result.IncompleteDetails = &wire.ResponsesIncompleteDetailsWire{
			Reason: incompleteReason,
		}
	}
	return result
}

func chatFinishReasonToResponsesStatus(finishReason string) (status, incompleteReason string) {
	switch finishReason {
	case "length":
		return "incomplete", "max_output_tokens"
	case "content_filter":
		return "incomplete", "content_filter"
	default:
		return "completed", ""
	}
}

// BuildResponsesPayloadFromAnthropicBeta converts an Anthropic Beta message response to Responses API format.
func BuildResponsesPayloadFromAnthropicBeta(resp *anthropic.BetaMessage, responseModel, actualModel string, namespaces toolnamespace.Index) map[string]any {
	return ConvertAnthropicBetaToResponsesWire(resp, responseModel, actualModel, namespaces).ToMap()
}

// ConvertAnthropicBetaToResponsesWire builds the typed Responses API output
// contract without coupling the Bridge to transport or SDK JSON internals.
func ConvertAnthropicBetaToResponsesWire(resp *anthropic.BetaMessage, responseModel, actualModel string, namespaces toolnamespace.Index) wire.ResponsesWireResponse {
	model := responseModel
	if model == "" {
		model = actualModel
	}

	status, incompleteReason := anthropicStopReasonToResponsesStatus(string(resp.StopReason))

	output := []wire.ResponsesOutputItemWire{}

	var textParts []wire.ResponsesContentPartWire
	for _, block := range resp.Content {
		if block.Type == "text" {
			if block.Text == "" {
				continue
			}
			textParts = append(textParts, wire.ResponsesContentPartWire{
				Type:        "output_text",
				Text:        block.Text,
				Annotations: []any{},
			})
		}
	}

	if len(textParts) > 0 {
		msgItem := wire.ResponsesOutputItemWire{
			ID:      ids.Message(),
			Type:    "message",
			Role:    "assistant",
			Status:  status,
			Content: textParts,
		}
		output = append(output, msgItem)
	}

	for _, block := range resp.Content {
		if block.Type != "tool_use" {
			continue
		}
		argsJSON := protocol.AnthropicToolInputJSON(block.RawJSON(), block.Input)
		namespace, name := namespaces.Restore(block.Name)
		output = append(output, wire.ResponsesOutputItemWire{
			Type:      "function_call",
			ID:        ids.FunctionCall(),
			CallID:    block.ID,
			Name:      name,
			Namespace: namespace,
			Arguments: &argsJSON,
			Status:    status,
		})
	}

	// Responses-API input_tokens is the TOTAL prompt cost, so normalizing the
	// Anthropic usage folds cache_creation into it and reports cache_read
	// separately — Anthropic cache_creation lands in the cache_write_tokens slot,
	// both being the premium-rate write portion of the prompt total.
	usageWire := usage.ToResponsesUsageWire(usage.FromAnthropicBetaMessage(resp.Usage))

	result := wire.ResponsesWireResponse{
		ID:        ids.Response(),
		Object:    "response",
		CreatedAt: time.Now().Unix(),
		Model:     model,
		Status:    status,
		Output:    output,
		Usage:     usageWire,
	}
	if incompleteReason != "" {
		result.IncompleteDetails = &wire.ResponsesIncompleteDetailsWire{
			Reason: incompleteReason,
		}
	}
	return result
}

func anthropicStopReasonToResponsesStatus(stopReason string) (status, incompleteReason string) {
	switch stopReason {
	case "max_tokens":
		return "incomplete", "max_output_tokens"
	default:
		return "completed", ""
	}
}
