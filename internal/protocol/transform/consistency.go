package transform

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/openai/openai-go/v4"
	"github.com/openai/openai-go/v4/responses"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/protocol/request"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// ConsistencyTransform applies cross-provider normalization rules to requests.
// These rules apply to ALL providers, regardless of vendor.
//
// Consistency Transform handles:
//   - Tool Schema Normalization - Ensure type: "object", normalize properties
//   - Scenario Flags - Disable stream usage, thinking mode if needed
//   - Messages Normalization - Truncate tool_call_id to 40 chars
//   - Validation - Check max_tokens, temperature ranges
type ConsistencyTransform struct {
	targetAPIStyle protocol.APIType
}

// NewConsistencyTransform creates a new ConsistencyTransform for the given target API style.
func NewConsistencyTransform(targetAPIStyle protocol.APIType) *ConsistencyTransform {
	return &ConsistencyTransform{
		targetAPIStyle: targetAPIStyle,
	}
}

// Name returns the transform name for logging and tracking.
func (t *ConsistencyTransform) Name() string {
	return "consistency_normalize"
}

// Apply executes the consistency normalization based on the target API style.
// Modifies ctx.Request in place and returns an error if transformation fails.
func (t *ConsistencyTransform) Apply(ctx *TransformContext) error {
	switch t.targetAPIStyle {
	case protocol.TypeOpenAIChat:
		return t.normalizeChatCompletion(ctx)
	case protocol.TypeOpenAIResponses:
		return t.normalizeResponses(ctx)
	case protocol.TypeAnthropicV1:
		return t.normalizeAnthropicV1(ctx)
	case protocol.TypeAnthropicBeta:
		return t.normalizeAnthropicBeta(ctx)
	default:
		// No transformation for unknown API styles
		return nil
	}
}

// normalizeChatCompletion applies consistency rules to OpenAI Chat Completions requests.
func (t *ConsistencyTransform) normalizeChatCompletion(ctx *TransformContext) error {
	req, ok := ctx.Request.(*openai.ChatCompletionNewParams)
	if !ok {
		return &ValidationError{
			Field:   "request",
			Message: fmt.Sprintf("expected *openai.ChatCompletionNewParams for OpenAI Chat normalization, got %T", ctx.Request),
			Value:   ctx.Request,
		}
	}

	// 1. Normalize tool schemas (all providers)
	t.normalizeToolSchemas(req)

	// 2. Ask for stream usage (all providers): Chat streams carry usage only
	// when stream_options.include_usage is set, and without it every source
	// that is not Anthropic (a Responses client, a Chat client that did not
	// ask) is recorded with estimated tokens and no cache usage (#3017).
	// SkipUsage below still turns it off.
	if ctx.IsStreaming {
		req.StreamOptions.IncludeUsage = openai.Bool(true)
	}

	// 3. Apply scenario flags (all providers)
	if ctx.ScenarioFlags != nil {
		t.applyScenarioFlags(req, ctx.ScenarioFlags, ctx.IsStreaming)
	}

	// 4. Normalize messages (e.g., tool_call_id truncation - all providers)
	t.normalizeMessages(req)

	// 5. Validate (all providers)
	if err := t.validateChatCompletion(req); err != nil {
		return err
	}

	ctx.Request = req
	return nil
}

// normalizeToolSchemas ensures tool schemas have proper structure.
// This applies to ALL providers.
//
// Normalization rules:
//   - Ensure parameters type is "object"
//   - Ensure object schemas include properties
//   - Represent zero-argument tools as a valid empty object schema
func (t *ConsistencyTransform) normalizeToolSchemas(req *openai.ChatCompletionNewParams) {
	if len(req.Tools) == 0 {
		return
	}

	for i, toolUnion := range req.Tools {
		if toolUnion.OfFunction == nil {
			continue
		}

		fn := toolUnion.OfFunction.Function

		// Some OpenAI-compatible providers validate an omitted schema as null,
		// even though OpenAI permits omitting parameters for zero-argument
		// functions. Always send a concrete empty object schema instead.
		if fn.Parameters == nil {
			fn.Parameters = map[string]interface{}{}
			req.Tools[i].OfFunction.Function.Parameters = fn.Parameters
		}
		if _, hasType := fn.Parameters["type"]; !hasType {
			fn.Parameters["type"] = "object"
		}
		if fn.Parameters["type"] == "object" {
			if props, hasProps := fn.Parameters["properties"]; !hasProps || props == nil {
				fn.Parameters["properties"] = map[string]interface{}{}
			}
		}
	}
}

// applyScenarioFlags applies scenario-specific configuration flags.
// This applies to ALL providers.
//
// Scenario flags handled:
//   - SkipUsage: Don't include usage in streaming chunks (for incompatible clients)
//   - ThinkingEffort/ThinkingMode: Override thinking mode (via OpenAIConfig in ExtraFields)
func (t *ConsistencyTransform) applyScenarioFlags(req *openai.ChatCompletionNewParams, flags *typ.ScenarioFlags, isStreaming bool) {
	// Handle stream_options - disable usage in streaming if requested
	if isStreaming && flags.SkipUsage {
		if req.StreamOptions.IncludeUsage.Value {
			req.StreamOptions.IncludeUsage.Value = false
		}
	}
	// Note: ScenarioFlags are already passed via TransformContext.ScenarioFlags
	// and should NOT be stored in ExtraFields to avoid leaking into upstream requests
}

// normalizeMessages normalizes message fields for cross-provider compatibility.
// This applies to ALL providers.
//
// Normalization rules:
//   - Align orphaned tool messages to user messages
//   - Shorten tool_call / tool_call_id values longer than 40 characters consistently on both sides
func (t *ConsistencyTransform) normalizeMessages(req *openai.ChatCompletionNewParams) {
	if len(req.Messages) == 0 {
		return
	}

	// First, align tool messages to ensure they follow assistant messages with tool_calls
	t.alignToolMessages(req)

	// Collect all existing <= 40-char IDs so shortened IDs never collide with them.
	used := make(map[string]bool)
	for i := range req.Messages {
		if assistant := req.Messages[i].OfAssistant; assistant != nil {
			for j := range assistant.ToolCalls {
				if id := assistant.ToolCalls[j].GetID(); id != nil && len(*id) <= maxToolCallIDLength {
					used[*id] = true
				}
			}
		}
		if tool := req.Messages[i].OfTool; tool != nil && len(tool.ToolCallID) <= maxToolCallIDLength {
			used[tool.ToolCallID] = true
		}
	}

	// Map every over-length ID consistently across assistant tool_calls and tool messages,
	// avoiding collisions when multiple IDs share the same 40-char prefix.
	truncateUTF8 := func(s string, maxBytes int) string {
		if maxBytes <= 0 {
			return ""
		}
		if len(s) <= maxBytes {
			return s
		}
		end := 0
		for i := range s {
			if i > maxBytes {
				break
			}
			end = i
		}
		return s[:end]
	}

	remapped := make(map[string]string)
	shorten := func(id string) string {
		if len(id) <= maxToolCallIDLength {
			return id
		}
		if mapped, ok := remapped[id]; ok {
			return mapped
		}
		sum := sha256.Sum256([]byte(id))
		digest := hex.EncodeToString(sum[:4])
		prefixLen := maxToolCallIDLength - 1 - len(digest)
		cand := truncateUTF8(id, prefixLen) + "_" + digest
		for suffix := 1; used[cand]; suffix++ {
			tag := fmt.Sprintf("_%s_%d", digest, suffix)
			cand = truncateUTF8(id, maxToolCallIDLength-len(tag)) + tag
		}
		used[cand] = true
		remapped[id] = cand
		return cand
	}

	for i := range req.Messages {
		if assistant := req.Messages[i].OfAssistant; assistant != nil {
			for j := range assistant.ToolCalls {
				if id := assistant.ToolCalls[j].GetID(); id != nil && len(*id) > maxToolCallIDLength {
					*id = shorten(*id)
				}
			}
		}
		if tool := req.Messages[i].OfTool; tool != nil && len(tool.ToolCallID) > maxToolCallIDLength {
			tool.ToolCallID = shorten(tool.ToolCallID)
		}
	}
}

// AlignToolMessagesForOpenAI converts orphaned tool messages (those without a
// matching tool_call_id) to user messages. This prevents "role 'tool' must be a
// response to preceding message with 'tool_calls'" errors.
func AlignToolMessagesForOpenAI(req *openai.ChatCompletionNewParams) {
	if len(req.Messages) == 0 {
		return
	}

	// Collect all valid tool_call_ids from assistant messages
	validToolCallIDs := make(map[string]bool)
	for _, msg := range req.Messages {
		if msg.OfAssistant == nil {
			continue
		}
		for _, tc := range msg.OfAssistant.ToolCalls {
			if id := tc.GetID(); id != nil && *id != "" {
				validToolCallIDs[*id] = true
			}
		}
	}

	// Convert orphaned tool messages to user messages
	for i := range req.Messages {
		if req.Messages[i].OfTool == nil {
			continue
		}
		toolMsg := req.Messages[i].OfTool
		toolCallID := toolMsg.ToolCallID
		if toolCallID != "" && validToolCallIDs[toolCallID] {
			continue
		}

		// Orphaned tool message, convert to user message.
		if toolMsg.Content.OfString.Valid() {
			req.Messages[i] = openai.UserMessage(toolMsg.Content.OfString.Value)
			continue
		}

		if len(toolMsg.Content.OfArrayOfContentParts) > 0 {
			parts := make([]openai.ChatCompletionContentPartUnionParam, 0, len(toolMsg.Content.OfArrayOfContentParts))
			parts = append(parts, toolMsg.Content.OfArrayOfContentParts...)
			req.Messages[i] = openai.UserMessage(parts)
			continue
		}

		req.Messages[i] = openai.UserMessage("")
	}
}

// alignToolMessages ensures tool messages follow assistant messages with tool_calls.
// OpenAI API requires that messages with role "tool" must be a response to a preceding
// message with "tool_calls". This function converts orphaned tool messages to user messages.
func (t *ConsistencyTransform) alignToolMessages(req *openai.ChatCompletionNewParams) {
	// Delegate to the public function
	AlignToolMessagesForOpenAI(req)
}

// validateChatCompletion validates request parameters against OpenAI API constraints.
// This applies to ALL providers.
//
// Validation rules:
//   - Temperature: Must be between 0 and 2 (inclusive)
//   - MaxTokens: Should be positive if specified
//   - TopP: Must be between 0 and 1 (inclusive)
func (t *ConsistencyTransform) validateChatCompletion(req *openai.ChatCompletionNewParams) error {
	// Validate temperature: 0 <= temperature <= 2
	if req.Temperature.Value < 0 || req.Temperature.Value > 2 {
		return &ValidationError{
			Field:   "temperature",
			Message: "temperature must be between 0 and 2",
			Value:   req.Temperature.Value,
		}
	}

	// Validate max_tokens: should be positive if specified
	if req.MaxTokens.Value < 0 {
		return &ValidationError{
			Field:   "max_tokens",
			Message: "max_tokens must be non-negative",
			Value:   req.MaxTokens.Value,
		}
	}

	// Validate top_p: 0 <= top_p <= 1
	if req.TopP.Value < 0 || req.TopP.Value > 1 {
		return &ValidationError{
			Field:   "top_p",
			Message: "top_p must be between 0 and 1",
			Value:   req.TopP.Value,
		}
	}

	return nil
}

// normalizeResponses applies consistency rules to OpenAI Responses API requests.
func (t *ConsistencyTransform) normalizeResponses(ctx *TransformContext) error {
	req, ok := ctx.Request.(*responses.ResponseNewParams)
	if !ok {
		return &ValidationError{
			Field:   "request",
			Message: fmt.Sprintf("expected *responses.ResponseNewParams for Responses API normalization, got %T", ctx.Request),
			Value:   ctx.Request,
		}
	}

	// 1. Normalize tool schemas (all providers)
	t.normalizeResponseToolSchemas(req)

	// 2. Apply scenario flags (all providers)
	if ctx.ScenarioFlags != nil {
		t.applyResponseScenarioFlags(req, ctx.ScenarioFlags, ctx.IsStreaming)
	}

	// 3. Validate (all providers)
	if err := t.validateResponses(req); err != nil {
		return err
	}

	ctx.Request = req
	return nil
}

// normalizeResponseToolSchemas ensures tool schemas have proper structure for Responses API.
// This applies to ALL providers.
//
// Normalization rules:
//   - Ensure parameters type is "object"
//   - Ensure object schemas include properties
//   - Represent zero-argument tools as a valid empty object schema
func (t *ConsistencyTransform) normalizeResponseToolSchemas(req *responses.ResponseNewParams) {
	if len(req.Tools) == 0 {
		return
	}

	for i, toolUnion := range req.Tools {
		if toolUnion.OfFunction == nil {
			continue
		}

		fn := toolUnion.OfFunction

		if fn.Parameters == nil {
			fn.Parameters = map[string]interface{}{}
			req.Tools[i].OfFunction.Parameters = fn.Parameters
		}
		if _, hasType := fn.Parameters["type"]; !hasType {
			fn.Parameters["type"] = "object"
		}
		if fn.Parameters["type"] == "object" {
			if props, hasProps := fn.Parameters["properties"]; !hasProps || props == nil {
				fn.Parameters["properties"] = map[string]interface{}{}
			}
		}
	}
}

// applyResponseScenarioFlags applies scenario-specific configuration flags for Responses API.
// This applies to ALL providers.
//
// Scenario flags handled:
//   - SkipUsage: Don't include obfuscation in streaming chunks (for incompatible clients)
func (t *ConsistencyTransform) applyResponseScenarioFlags(req *responses.ResponseNewParams, flags *typ.ScenarioFlags, isStreaming bool) {
	// Handle stream_options - disable obfuscation in streaming if requested
	if isStreaming && flags.SkipUsage {
		if req.StreamOptions.IncludeObfuscation.Value {
			req.StreamOptions.IncludeObfuscation.Value = false
		}
	}
	// Note: ScenarioFlags are already passed via TransformContext.ScenarioFlags
	// and should NOT be stored in ExtraFields to avoid leaking into upstream requests
}

// validateResponses validates request parameters against OpenAI Responses API constraints.
// This applies to ALL providers.
//
// Validation rules:
//   - Temperature: Must be between 0 and 2 (inclusive)
//   - MaxOutputTokens: Should be positive if specified
//   - TopP: Must be between 0 and 1 (inclusive)
func (t *ConsistencyTransform) validateResponses(req *responses.ResponseNewParams) error {
	// Validate temperature: 0 <= temperature <= 2. A set field is checked;
	// an omitted one is not a value at all.
	if req.Temperature.Valid() && (req.Temperature.Value < 0 || req.Temperature.Value > 2) {
		return &ValidationError{
			Field:   "temperature",
			Message: "temperature must be between 0 and 2",
			Value:   req.Temperature.Value,
		}
	}

	// Validate max_output_tokens: should be positive if specified
	if req.MaxOutputTokens.Valid() && req.MaxOutputTokens.Value < 0 {
		return &ValidationError{
			Field:   "max_output_tokens",
			Message: "max_output_tokens must be non-negative",
			Value:   req.MaxOutputTokens.Value,
		}
	}

	// Validate top_p: 0 <= top_p <= 1
	if req.TopP.Valid() && (req.TopP.Value < 0 || req.TopP.Value > 1) {
		return &ValidationError{
			Field:   "top_p",
			Message: "top_p must be between 0 and 1",
			Value:   req.TopP.Value,
		}
	}

	return nil
}

// normalizeAnthropicV1 applies consistency rules to Anthropic v1 requests.
func (t *ConsistencyTransform) normalizeAnthropicV1(ctx *TransformContext) error {
	req, ok := ctx.Request.(*anthropic.MessageNewParams)
	if !ok {
		return &ValidationError{
			Field:   "request",
			Message: fmt.Sprintf("expected *anthropic.MessageNewParams for Anthropic v1 normalization, got %T", ctx.Request),
			Value:   ctx.Request,
		}
	}

	// 1. Normalize tool schemas
	t.normalizeAnthropicV1ToolSchemas(req)

	// 2. Apply scenario flags
	if ctx.ScenarioFlags != nil {
		t.applyAnthropicV1ScenarioFlags(req, ctx.ScenarioFlags)
	}

	// 3. Normalize messages
	t.normalizeAnthropicV1Messages(req)

	// 4. Validate
	if err := t.validateAnthropicV1(req); err != nil {
		return err
	}

	ctx.Request = req
	return nil
}

// normalizeAnthropicBeta applies consistency rules to Anthropic beta requests.
func (t *ConsistencyTransform) normalizeAnthropicBeta(ctx *TransformContext) error {
	req, ok := ctx.Request.(*anthropic.BetaMessageNewParams)
	if !ok {
		return &ValidationError{
			Field:   "request",
			Message: fmt.Sprintf("expected *anthropic.BetaMessageNewParams for Anthropic beta normalization, got %T", ctx.Request),
			Value:   ctx.Request,
		}
	}

	// 1. Normalize tool schemas
	t.normalizeAnthropicBetaToolSchemas(req)

	// 2. Apply scenario flags
	if ctx.ScenarioFlags != nil {
		t.applyAnthropicBetaScenarioFlags(req, ctx.ScenarioFlags)
	}

	// 3. Normalize messages
	t.normalizeAnthropicBetaMessages(req)

	// 4. Validate
	if err := t.validateAnthropicBeta(req); err != nil {
		return err
	}

	ctx.Request = req
	return nil
}

// normalizeAnthropicV1ToolSchemas ensures tool schemas follow Anthropic's requirements
func (t *ConsistencyTransform) normalizeAnthropicV1ToolSchemas(req *anthropic.MessageNewParams) {
	if len(req.Tools) == 0 {
		return
	}

	// Anthropic has specific requirements for tool schemas
	// - input_schema must be a valid JSON Schema with type: "object"
	// - properties must be defined
	for i := range req.Tools {
		toolUnion := req.Tools[i]
		if tool := toolUnion.OfTool; tool != nil {
			schema := tool.InputSchema

			// Normalize properties - check if it's a map
			if props, ok := schema.Properties.(map[string]interface{}); ok && len(props) == 0 {
				// If no properties, we should keep the properties field as empty map
				// but normalize the schema
			}
		}
	}
}

// applyAnthropicV1ScenarioFlags applies scenario-specific flags to the request
func (t *ConsistencyTransform) applyAnthropicV1ScenarioFlags(req *anthropic.MessageNewParams, flags *typ.ScenarioFlags) {
	// Note: Stream is handled at the client level in Anthropic's SDK, not in the request body
	// So we don't modify req.Stream here

	// Store flags in ExtraFields for potential use downstream
	// Note: MessageNewParams doesn't have ExtraFields, so we skip this for now
	// If needed in the future, we can add a custom field to handle this
}

// normalizeAnthropicV1Messages applies message-level normalizations
func (t *ConsistencyTransform) normalizeAnthropicV1Messages(req *anthropic.MessageNewParams) {
	// Anthropic has specific message format requirements
	// This is where we'd add any message-level transformations
	// Currently no specific normalizations needed for Anthropic v1
}

// validateAnthropicV1 validates the Anthropic v1 request
// validateAnthropicCommon holds the shared scalar validation for Anthropic
// v1 and beta requests; variant names the API flavour in error messages.
func validateAnthropicCommon(variant string, maxTokens int64, model string, tempValid bool, temp float64, topPValid bool, topP float64) error {
	// Validate max_tokens
	if maxTokens == 0 {
		return &ValidationError{
			Field:   "max_tokens",
			Message: "max_tokens is required for Anthropic " + variant + " Messages API",
			Value:   maxTokens,
		}
	}

	// Validate model
	if model == "" {
		return &ValidationError{
			Field:   "model",
			Message: "model is required",
			Value:   model,
		}
	}

	// Validate temperature range (Anthropic: 0-1)
	if tempValid && (temp < 0 || temp > 1) {
		return &ValidationError{
			Field:   "temperature",
			Message: "temperature must be between 0 and 1 for Anthropic " + variant,
			Value:   temp,
		}
	}

	// Validate top_p range (Anthropic: 0-1)
	if topPValid && (topP < 0 || topP > 1) {
		return &ValidationError{
			Field:   "top_p",
			Message: "top_p must be between 0 and 1 for Anthropic " + variant,
			Value:   topP,
		}
	}

	return nil
}

func (t *ConsistencyTransform) validateAnthropicV1(req *anthropic.MessageNewParams) error {
	temp := request.SamplingTemperature(req)
	topP := request.SamplingTopP(req)
	return validateAnthropicCommon("v1", req.MaxTokens, string(req.Model),
		temp.Valid(), temp.Value,
		topP.Valid(), topP.Value)
}

// normalizeAnthropicBetaToolSchemas ensures tool schemas follow Anthropic beta's requirements
func (t *ConsistencyTransform) normalizeAnthropicBetaToolSchemas(req *anthropic.BetaMessageNewParams) {
	if len(req.Tools) == 0 {
		return
	}

	// Anthropic beta may have extended tool schema requirements
	// For now, apply the same basic normalization as v1
	for i := range req.Tools {
		toolUnion := req.Tools[i]
		if tool := toolUnion.OfTool; tool != nil {
			schema := tool.InputSchema

			// Normalize properties - check if it's a map
			if props, ok := schema.Properties.(map[string]interface{}); ok && len(props) == 0 {
				// If no properties, we should keep the properties field as empty map
				// but normalize the schema
			}
		}
	}
}

// applyAnthropicBetaScenarioFlags applies scenario-specific flags to the request
func (t *ConsistencyTransform) applyAnthropicBetaScenarioFlags(req *anthropic.BetaMessageNewParams, flags *typ.ScenarioFlags) {
	// Note: Stream is handled at the client level in Anthropic's SDK, not in the request body
	// So we don't modify req.Stream here

	// Store flags in ExtraFields for potential use downstream
	// Note: BetaMessageNewParams doesn't have ExtraFields, so we skip this for now
	// If needed in the future, we can add a custom field to handle this
}

// normalizeAnthropicBetaMessages applies message-level normalizations
func (t *ConsistencyTransform) normalizeAnthropicBetaMessages(req *anthropic.BetaMessageNewParams) {
	// Anthropic beta supports additional message types
	// This is where we'd add any message-level transformations
	// Currently no specific normalizations needed for Anthropic beta
}

// validateAnthropicBeta validates the Anthropic beta request
func (t *ConsistencyTransform) validateAnthropicBeta(req *anthropic.BetaMessageNewParams) error {
	temp := request.SamplingTemperature(req)
	topP := request.SamplingTopP(req)
	return validateAnthropicCommon("beta", req.MaxTokens, string(req.Model),
		temp.Valid(), temp.Value,
		topP.Valid(), topP.Value)
}

// Constants
const (
	// maxToolCallIDLength is the maximum length for tool_call_id in OpenAI API
	// OpenAI API requires tool_call.id to be <= 40 characters
	maxToolCallIDLength = 40
)

// ValidationError represents a validation error for request parameters.
type ValidationError struct {
	Field   string      `json:"field"`
	Message string      `json:"message"`
	Value   interface{} `json:"value,omitempty"`
}

// Error implements the error interface.
func (e *ValidationError) Error() string {
	if e.Value != nil {
		return "validation error: " + e.Message + " (field: " + e.Field + ", value: " + fmt.Sprintf("%v", e.Value) + ")"
	}
	return "validation error: " + e.Message + " (field: " + e.Field + ")"
}
