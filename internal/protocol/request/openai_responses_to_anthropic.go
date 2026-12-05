package request

import (
	"encoding/json"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/openai/openai-go/v4/packages/param"
	"github.com/openai/openai-go/v4/responses"
	"github.com/sirupsen/logrus"

	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/protocol/toolnamespace"
)

// ConvertOpenAIResponsesToAnthropicBetaRequest converts OpenAI Responses API params to Anthropic Beta Message API format.
//
// Note: The following Responses API fields are not supported in Anthropic's Message API:
//   - MaxToolCalls: Anthropic doesn't have an equivalent limit
//   - ParallelToolCalls: Anthropic supports parallel tool calls by default
//   - Include (web_search sources, code interpreter outputs, etc.): Not supported
//   - PreviousResponseID: Requires conversation state management
//   - TopLogprobs: Anthropic Message API doesn't support logprobs
//   - Reasoning tokens: Special handling required for o1/o3 models
func ConvertOpenAIResponsesToAnthropicBetaRequest(
	params responses.ResponseNewParams,
	defaultMaxTokens int64,
) *anthropic.BetaMessageNewParams {
	anthropicParams := &anthropic.BetaMessageNewParams{}
	if params.PromptCacheOptions.Mode == "implicit" {
		anthropicParams.CacheControl = anthropic.NewBetaCacheControlEphemeralParam()
	}

	// Convert model
	if params.Model != "" {
		anthropicParams.Model = anthropic.Model(params.Model)
	}

	// Convert instructions to system messages
	if !param.IsOmitted(params.Instructions) {
		systemStr := params.Instructions.Value
		if systemStr != "" {
			anthropicParams.System = []anthropic.BetaTextBlockParam{
				{Text: systemStr},
			}
		}
	}

	// Convert input to messages
	if !param.IsOmitted(params.Input.OfInputItemList) {
		anthropicParams.System = append(anthropicParams.System,
			convertResponsesSystemInputToAnthropicBeta(params.Input.OfInputItemList)...)
		messages := convertResponsesInputToAnthropicBetaMessages(params.Input.OfInputItemList)
		if len(messages) > 0 {
			anthropicParams.Messages = messages
		}
	} else if !param.IsOmitted(params.Input.OfString) {
		// Simple string input - create a single user message
		inputStr := params.Input.OfString.Value
		if inputStr != "" {
			anthropicParams.Messages = []anthropic.BetaMessageParam{
				anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock(inputStr)),
			}
		}
	}

	// Convert max_output_tokens to max_tokens
	limitSet := !param.IsOmitted(params.MaxOutputTokens)
	if limitSet {
		anthropicParams.MaxTokens = params.MaxOutputTokens.Value
	} else {
		anthropicParams.MaxTokens = defaultMaxTokens
	}

	// Convert temperature (Anthropic accepts 0..1).
	if !param.IsOmitted(params.Temperature) {
		v, clamped := clampFloat(params.Temperature.Value, 0, anthropicTemperatureMax)
		if clamped {
			warnClampedFloat("temperature", "anthropic", params.Temperature.Value, v)
		}
		anthropicParams.Temperature = AnthropicParamOpt(v)
	}

	// Convert top_p
	if !param.IsOmitted(params.TopP) {
		v, clamped := clampFloat(params.TopP.Value, 0, topPMax)
		if clamped {
			warnClampedFloat("top_p", "anthropic", params.TopP.Value, v)
		}
		anthropicParams.TopP = AnthropicParamOpt(v)
	}

	// Responses carries a response format under text.format; Anthropic has no
	// equivalent. Responses has no top_k, stop or seed to move.
	if params.Text.Format.OfJSONSchema != nil || params.Text.Format.OfJSONObject != nil {
		warnDropped("response_format", "anthropic", "Anthropic Messages API has no response_format")
	}

	applyOpenAIEffortAsThinking(anthropicParams, params.Reasoning.Effort, limitSet)

	// Convert tools
	if !param.IsOmitted(params.Tools) && len(params.Tools) > 0 {
		anthropicParams.Tools = ConvertResponsesToolsToAnthropicBeta(params.Tools)
		// Convert tool choice
		if !param.IsOmitted(params.ToolChoice) {
			anthropicParams.ToolChoice = ConvertResponsesToolChoiceToAnthropicBeta(params.ToolChoice)
		}
	}

	reconcileGatewayThinking(anthropicParams)
	return anthropicParams
}

func convertResponsesSystemInputToAnthropicBeta(inputItems responses.ResponseInputParam) []anthropic.BetaTextBlockParam {
	var system []anthropic.BetaTextBlockParam
	for _, item := range inputItems {
		if item.OfMessage == nil {
			continue
		}
		msg := item.OfMessage
		role := string(msg.Role)
		if role != "system" && role != "developer" {
			continue
		}
		if msg.Content.OfString.Valid() {
			if msg.Content.OfString.Value != "" {
				system = append(system, anthropic.BetaTextBlockParam{Text: msg.Content.OfString.Value})
			}
			continue
		}
		for _, content := range msg.Content.OfInputItemContentList {
			if content.OfInputText == nil || content.OfInputText.Text == "" {
				continue
			}
			block := anthropic.BetaTextBlockParam{Text: content.OfInputText.Text}
			if !param.IsOmitted(content.OfInputText.PromptCacheBreakpoint) {
				block.CacheControl = anthropic.NewBetaCacheControlEphemeralParam()
			}
			system = append(system, block)
		}
	}
	return system
}

// convertResponsesInputToAnthropicBetaMessages converts Responses API input items to Anthropic Beta messages.
//
// The Responses API models a tool round-trip as consecutive function_call items
// (the assistant's turn) followed by consecutive function_call_output items.
// Anthropic requires every tool_use block to be answered by its tool_result in
// the very next message, so parallel calls are folded into a single assistant
// message (all tool_use) and a single user message (all tool_result); otherwise
// back-to-back tool_use messages get rejected upstream with "tool_use ids were
// found without tool_result blocks immediately after".
//
// The input is first passed through RepairResponsesToolCalls so that every
// tool_use is answered in the next user message (a missing output becomes a
// placeholder tool_result) and no tool_result references an unknown id (an
// orphan output becomes plain user text).
func convertResponsesInputToAnthropicBetaMessages(inputItems responses.ResponseInputParam) []anthropic.BetaMessageParam {
	inputItems = RepairResponsesToolCalls(inputItems)

	var messages []anthropic.BetaMessageParam

	for _, item := range inputItems {
		switch {
		case !param.IsOmitted(item.OfMessage):
			msg := item.OfMessage
			switch string(msg.Role) {
			case "user":
				messages = append(messages, convertResponsesUserMessageToAnthropicBeta(msg))
			case "assistant":
				converted := convertResponsesAssistantMessageToAnthropicBeta(msg)
				// Codex emits a blank message item for tool-only turns; drop it.
				converted.Content = dropEmptyTextBlocks(converted.Content)
				if len(converted.Content) > 0 {
					messages = append(messages, converted)
				}
			}
		case !param.IsOmitted(item.OfOutputMessage):
			// The assistant-message counterpart to item.OfMessage — see
			// ResponseInputItemParamOfOutputMessage in anthropic_v1_to_responses.go.
			converted := convertResponsesOutputMessageToAnthropicBeta(item.OfOutputMessage)
			converted.Content = dropEmptyTextBlocks(converted.Content)
			if len(converted.Content) > 0 {
				messages = append(messages, converted)
			}
		case !param.IsOmitted(item.OfFunctionCall):
			appendBetaMessage(&messages, convertResponsesFunctionCallToAnthropicBeta(item.OfFunctionCall))
		case !param.IsOmitted(item.OfFunctionCallOutput):
			appendBetaMessage(&messages, convertResponsesFunctionCallOutputToAnthropicBeta(item.OfFunctionCallOutput))
		}
	}

	return messages
}

// appendBetaMessage merges consecutive same-role messages into one, so parallel
// tool calls and their results each collapse into a single assistant/user message.
func appendBetaMessage(messages *[]anthropic.BetaMessageParam, msg anthropic.BetaMessageParam) {
	if n := len(*messages); n > 0 && (*messages)[n-1].Role == msg.Role {
		(*messages)[n-1].Content = append((*messages)[n-1].Content, msg.Content...)
		return
	}
	*messages = append(*messages, msg)
}

// dropEmptyTextBlocks removes empty text blocks, which carry no content.
func dropEmptyTextBlocks(blocks []anthropic.BetaContentBlockParamUnion) []anthropic.BetaContentBlockParamUnion {
	out := blocks[:0:0]
	for _, b := range blocks {
		if b.OfText != nil && b.OfText.Text == "" {
			continue
		}
		out = append(out, b)
	}
	return out
}

// convertResponsesUserMessageToAnthropicBeta converts Responses API user message to Anthropic Beta format
func convertResponsesUserMessageToAnthropicBeta(msg *responses.EasyInputMessageParam) anthropic.BetaMessageParam {
	// Check for simple string content
	if !param.IsOmitted(msg.Content.OfString) {
		return anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock(msg.Content.OfString.Value))
	}

	// Handle array content
	if !param.IsOmitted(msg.Content.OfInputItemContentList) {
		var blocks []anthropic.BetaContentBlockParamUnion
		for _, contentItem := range msg.Content.OfInputItemContentList {
			switch {
			case !param.IsOmitted(contentItem.OfInputText):
				block := anthropic.NewBetaTextBlock(contentItem.OfInputText.Text)
				if !param.IsOmitted(contentItem.OfInputText.PromptCacheBreakpoint) {
					block.OfText.CacheControl = anthropic.NewBetaCacheControlEphemeralParam()
				}
				blocks = append(blocks, block)
			case !param.IsOmitted(contentItem.OfInputImage):
				img := contentItem.OfInputImage
				if !img.ImageURL.Valid() {
					logrus.Warnf("Skipping Responses API input_image without image_url (e.g. file_id-only) in beta user message")
					continue
				}
				if block, ok := openAIImageURLToAnthropicBetaBlock(img.ImageURL.Value); ok {
					if !param.IsOmitted(img.PromptCacheBreakpoint) {
						block.OfImage.CacheControl = anthropic.NewBetaCacheControlEphemeralParam()
					}
					blocks = append(blocks, block)
				}
			default:
				logrus.Warnf("Unsupported content type in Responses API beta user message, skipping. Content types available: %v", contentItem)
			}
		}
		if len(blocks) > 0 {
			return anthropic.NewBetaUserMessage(blocks...)
		}
	}

	// Default empty user message
	return anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock(""))
}

// convertResponsesAssistantMessageToAnthropicBeta converts Responses API assistant message to Anthropic Beta format
func convertResponsesAssistantMessageToAnthropicBeta(msg *responses.EasyInputMessageParam) anthropic.BetaMessageParam {
	// Check for simple string content
	if !param.IsOmitted(msg.Content.OfString) {
		return anthropic.BetaMessageParam{
			Role:    anthropic.BetaMessageParamRoleAssistant,
			Content: []anthropic.BetaContentBlockParamUnion{anthropic.NewBetaTextBlock(msg.Content.OfString.Value)},
		}
	}

	// Handle array content
	if !param.IsOmitted(msg.Content.OfInputItemContentList) {
		var blocks []anthropic.BetaContentBlockParamUnion
		for _, contentItem := range msg.Content.OfInputItemContentList {
			if !param.IsOmitted(contentItem.OfInputText) {
				block := anthropic.NewBetaTextBlock(contentItem.OfInputText.Text)
				if !param.IsOmitted(contentItem.OfInputText.PromptCacheBreakpoint) {
					block.OfText.CacheControl = anthropic.NewBetaCacheControlEphemeralParam()
				}
				blocks = append(blocks, block)
			} else {
				// Log unsupported content types
				logrus.Warnf("Unsupported content type in Responses API beta user message, skipping. Content types available: %v", contentItem)
			}
		}
		if len(blocks) > 0 {
			return anthropic.BetaMessageParam{
				Role:    anthropic.BetaMessageParamRoleAssistant,
				Content: blocks,
			}
		}
	}

	// Default empty assistant message
	return anthropic.BetaMessageParam{
		Role:    anthropic.BetaMessageParamRoleAssistant,
		Content: []anthropic.BetaContentBlockParamUnion{anthropic.NewBetaTextBlock("")},
	}
}

// convertResponsesOutputMessageToAnthropicBeta converts a Responses API
// output_message item — the wire form our own converters emit for assistant
// history turns (see ResponseInputItemParamOfOutputMessage) and the form
// other Responses-API clients replay conversation history in — to Anthropic
// Beta format. Its content parts are output_text/refusal, never input_text,
// so it needs its own reader distinct from convertResponsesAssistantMessageToAnthropicBeta.
func convertResponsesOutputMessageToAnthropicBeta(msg *responses.ResponseOutputMessageParam) anthropic.BetaMessageParam {
	var blocks []anthropic.BetaContentBlockParamUnion
	for _, contentItem := range msg.Content {
		switch {
		case contentItem.OfOutputText != nil:
			blocks = append(blocks, anthropic.NewBetaTextBlock(contentItem.OfOutputText.Text))
		case contentItem.OfRefusal != nil:
			blocks = append(blocks, anthropic.NewBetaTextBlock(contentItem.OfRefusal.Refusal))
		default:
			logrus.Warnf("Unsupported content type in Responses API output_message, skipping. Content types available: %v", contentItem)
		}
	}
	if len(blocks) == 0 {
		blocks = []anthropic.BetaContentBlockParamUnion{anthropic.NewBetaTextBlock("")}
	}
	return anthropic.BetaMessageParam{
		Role:    anthropic.BetaMessageParamRoleAssistant,
		Content: blocks,
	}
}

// convertResponsesFunctionCallToAnthropicBeta converts Responses API function_call to Anthropic Beta tool_use block
func convertResponsesFunctionCallToAnthropicBeta(call *responses.ResponseFunctionToolCallParam) anthropic.BetaMessageParam {
	input, ok := protocol.ToolUseInput(call.Arguments)
	if !ok {
		logrus.Warnf("Function call arguments for tool %s are not a JSON object; sending empty input", call.Name)
	}

	// Create assistant message with tool_use block
	return anthropic.BetaMessageParam{
		Role:    anthropic.BetaMessageParamRoleAssistant,
		Content: []anthropic.BetaContentBlockParamUnion{anthropic.NewBetaToolUseBlock(call.CallID, input, toolnamespace.FlatName(call.Namespace.Value, call.Name))},
	}
}

// convertResponsesFunctionCallOutputToAnthropicBeta converts Responses API function_call_output to Anthropic Beta tool_result block
func convertResponsesFunctionCallOutputToAnthropicBeta(output *responses.ResponseInputItemFunctionCallOutputParam) anthropic.BetaMessageParam {
	// Extract output content
	var outputStr string
	hasCacheControl := false
	if !param.IsOmitted(output.Output.OfString) {
		outputStr = output.Output.OfString.Value
	} else {
		for _, item := range output.Output.OfResponseFunctionCallOutputItemArray {
			if item.OfInputText == nil {
				continue
			}
			outputStr += item.OfInputText.Text
			hasCacheControl = hasCacheControl || !param.IsOmitted(item.OfInputText.PromptCacheBreakpoint)
		}
	}

	// Create user message with tool_result block
	block := anthropic.NewBetaToolResultBlock(output.CallID.Value, outputStr, false)
	if hasCacheControl {
		block.OfToolResult.CacheControl = anthropic.NewBetaCacheControlEphemeralParam()
	}
	return anthropic.NewBetaUserMessage(block)
}

// ConvertResponsesToolsToAnthropicBeta converts Responses API tools to Anthropic Beta tools
func ConvertResponsesToolsToAnthropicBeta(tools []responses.ToolUnionParam) []anthropic.BetaToolUnionParam {
	if len(tools) == 0 {
		return nil
	}

	functions := toolnamespace.Functions(tools)
	out := make([]anthropic.BetaToolUnionParam, 0, len(functions))

	for _, fn := range functions {

		// Convert OpenAI function schema to Anthropic input schema
		var inputSchema anthropic.BetaToolInputSchemaParam
		if fn.Parameters != nil {
			if schemaBytes, err := json.Marshal(fn.Parameters); err == nil {
				if err := json.Unmarshal(schemaBytes, &inputSchema); err != nil {
					logrus.Warnf("Failed to convert tool schema for %s: %v", fn.Name, err)
					// Use default empty schema
					inputSchema = anthropic.BetaToolInputSchemaParam{}
				}
			}
		}

		// Create tool
		tool := anthropic.BetaToolUnionParam{
			OfTool: &anthropic.BetaToolParam{
				Name:        fn.Name,
				InputSchema: inputSchema,
			},
		}

		// Set description if available
		if !param.IsOmitted(fn.Description) && fn.Description.Value != "" {
			tool.OfTool.Description = anthropic.Opt(fn.Description.Value)
		}

		out = append(out, tool)
	}

	return out
}

// ConvertResponsesToolChoiceToAnthropicBeta converts Responses API tool_choice to Anthropic Beta format
func ConvertResponsesToolChoiceToAnthropicBeta(tc responses.ResponseNewParamsToolChoiceUnion) anthropic.BetaToolChoiceUnionParam {
	// Handle "auto" mode
	if !param.IsOmitted(tc.OfToolChoiceMode) {
		mode := tc.OfToolChoiceMode.Value
		if mode == "auto" {
			return anthropic.BetaToolChoiceUnionParam{
				OfAuto: &anthropic.BetaToolChoiceAutoParam{},
			}
		}
		if mode == "required" {
			// Map "required" to Anthropic's "any" mode
			return anthropic.BetaToolChoiceUnionParam{
				OfAny: &anthropic.BetaToolChoiceAnyParam{},
			}
		}
		if mode == "none" {
			// "none" means don't use tools - in Anthropic, omit tool_choice when no tools should be used
			// Return auto mode since without tools defined, auto won't call tools
			return anthropic.BetaToolChoiceUnionParam{
				OfAuto: &anthropic.BetaToolChoiceAutoParam{},
			}
		}
	}

	// Handle specific function tool choice
	if !param.IsOmitted(tc.OfFunctionTool) {
		fn := tc.OfFunctionTool
		return anthropic.BetaToolChoiceParamOfTool(fn.Name)
	}

	// Default to auto
	return anthropic.BetaToolChoiceUnionParam{
		OfAuto: &anthropic.BetaToolChoiceAutoParam{},
	}
}
