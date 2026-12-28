package virtualserver

import (
	"encoding/json"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/openai/openai-go/v4"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/vmodel"
)

// ChatCompletionRequest is an OpenAI-compatible chat completion request.
type ChatCompletionRequest = protocol.OpenAIChatCompletionRequest

// Response types aliased from OpenAI SDK
type (
	ChatCompletionResponse       = openai.ChatCompletion
	Choice                       = openai.ChatCompletionChoice
	Message                      = openai.ChatCompletionMessage
	ToolCall                     = openai.ChatCompletionMessageFunctionToolCall
	FunctionCall                 = openai.ChatCompletionMessageFunctionToolCallFunction
	Usage                        = openai.CompletionUsage
	ChatCompletionStreamResponse = openai.ChatCompletionChunk
	StreamChoice                 = openai.ChatCompletionChunkChoice
	Delta                        = openai.ChatCompletionChunkChoiceDelta
)

// OpenAIModelsResponse is the OpenAI models list response format.
type OpenAIModelsResponse struct {
	Object string         `json:"object"`
	Data   []vmodel.Model `json:"data"`
}

// AnthropicModelsResponse is Anthropic's native /v1/models envelope. It
// differs from OpenAI's shape (no "object" field; cursor fields instead).
// We always emit has_more=false because vmodel returns the full registry in
// one shot.
type AnthropicModelsResponse struct {
	Data    []vmodel.Model `json:"data"`
	FirstID string         `json:"first_id"`
	LastID  string         `json:"last_id"`
	HasMore bool           `json:"has_more"`
}

// Request types aliased from protocol / Anthropic SDK
type (
	AnthropicMessageRequest = protocol.AnthropicBetaMessagesRequest
	AnthropicMessage        = anthropic.BetaMessageParam
	AnthropicTool           = anthropic.BetaToolParam
)

// AnthropicMessageResponse is an Anthropic-compatible message response.
type AnthropicMessageResponse struct {
	ID         string             `json:"id"`
	Type       string             `json:"type"`
	Role       string             `json:"role"`
	Model      string             `json:"model"`
	Content    []AnthropicContent `json:"content"`
	StopReason string             `json:"stop_reason"`
	Usage      AnthropicUsage     `json:"usage"`
	// SafeguardResults is auto mode's server-side review verdict, set only for
	// requests that carry `safeguards` and models that review (see
	// anthropic.SafeguardReviewer).
	SafeguardResults json.RawMessage `json:"safeguard_results,omitempty"`
}

// AnthropicContent is a content block in an Anthropic response.
type AnthropicContent struct {
	Type  string          `json:"type"`
	Text  string          `json:"text,omitempty"`
	ID    string          `json:"id,omitempty"`
	Name  string          `json:"name,omitempty"`
	Input json.RawMessage `json:"input,omitempty"`
}

// AnthropicUsage holds token usage in Anthropic format.
type AnthropicUsage struct {
	InputTokens         int64                         `json:"input_tokens"`
	OutputTokens        int64                         `json:"output_tokens"`
	OutputTokensDetails *AnthropicOutputTokensDetails `json:"output_tokens_details,omitempty"`
}

// AnthropicOutputTokensDetails mirrors Anthropic's usage.output_tokens_details;
// ThinkingTokens is a subset of OutputTokens (like OpenAI's reasoning_tokens).
type AnthropicOutputTokensDetails struct {
	ThinkingTokens int64 `json:"thinking_tokens"`
}

// AnthropicStreamEvent is a streaming event in Anthropic format.
type AnthropicStreamEvent struct {
	Type    string                    `json:"type"`
	Message *AnthropicMessageResponse `json:"message,omitempty"`
	// Index is a pointer so block 0 is sent: the real API always carries it on
	// content_block_* events, and Claude Code rejects a delta without one
	// (StreamMalformedEventError) and retries without streaming.
	Index *int            `json:"index,omitempty"`
	Delta *AnthropicDelta `json:"delta,omitempty"`
	Usage *AnthropicUsage `json:"usage,omitempty"`
}

// AnthropicDelta is a delta in an Anthropic streaming response.
type AnthropicDelta struct {
	Type       string `json:"type,omitempty"`
	Text       string `json:"text,omitempty"`
	Thinking   string `json:"thinking,omitempty"`
	StopReason string `json:"stop_reason,omitempty"`
}
