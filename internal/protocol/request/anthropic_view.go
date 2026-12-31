package request

import (
	"encoding/base64"
	"encoding/json"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"
	anthropicparam "github.com/anthropics/anthropic-sdk-go/v2/packages/param"
	"github.com/openai/openai-go/v4"
	"github.com/openai/openai-go/v4/packages/param"
	"github.com/openai/openai-go/v4/responses"
	"github.com/openai/openai-go/v4/shared"
	"google.golang.org/genai"

	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/protocol/msgparam"
	"github.com/tingly-dev/tingly-box/internal/protocol/thinking"
)

// This file holds the shared core of the Anthropic→OpenAI and
// Anthropic→Google request converters. The overlapping Anthropic v1 and Beta
// SDK fields are structurally equivalent but nominally distinct, which
// historically led to fully duplicated converter pairs (one per type).
// Instead, the Beta adapter maps supported fields into canonical v1 SDK types,
// and a single core performs the actual conversion.

// anthropicRequestView is the canonical Anthropic request subset consumed by
// the shared OpenAI and Google converters. Its fields deliberately use the v1
// SDK types and nesting; Beta adapters bridge nominally distinct SDK types into
// this shape without inventing a parallel request model.
type anthropicRequestView struct {
	Model        anthropic.Model
	MaxTokens    int64
	Temperature  param.Opt[float64] // v2 SDK carries sampling in extras; see sampling_extra.go
	TopP         param.Opt[float64]
	CacheControl anthropic.CacheControlEphemeralParam
	System       []anthropic.TextBlockParam
	Messages     []anthropic.MessageParam
	Tools        []anthropic.ToolUnionParam
	ToolChoice   anthropic.ToolChoiceUnionParam
	Thinking     anthropic.ThinkingConfigParamUnion
	OutputConfig anthropic.OutputConfigParam
	// MetadataUserID is metadata.user_id verbatim; the converters read the
	// conversation's session identity out of it (see openAIPromptCacheKey).
	MetadataUserID string
}

func viewAnthropicBetaCacheControl(control *anthropic.BetaCacheControlEphemeralParam) anthropic.CacheControlEphemeralParam {
	if control == nil || anthropicparam.IsOmitted(*control) {
		return anthropic.CacheControlEphemeralParam{}
	}
	return anthropic.CacheControlEphemeralParam{
		Type: control.Type,
		TTL:  anthropic.CacheControlEphemeralTTL(control.TTL),
	}
}

func hasAnthropicCacheControl(control anthropic.CacheControlEphemeralParam) bool {
	return !anthropicparam.IsOmitted(control)
}

func viewAnthropicV1Request(req *anthropic.MessageNewParams) anthropicRequestView {
	return anthropicRequestView{
		Model:          req.Model,
		MaxTokens:      req.MaxTokens,
		Temperature:    SamplingTemperature(req),
		TopP:           SamplingTopP(req),
		CacheControl:   req.CacheControl,
		System:         req.System,
		Messages:       req.Messages,
		Tools:          req.Tools,
		ToolChoice:     req.ToolChoice,
		Thinking:       req.Thinking,
		OutputConfig:   req.OutputConfig,
		MetadataUserID: req.Metadata.UserID.Or(""),
	}
}

// ───────────────────────── beta adapters ─────────────────────────

func viewAnthropicBetaBlock(block anthropic.BetaContentBlockParamUnion) anthropic.ContentBlockParamUnion {
	switch {
	case block.OfText != nil:
		return anthropic.ContentBlockParamUnion{OfText: &anthropic.TextBlockParam{
			Text:         block.OfText.Text,
			CacheControl: viewAnthropicBetaCacheControl(&block.OfText.CacheControl),
		}}
	case block.OfThinking != nil:
		return anthropic.ContentBlockParamUnion{OfThinking: &anthropic.ThinkingBlockParam{
			Thinking:  block.OfThinking.Thinking,
			Signature: block.OfThinking.Signature,
		}}
	case block.OfRedactedThinking != nil:
		return anthropic.ContentBlockParamUnion{OfRedactedThinking: &anthropic.RedactedThinkingBlockParam{
			Data: block.OfRedactedThinking.Data,
		}}
	case block.OfToolUse != nil:
		return anthropic.ContentBlockParamUnion{OfToolUse: &anthropic.ToolUseBlockParam{
			ID:           block.OfToolUse.ID,
			Name:         block.OfToolUse.Name,
			Input:        block.OfToolUse.Input,
			CacheControl: viewAnthropicBetaCacheControl(&block.OfToolUse.CacheControl),
		}}
	case block.OfToolResult != nil:
		// Preserve block boundaries: text AND image content entries both
		// survive the beta→view bridge (issue #1606 — tool screenshots).
		content := make([]anthropic.ToolResultBlockParamContentUnion, 0, len(block.OfToolResult.Content))
		for _, c := range block.OfToolResult.Content {
			switch {
			case c.OfText != nil:
				content = append(content, anthropic.ToolResultBlockParamContentUnion{
					OfText: &anthropic.TextBlockParam{Text: c.OfText.Text},
				})
			case c.OfImage != nil:
				image := viewAnthropicBetaImage(c.OfImage)
				if image.Source.OfBase64 == nil && image.Source.OfURL == nil {
					continue
				}
				content = append(content, anthropic.ToolResultBlockParamContentUnion{OfImage: image})
			}
		}
		return anthropic.ContentBlockParamUnion{OfToolResult: &anthropic.ToolResultBlockParam{
			ToolUseID:    block.OfToolResult.ToolUseID,
			IsError:      block.OfToolResult.IsError,
			CacheControl: viewAnthropicBetaCacheControl(&block.OfToolResult.CacheControl),
			Content:      content,
		}}
	case block.OfImage != nil:
		return anthropic.ContentBlockParamUnion{OfImage: viewAnthropicBetaImage(block.OfImage)}
	}
	return anthropic.ContentBlockParamUnion{}
}

// viewAnthropicBetaImage bridges a beta image block into the canonical v1
// type, carrying the source (base64 or URL) and cache control across.
func viewAnthropicBetaImage(img *anthropic.BetaImageBlockParam) *anthropic.ImageBlockParam {
	image := &anthropic.ImageBlockParam{
		CacheControl: viewAnthropicBetaCacheControl(&img.CacheControl),
	}
	if img.Source.OfBase64 != nil {
		image.Source.OfBase64 = &anthropic.Base64ImageSourceParam{
			Data:      img.Source.OfBase64.Data,
			MediaType: anthropic.Base64ImageSourceMediaType(img.Source.OfBase64.MediaType),
		}
	} else if img.Source.OfURL != nil {
		image.Source.OfURL = &anthropic.URLImageSourceParam{
			URL: img.Source.OfURL.URL,
		}
	}
	return image
}

// viewAnthropicBetaSystem bridges beta system blocks into the canonical v1
// type, carrying each block's cache control across.
func viewAnthropicBetaSystem(blocks []anthropic.BetaTextBlockParam) []anthropic.TextBlockParam {
	if len(blocks) == 0 {
		return nil
	}
	out := make([]anthropic.TextBlockParam, 0, len(blocks))
	for _, block := range blocks {
		out = append(out, anthropic.TextBlockParam{
			Text:         block.Text,
			CacheControl: viewAnthropicBetaCacheControl(&block.CacheControl),
		})
	}
	return out
}

func viewAnthropicBetaMessage(msg anthropic.BetaMessageParam) anthropic.MessageParam {
	blocks := make([]anthropic.ContentBlockParamUnion, 0, len(msgparam.BetaContent(msg)))
	for _, block := range msgparam.BetaContent(msg) {
		blocks = append(blocks, viewAnthropicBetaBlock(block))
	}
	return msgparam.New(msgparam.BetaRole(msg), blocks)
}

func viewAnthropicBetaTools(tools []anthropic.BetaToolUnionParam) []anthropic.ToolUnionParam {
	if len(tools) == 0 {
		return nil
	}
	out := make([]anthropic.ToolUnionParam, 0, len(tools))
	for _, t := range tools {
		tool := t.OfTool
		if tool == nil {
			out = append(out, anthropic.ToolUnionParam{})
			continue
		}
		out = append(out, anthropic.ToolUnionParam{OfTool: &anthropic.ToolParam{
			Name:                tool.Name,
			Description:         tool.Description,
			InputSchema:         viewAnthropicBetaToolInputSchema(tool.InputSchema),
			CacheControl:        viewAnthropicBetaCacheControl(&tool.CacheControl),
			EagerInputStreaming: tool.EagerInputStreaming,
			DeferLoading:        tool.DeferLoading,
			Strict:              tool.Strict,
			Type:                anthropic.ToolType(tool.Type),
			AllowedCallers:      tool.AllowedCallers,
			InputExamples:       tool.InputExamples,
		}})
	}
	return out
}

func viewAnthropicBetaToolInputSchema(schema anthropic.BetaToolInputSchemaParam) anthropic.ToolInputSchemaParam {
	return anthropic.ToolInputSchemaParam{
		Type:        schema.Type,
		Properties:  schema.Properties,
		Required:    schema.Required,
		ExtraFields: schema.ExtraFields,
	}
}

func viewAnthropicBetaToolChoice(tc *anthropic.BetaToolChoiceUnionParam) anthropic.ToolChoiceUnionParam {
	if tc == nil {
		return anthropic.ToolChoiceUnionParam{}
	}
	switch {
	case tc.OfAuto != nil:
		return anthropic.ToolChoiceUnionParam{OfAuto: &anthropic.ToolChoiceAutoParam{
			DisableParallelToolUse: tc.OfAuto.DisableParallelToolUse,
		}}
	case tc.OfAny != nil:
		return anthropic.ToolChoiceUnionParam{OfAny: &anthropic.ToolChoiceAnyParam{
			DisableParallelToolUse: tc.OfAny.DisableParallelToolUse,
		}}
	case tc.OfTool != nil:
		return anthropic.ToolChoiceUnionParam{OfTool: &anthropic.ToolChoiceToolParam{
			Name:                   tc.OfTool.Name,
			DisableParallelToolUse: tc.OfTool.DisableParallelToolUse,
		}}
	case tc.OfNone != nil:
		none := anthropic.NewToolChoiceNoneParam()
		return anthropic.ToolChoiceUnionParam{OfNone: &none}
	}
	return anthropic.ToolChoiceUnionParam{}
}

func viewAnthropicBetaThinking(thinking anthropic.BetaThinkingConfigParamUnion) anthropic.ThinkingConfigParamUnion {
	switch {
	case thinking.OfEnabled != nil:
		return anthropic.ThinkingConfigParamUnion{OfEnabled: &anthropic.ThinkingConfigEnabledParam{
			BudgetTokens: thinking.OfEnabled.BudgetTokens,
			Display:      anthropic.ThinkingConfigEnabledDisplay(thinking.OfEnabled.Display),
		}}
	case thinking.OfDisabled != nil:
		disabled := anthropic.NewThinkingConfigDisabledParam()
		return anthropic.ThinkingConfigParamUnion{OfDisabled: &disabled}
	case thinking.OfAdaptive != nil:
		return anthropic.ThinkingConfigParamUnion{OfAdaptive: &anthropic.ThinkingConfigAdaptiveParam{
			Display: anthropic.ThinkingConfigAdaptiveDisplay(thinking.OfAdaptive.Display),
		}}
	}
	return anthropic.ThinkingConfigParamUnion{}
}

func viewAnthropicBetaRequest(req *anthropic.BetaMessageNewParams) anthropicRequestView {
	view := anthropicRequestView{
		Model:        req.Model,
		MaxTokens:    req.MaxTokens,
		Temperature:  SamplingTemperature(req),
		TopP:         SamplingTopP(req),
		CacheControl: viewAnthropicBetaCacheControl(&req.CacheControl),
		Tools:        viewAnthropicBetaTools(req.Tools),
		ToolChoice:   viewAnthropicBetaToolChoice(&req.ToolChoice),
		Thinking:     viewAnthropicBetaThinking(req.Thinking),
		OutputConfig: anthropic.OutputConfigParam{
			Effort: anthropic.OutputConfigEffort(req.OutputConfig.Effort),
		},
		MetadataUserID: req.Metadata.UserID.Or(""),
	}
	view.System = viewAnthropicBetaSystem(req.System)
	for _, msg := range req.Messages {
		view.Messages = append(view.Messages, viewAnthropicBetaMessage(msg))
	}
	return view
}

// ───────────────────────── OpenAI core ─────────────────────────

// convertAnthropicViewToOpenAIRequest is the shared Anthropic→OpenAI request
// conversion, operating on the normalized view.
func convertAnthropicViewToOpenAIRequest(view anthropicRequestView, isStreaming bool, disableStreamUsage bool) (*openai.ChatCompletionNewParams, *protocol.OpenAIConfig) {
	openaiReq := &openai.ChatCompletionNewParams{
		Model: openai.ChatModel(view.Model),
	}

	// Set MaxTokens
	openaiReq.MaxTokens = openai.Opt(view.MaxTokens)

	// Convert messages
	toolIDs := mapAnthropicToolIDs(view.Messages)
	for _, msg := range view.Messages {
		blocks := msgparam.Content(msg)
		switch msgparam.Role(msg) {
		case "user":
			// User messages may contain tool_result blocks - need special handling
			converted := convertAnthropicViewUserToOpenAI(blocks)
			applyAnthropicToolResultIDs(converted, blocks, toolIDs)
			openaiReq.Messages = append(openaiReq.Messages, converted...)
		case "assistant":
			// Convert assistant message with potential tool_use blocks
			converted := convertAnthropicViewAssistantToOpenAI(blocks)
			applyAnthropicToolUseIDs(converted.OfAssistant, blocks, toolIDs)
			openaiReq.Messages = append(openaiReq.Messages, converted)
		}
	}

	// Convert system messages. Block boundaries are always kept: the exact
	// prompt prefix has to survive A→O→A gateway chaining, and the
	// representation must not depend on whether a breakpoint happens to sit on
	// a block this turn (the cache-shape invariant in cache_control.go).
	if len(view.System) > 0 {
		parts := make([]openai.ChatCompletionContentPartTextParam, 0, len(view.System))
		for _, system := range view.System {
			part := openai.ChatCompletionContentPartTextParam{Text: system.Text}
			if hasAnthropicCacheControl(system.CacheControl) {
				part.PromptCacheBreakpoint = openai.NewChatCompletionContentPartTextPromptCacheBreakpointParam()
			}
			parts = append(parts, part)
		}
		systemMsg := openai.SystemMessage(parts)
		// Add system message at the beginning
		openaiReq.Messages = append([]openai.ChatCompletionMessageParamUnion{systemMsg}, openaiReq.Messages...)
	}

	// Convert tools from Anthropic format to OpenAI format
	if len(view.Tools) > 0 {
		openaiReq.Tools = convertAnthropicToolViewsToOpenAI(view.Tools)
		// Convert tool choice
		openaiReq.ToolChoice = convertAnthropicToolChoiceViewToOpenAI(view.ToolChoice)
	}

	// Affinity hint for the upstream prompt cache — Anthropic has no equivalent
	// field, so it is derived from metadata.user_id.
	openaiReq.PromptCacheKey = openAIPromptCacheKey(view.MetadataUserID)

	hasRepresentableCacheControl := viewHasRepresentableCacheControl(view)
	hasFallbackCacheControl := viewHasToolDefinitionCacheControl(view) || viewHasToolUseCacheControl(view)
	if hasAnthropicCacheControl(view.CacheControl) || hasRepresentableCacheControl || hasFallbackCacheControl {
		if hasAnthropicCacheControl(view.CacheControl) {
			openaiReq.PromptCacheOptions.Mode = "implicit"
		} else {
			openaiReq.PromptCacheOptions.Mode = "explicit"
		}
		if !hasRepresentableCacheControl && hasFallbackCacheControl {
			// OpenAI cannot put a breakpoint on a tool definition or tool call.
			// Advance that boundary to the first cacheable content block, which
			// avoids dropping caching entirely when gateways are chained.
			applyFirstOpenAICacheBreakpoint(openaiReq)
		}
	}

	// thinking
	effort, hasThinking := anthropicViewReasoningEffort(view)
	config := &protocol.OpenAIConfig{HasThinking: hasThinking, ReasoningEffort: protocol.ReasoningEffort(effort)}

	// Only set stream_options for streaming requests (per OpenAI API spec)
	if isStreaming && !disableStreamUsage {
		openaiReq.StreamOptions.IncludeUsage = param.Opt[bool]{Value: true}
	}
	return openaiReq, config
}

// anthropicViewReasoningEffort is the single producer of the reasoning effort
// an Anthropic request carries to an OpenAI target — Chat reasoning_effort
// (via OpenAIConfig) and Responses reasoning.effort alike. Thinking counts as
// on when it is enabled, adaptive, or already present in the history; the
// level defaults to "medium", an explicit budget is tiered onto the ladder
// (thinking.EffortFromBudget — a 32K budget is not "medium"), and an explicit
// output_config.effort wins over both.
func anthropicViewReasoningEffort(view anthropicRequestView) (effort shared.ReasoningEffort, hasThinking bool) {
	effort = "medium"
	hasThinking = view.Thinking.OfEnabled != nil || view.Thinking.OfAdaptive != nil || messagesHaveThinking(view.Messages)
	if view.Thinking.OfEnabled != nil && view.Thinking.OfEnabled.BudgetTokens > 0 {
		effort = shared.ReasoningEffort(thinking.EffortFromBudget(view.Thinking.OfEnabled.BudgetTokens))
	}
	if view.OutputConfig.Effort != "" {
		effort = shared.ReasoningEffort(view.OutputConfig.Effort)
	}
	return effort, hasThinking
}

// applyAnthropicThinkingToResponses carries an Anthropic request's thinking to
// a Responses request as reasoning.effort, the same level a Chat target gets —
// but only when the request itself turns thinking on (enabled or adaptive).
// Thinking blocks left in the history, or thinking switched off, carry nothing:
// reasoning.effort is a typed field a Responses provider validates against the
// model, unlike the Chat side's vendor-tiered hint.
func applyAnthropicThinkingToResponses(params *responses.ResponseNewParams, view anthropicRequestView) {
	if view.Thinking.OfEnabled == nil && view.Thinking.OfAdaptive == nil {
		return
	}
	effort, _ := anthropicViewReasoningEffort(view)
	params.Reasoning.Effort = effort
}

// convertAnthropicViewAssistantToOpenAI converts an assistant message's
// blocks to a single OpenAI assistant message. Thinking content is preserved
// in the "x_thinking" extra field for provider-specific transforms.
func convertAnthropicViewAssistantToOpenAI(blocks []anthropic.ContentBlockParamUnion) openai.ChatCompletionMessageParamUnion {
	// Left nil rather than pre-sized: an assistant message that is only tool
	// calls must omit content, and a non-nil empty slice marshals as "[]".
	var textParts []openai.ChatCompletionAssistantMessageParamContentArrayOfContentPartUnion
	var toolCalls []openai.ChatCompletionMessageToolCallUnionParam
	var thinking string

	for _, block := range blocks {
		switch {
		case block.OfText != nil:
			if block.OfText.Text == "" {
				continue
			}
			part := openAITextPart(block.OfText.Text, hasAnthropicCacheControl(block.OfText.CacheControl))
			textParts = append(textParts, openai.ChatCompletionAssistantMessageParamContentArrayOfContentPartUnion{
				OfText: &part,
			})
		case block.OfToolUse != nil:
			// Convert tool_use block to OpenAI tool_call format;
			// marshal input to a JSON string for OpenAI
			var args string
			if argsBytes, err := json.Marshal(block.OfToolUse.Input); err == nil {
				args = string(argsBytes)
			}
			toolCalls = append(toolCalls, openai.ChatCompletionMessageToolCallUnionParam{
				OfFunction: &openai.ChatCompletionMessageFunctionToolCallParam{
					ID: block.OfToolUse.ID,
					Function: openai.ChatCompletionMessageFunctionToolCallFunctionParam{
						Name:      block.OfToolUse.Name,
						Arguments: args,
					},
				},
			})
		case block.OfThinking != nil:
			thinking = block.OfThinking.Thinking
		}
	}

	// Build the message directly from typed params — no JSON round-trip.
	assistant := &openai.ChatCompletionAssistantMessageParam{
		ToolCalls: toolCalls,
	}
	assistant.Content.OfArrayOfContentParts = textParts

	// Preserve x_thinking in ExtraFields for provider transforms (e.g., DeepSeek/Moonshot)
	// Must set on OfAssistant (variant level), not on union level, because
	// MarshalUnion only serializes the active variant — union-level ExtraFields are dropped.
	assistant.SetExtraFields(map[string]any{"x_thinking": thinking})

	return openai.ChatCompletionMessageParamUnion{OfAssistant: assistant}
}

// applyAnthropicToolResultIDs fills tool_call_id values by walking the actual
// OpenAI tool messages. The converter may also emit a user message for text or
// image blocks from the same Anthropic user message, so the source block index
// must not be used as the destination index.
func applyAnthropicToolResultIDs(messages []openai.ChatCompletionMessageParamUnion, blocks []anthropic.ContentBlockParamUnion, toolIDs map[string]string) {
	if toolIDs == nil {
		return
	}
	toolResultIDs := make([]string, 0, len(blocks))
	for _, block := range blocks {
		if block.OfToolResult != nil {
			toolResultIDs = append(toolResultIDs, block.OfToolResult.ToolUseID)
		}
	}

	resultIndex := 0
	for i := range messages {
		if resultIndex >= len(toolResultIDs) {
			return
		}
		if messages[i].OfTool == nil {
			continue
		}
		messages[i].OfTool.ToolCallID = toolIDs[toolResultIDs[resultIndex]]
		resultIndex++
	}
}

// applyAnthropicToolUseIDs fills assistant tool call IDs by walking the actual
// OpenAI function call slots, keeping source and destination indexes independent.
func applyAnthropicToolUseIDs(assistant *openai.ChatCompletionAssistantMessageParam, blocks []anthropic.ContentBlockParamUnion, toolIDs map[string]string) {
	if assistant == nil || toolIDs == nil {
		return
	}

	toolUseIDs := make([]string, 0, len(blocks))
	for _, block := range blocks {
		if block.OfToolUse != nil {
			toolUseIDs = append(toolUseIDs, block.OfToolUse.ID)
		}
	}

	for i := range assistant.ToolCalls {
		if i >= len(toolUseIDs) || assistant.ToolCalls[i].OfFunction == nil {
			continue
		}
		assistant.ToolCalls[i].OfFunction.ID = toolIDs[toolUseIDs[i]]
	}
}

// convertAnthropicViewUserToOpenAI converts a user message's blocks to OpenAI
// messages. tool_result blocks become separate role="tool" messages, image
// blocks turn the message into a multimodal content-part array.
func convertAnthropicViewUserToOpenAI(blocks []anthropic.ContentBlockParamUnion) []openai.ChatCompletionMessageParamUnion {
	var result []openai.ChatCompletionMessageParamUnion
	var hasToolResult bool

	for _, block := range blocks {
		if block.OfToolResult != nil {
			hasToolResult = true
			break
		}
	}

	if hasToolResult {
		// When there are tool_result blocks, we need to create separate
		// messages. Text and image blocks alongside the tool results are
		// re-emitted as a follow-up user message (issue #1606: images must
		// not be dropped).
		var leftoverBlocks []anthropic.ContentBlockParamUnion
		for _, block := range blocks {
			switch {
			case block.OfText != nil, block.OfImage != nil:
				leftoverBlocks = append(leftoverBlocks, block)
			case block.OfToolResult != nil:
				result = append(result, openAIToolMessageFromAnthropicToolResult(block.OfToolResult))
			}
		}
		// If there was text/image content alongside tool results, add it as a user message
		if len(leftoverBlocks) > 0 {
			result = append(result, convertAnthropicViewUserToOpenAI(leftoverBlocks)...)
		}
	} else {
		// Always an array of text + image_url content parts — see the
		// cache-shape invariant in cache_control.go.
		parts := make([]openai.ChatCompletionContentPartUnionParam, 0, len(blocks))
		for _, block := range blocks {
			switch {
			case block.OfText != nil:
				if block.OfText.Text == "" {
					continue
				}
				part := openAITextPart(block.OfText.Text, hasAnthropicCacheControl(block.OfText.CacheControl))
				parts = append(parts, openai.ChatCompletionContentPartUnionParam{OfText: &part})
			case block.OfImage != nil:
				url := anthropicImageToOpenAIURL(block.OfImage)
				if url == "" {
					continue
				}
				imagePart := openAIImagePart(url, hasAnthropicCacheControl(block.OfImage.CacheControl))
				parts = append(parts, openai.ChatCompletionContentPartUnionParam{OfImageURL: &imagePart})
			}
		}
		if len(parts) > 0 {
			result = append(result, openai.UserMessage(parts))
		}
	}

	return result
}

// openAIToolMessageFromAnthropicToolResult converts a normalized tool_result
// block into an OpenAI role="tool" message. The content is always the
// content-part array, so an image entry (tool screenshots — issue #1606) and a
// cache breakpoint both have somewhere to live and the shape never depends on
// whether a breakpoint is present (see the cache-shape invariant in
// cache_control.go). tool_call_id is truncated to OpenAI's 40-character limit.
func openAIToolMessageFromAnthropicToolResult(block *anthropic.ToolResultBlockParam) openai.ChatCompletionMessageParamUnion {
	toolCallID := truncateToolCallID(block.ToolUseID)
	hasCache := hasAnthropicCacheControl(block.CacheControl)

	parts := make([]openai.ChatCompletionContentPartUnionParam, 0, len(block.Content))
	for _, c := range block.Content {
		switch {
		case c.OfText != nil:
			if c.OfText.Text == "" {
				continue
			}
			part := openAITextPart(c.OfText.Text, false)
			parts = append(parts, openai.ChatCompletionContentPartUnionParam{OfText: &part})
		case c.OfImage != nil:
			url := anthropicImageToOpenAIURL(c.OfImage)
			if url == "" {
				continue
			}
			part := openAIImagePart(url, false)
			parts = append(parts, openai.ChatCompletionContentPartUnionParam{OfImageURL: &part})
		}
	}
	if len(parts) == 0 {
		part := openAITextPart("", hasCache)
		parts = append(parts, openai.ChatCompletionContentPartUnionParam{OfText: &part})
	} else if hasCache {
		// Anthropic's cache_control on a tool_result covers the prefix ending
		// at that block; mark the breakpoint on the message's last part.
		last := &parts[len(parts)-1]
		switch {
		case last.OfText != nil:
			last.OfText.PromptCacheBreakpoint = openai.NewChatCompletionContentPartTextPromptCacheBreakpointParam()
		case last.OfImageURL != nil:
			last.OfImageURL.PromptCacheBreakpoint = openai.NewChatCompletionContentPartImagePromptCacheBreakpointParam()
		}
	}

	return openai.ChatCompletionMessageParamUnion{
		OfTool: &openai.ChatCompletionToolMessageParam{
			ToolCallID: toolCallID,
			Content: openai.ChatCompletionToolMessageParamContentUnion{
				OfArrayOfContentParts: parts,
			},
		},
	}
}

func openAITextPart(text string, cacheControl bool) openai.ChatCompletionContentPartTextParam {
	part := openai.ChatCompletionContentPartTextParam{Text: text}
	if cacheControl {
		part.PromptCacheBreakpoint = openai.NewChatCompletionContentPartTextPromptCacheBreakpointParam()
	}
	return part
}

// openAIImagePart is the image twin of openAITextPart: an image_url content
// part from a URL string, optionally carrying a prompt-cache breakpoint.
func openAIImagePart(url string, cacheControl bool) openai.ChatCompletionContentPartImageParam {
	part := openai.ChatCompletionContentPartImageParam{
		ImageURL: openai.ChatCompletionContentPartImageImageURLParam{URL: url},
	}
	if cacheControl {
		part.PromptCacheBreakpoint = openai.NewChatCompletionContentPartImagePromptCacheBreakpointParam()
	}
	return part
}

func systemBlocksHaveCacheControl(blocks []anthropic.TextBlockParam) bool {
	for _, block := range blocks {
		if hasAnthropicCacheControl(block.CacheControl) {
			return true
		}
	}
	return false
}

func blockHasCacheControl(block anthropic.ContentBlockParamUnion) bool {
	control := block.GetCacheControl()
	return control != nil && hasAnthropicCacheControl(*control)
}

func blocksHaveCacheControl(blocks []anthropic.ContentBlockParamUnion) bool {
	for _, block := range blocks {
		if blockHasCacheControl(block) &&
			(block.OfText != nil || block.OfImage != nil || block.OfToolResult != nil) {
			return true
		}
	}
	return false
}

func messagesHaveThinking(messages []anthropic.MessageParam) bool {
	for _, message := range messages {
		for _, block := range msgparam.Content(message) {
			if block.OfThinking != nil {
				return true
			}
		}
	}
	return false
}

func viewHasRepresentableCacheControl(view anthropicRequestView) bool {
	if systemBlocksHaveCacheControl(view.System) {
		return true
	}
	for _, message := range view.Messages {
		if blocksHaveCacheControl(msgparam.Content(message)) {
			return true
		}
	}
	return false
}

func viewHasToolDefinitionCacheControl(view anthropicRequestView) bool {
	for _, tool := range view.Tools {
		if tool.OfTool != nil && hasAnthropicCacheControl(tool.OfTool.CacheControl) {
			return true
		}
	}
	return false
}

func viewHasToolUseCacheControl(view anthropicRequestView) bool {
	for _, message := range view.Messages {
		for _, block := range msgparam.Content(message) {
			if block.OfToolUse != nil && hasAnthropicCacheControl(block.OfToolUse.CacheControl) {
				return true
			}
		}
	}
	return false
}

// applyFirstOpenAICacheBreakpoint carries an Anthropic cache boundary that
// Chat cannot attach directly (for example, on a tool definition or tool
// call) onto the first cacheable content part. Every system/user message this
// converter builds is already the content-part array form (the cache-shape
// invariant — see cache_control.go), never the plain-string form, so this
// only ever has to add a breakpoint to an existing part.
func applyFirstOpenAICacheBreakpoint(req *openai.ChatCompletionNewParams) {
	for i := range req.Messages {
		msg := &req.Messages[i]
		switch {
		case msg.OfSystem != nil:
			if len(msg.OfSystem.Content.OfArrayOfContentParts) > 0 {
				msg.OfSystem.Content.OfArrayOfContentParts[0].PromptCacheBreakpoint =
					openai.NewChatCompletionContentPartTextPromptCacheBreakpointParam()
				return
			}
		case msg.OfUser != nil:
			for j := range msg.OfUser.Content.OfArrayOfContentParts {
				part := &msg.OfUser.Content.OfArrayOfContentParts[j]
				if part.OfText != nil {
					part.OfText.PromptCacheBreakpoint = openai.NewChatCompletionContentPartTextPromptCacheBreakpointParam()
					return
				}
				if part.OfImageURL != nil {
					part.OfImageURL.PromptCacheBreakpoint = openai.NewChatCompletionContentPartImagePromptCacheBreakpointParam()
					return
				}
			}
		}
	}
}

// anthropicImageToOpenAIURL renders an Anthropic image block as the URL string OpenAI's
// image_url content part expects. Base64 sources become a data: URL; URL
// sources are passed through. Returns "" for unsupported sources.
func anthropicImageToOpenAIURL(image *anthropic.ImageBlockParam) string {
	if image.Source.OfBase64 != nil {
		return "data:" + string(image.Source.OfBase64.MediaType) + ";base64," + image.Source.OfBase64.Data
	}
	if image.Source.OfURL != nil {
		return image.Source.OfURL.URL
	}
	return ""
}

// convertAnthropicToolViewsToOpenAI converts normalized tool definitions to
// OpenAI function tools.
func convertAnthropicToolViewsToOpenAI(tools []anthropic.ToolUnionParam) []openai.ChatCompletionToolUnionParam {
	// nil means the request declared no tools at all; a non-nil empty view
	// slice (tools declared, none convertible — e.g. only server tools)
	// must keep producing "tools": [] on the wire, exactly as before.
	if len(tools) == 0 {
		return nil
	}

	out := make([]openai.ChatCompletionToolUnionParam, 0, len(tools))
	for _, union := range tools {
		tool := union.OfTool
		if tool == nil {
			continue
		}
		// Convert Anthropic input schema to OpenAI function parameters
		parameters := convertAnthropicInputSchemaToOpenAIParameters(tool.InputSchema.Properties, tool.InputSchema.Required)

		out = append(out, openai.ChatCompletionFunctionTool(shared.FunctionDefinitionParam{
			Name:        tool.Name,
			Description: param.Opt[string]{Value: tool.Description.Value},
			Parameters:  parameters,
		}))
	}
	return out
}

// convertAnthropicToolChoiceViewToOpenAI converts a normalized tool_choice to
// OpenAI format. Anthropic's "any" (required) maps to auto, as OpenAI has no
// direct equivalent.
func convertAnthropicToolChoiceViewToOpenAI(tc anthropic.ToolChoiceUnionParam) openai.ChatCompletionToolChoiceOptionUnionParam {
	if tc.OfTool != nil {
		return openai.ToolChoiceOptionFunctionToolChoice(
			openai.ChatCompletionNamedToolChoiceFunctionParam{
				Name: tc.OfTool.Name,
			},
		)
	}
	// auto, any, and the default all map to auto
	return openai.ChatCompletionToolChoiceOptionUnionParam{
		OfAuto: openai.Opt("auto"),
	}
}

// ───────────────────────── Google core ─────────────────────────

// convertAnthropicViewToGoogleRequest is the shared Anthropic→Google request
// conversion, operating on the normalized view.
func convertAnthropicViewToGoogleRequest(view anthropicRequestView) (string, []*genai.Content, *genai.GenerateContentConfig) {
	contents := make([]*genai.Content, 0, len(view.Messages))
	config := &genai.GenerateContentConfig{}

	// Set max_tokens
	config.MaxOutputTokens = int32(view.MaxTokens)
	if view.Temperature.Valid() {
		v := float32(view.Temperature.Value)
		config.Temperature = &v
	}
	if view.TopP.Valid() {
		v := float32(view.TopP.Value)
		config.TopP = &v
	}

	// Convert system message (joined with newlines)
	if len(view.System) > 0 {
		var systemText strings.Builder
		for _, system := range view.System {
			systemText.WriteString(system.Text)
			systemText.WriteString("\n")
		}
		config.SystemInstruction = &genai.Content{
			Role:  "system",
			Parts: []*genai.Part{genai.NewPartFromText(systemText.String())},
		}
	}

	// Convert messages
	callNames := make(map[string]string)
	for _, msg := range view.Messages {
		if content := convertAnthropicViewMessageToGoogle(msg, callNames); content != nil {
			contents = append(contents, content)
		}
	}

	// Convert tools from Anthropic format to Google format
	if len(view.Tools) > 0 {
		config.Tools = []*genai.Tool{
			{
				FunctionDeclarations: convertAnthropicToolViewsToGoogle(view.Tools),
			},
		}
	}

	// Convert tool choice
	if view.ToolChoice.OfAuto != nil || view.ToolChoice.OfTool != nil || view.ToolChoice.OfAny != nil || view.ToolChoice.OfNone != nil {
		config.ToolConfig = convertAnthropicToolChoiceViewToGoogle(view.ToolChoice)
	}

	return string(view.Model), contents, config
}

// convertAnthropicViewMessageToGoogle converts one normalized message to a
// Google content. Returns nil when the message produces no parts or has an
// unsupported role.
func convertAnthropicViewMessageToGoogle(msg anthropic.MessageParam, callNames map[string]string) *genai.Content {
	switch msgparam.Role(msg) {
	case "user":
		content := &genai.Content{
			Role:  "user",
			Parts: []*genai.Part{},
		}
		for _, block := range msgparam.Content(msg) {
			switch {
			case block.OfText != nil:
				content.Parts = append(content.Parts, genai.NewPartFromText(block.OfText.Text))
			case block.OfImage != nil:
				// For Google API, images need to be passed as inline data with MIME type
				if block.OfImage.Source.OfBase64 != nil {
					if data, err := base64.StdEncoding.DecodeString(block.OfImage.Source.OfBase64.Data); err == nil {
						content.Parts = append(content.Parts, genai.NewPartFromBytes(data, string(block.OfImage.Source.OfBase64.MediaType)))
					}
				} else if block.OfImage.Source.OfURL != nil {
					// For URL images, we'd need to fetch them first
					// For now, skip or handle as text reference
					content.Parts = append(content.Parts, genai.NewPartFromText("[Image: "+block.OfImage.Source.OfURL.URL+"]"))
				}
			case block.OfToolResult != nil:
				// Convert tool_result to function_response.
				// The function name and correlation ID are separate fields.
				resultText := convertToolResultContent(block.OfToolResult.Content)
				response := googleToolResponse(resultText)
				if block.OfToolResult.IsError.Value {
					response = map[string]any{"error": resultText}
				}
				var media []*genai.FunctionResponsePart
				for _, item := range block.OfToolResult.Content {
					if item.OfImage == nil || item.OfImage.Source.OfBase64 == nil {
						continue
					}
					source := item.OfImage.Source.OfBase64
					if data, err := base64.StdEncoding.DecodeString(source.Data); err == nil {
						media = append(media, &genai.FunctionResponsePart{
							InlineData: &genai.FunctionResponseBlob{Data: data, MIMEType: string(source.MediaType)},
						})
					}
				}
				content.Parts = append(content.Parts, &genai.Part{
					FunctionResponse: &genai.FunctionResponse{
						ID:       block.OfToolResult.ToolUseID,
						Name:     googleToolName(callNames, block.OfToolResult.ToolUseID),
						Response: response,
						Parts:    media,
					},
				})
			case block.OfThinking != nil, block.OfRedactedThinking != nil:
				// Skip thinking blocks - Google API doesn't support them
			}
		}
		if len(content.Parts) == 0 {
			return nil
		}
		return content

	case "assistant":
		content := &genai.Content{
			Role:  "model",
			Parts: []*genai.Part{},
		}
		for _, block := range msgparam.Content(msg) {
			switch {
			case block.OfText != nil:
				content.Parts = append(content.Parts, genai.NewPartFromText(block.OfText.Text))
			case block.OfToolUse != nil:
				// Convert tool_use to function_call
				var argsInput map[string]any
				if inputBytes, ok := block.OfToolUse.Input.([]byte); ok {
					argsInput = decodeGoogleJSONObject(inputBytes)
				} else if inputBytes, err := json.Marshal(block.OfToolUse.Input); err == nil {
					argsInput = decodeGoogleJSONObject(inputBytes)
				}
				callNames[block.OfToolUse.ID] = block.OfToolUse.Name
				content.Parts = append(content.Parts, &genai.Part{
					FunctionCall: &genai.FunctionCall{
						ID:   block.OfToolUse.ID,
						Name: block.OfToolUse.Name,
						Args: argsInput,
					},
				})
			case block.OfThinking != nil, block.OfRedactedThinking != nil:
				// Skip thinking blocks - Google API doesn't support them
			}
		}
		if len(content.Parts) == 0 {
			return nil
		}
		return content
	}
	return nil
}

// convertAnthropicToolViewsToGoogle converts normalized tool definitions to
// Google function declarations.
func convertAnthropicToolViewsToGoogle(tools []anthropic.ToolUnionParam) []*genai.FunctionDeclaration {
	// nil means no tools declared; non-nil empty keeps the previous
	// empty-declarations shape for requests whose tools were all filtered.
	if len(tools) == 0 {
		return nil
	}

	out := make([]*genai.FunctionDeclaration, 0, len(tools))
	for _, union := range tools {
		tool := union.OfTool
		if tool == nil {
			continue
		}
		// Convert Anthropic input schema to Google parameters
		var parameters *genai.Schema
		if tool.InputSchema.Properties != nil {
			if schemaBytes, err := json.Marshal(tool.InputSchema); err == nil {
				_ = json.Unmarshal(schemaBytes, &parameters)
				// Normalize schema types from lowercase (JSON Schema) to uppercase (Google format)
				NormalizeSchemaTypes(parameters)
			}
		}

		out = append(out, &genai.FunctionDeclaration{
			Name:        tool.Name,
			Description: tool.Description.Value,
			Parameters:  parameters,
		})
	}
	return out
}

// convertAnthropicToolChoiceViewToGoogle converts a normalized tool_choice to
// a Google tool config.
func convertAnthropicToolChoiceViewToGoogle(tc anthropic.ToolChoiceUnionParam) *genai.ToolConfig {
	config := &genai.ToolConfig{
		FunctionCallingConfig: &genai.FunctionCallingConfig{},
	}

	if tc.OfAuto != nil {
		config.FunctionCallingConfig.Mode = genai.FunctionCallingConfigModeAuto
	}
	if tc.OfTool != nil {
		config.FunctionCallingConfig.Mode = genai.FunctionCallingConfigModeAny
		config.FunctionCallingConfig.AllowedFunctionNames = []string{tc.OfTool.Name}
	}
	if tc.OfAny != nil {
		config.FunctionCallingConfig.Mode = genai.FunctionCallingConfigModeAny
	}
	if tc.OfNone != nil {
		config.FunctionCallingConfig.Mode = genai.FunctionCallingConfigModeNone
	}

	// Default to auto
	if config.FunctionCallingConfig.Mode == "" {
		config.FunctionCallingConfig.Mode = genai.FunctionCallingConfigModeAuto
	}
	return config
}
