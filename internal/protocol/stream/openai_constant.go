package stream

import "github.com/tingly-dev/tingly-box/internal/protocol/wire"

const (
	// OpenAI finish reasons not defined in openai package
	openaiFinishReasonToolCalls    = "tool_calls"
	openaiFinishReasonFunctionCall = "function_call"
)

// OpenAI extra field names that map to Anthropic content blocks
const OpenaiFieldReasoningContent = wire.ChatFieldReasoningContent

// OpenAI tool call ID max length (40 characters per OpenAI API spec)
const maxToolCallIDLength = 40
