package wire

import "strings"

// OpenAI Chat response field spellings that carry extended-thinking text:
// DeepSeek uses reasoning_content, OpenRouter-style providers use reasoning
// and reasoning_details. They all mean the same thing to an Anthropic client.
const (
	ChatFieldReasoningContent = "reasoning_content"
	ChatFieldReasoning        = "reasoning"
	ChatFieldReasoningDetails = "reasoning_details"
)

// IsChatReasoningField reports whether key is one of the OpenAI Chat extras
// spellings that carry thinking text.
func IsChatReasoningField(key string) bool {
	return key == ChatFieldReasoningContent || key == ChatFieldReasoning || key == ChatFieldReasoningDetails
}

// ExtractReasoningText normalizes upstream thinking text from a decoded
// message/delta map: reasoning_content passes through, reasoning is taken
// as-is, and reasoning_details entries concatenate by their text field, in
// that priority order. Only string values count — object-shaped variants stay
// untouched rather than being stringified. Returns "" when the map carries no
// thinking text, so callers can skip emitting the field entirely (#1773).
func ExtractReasoningText(extras map[string]interface{}) string {
	if len(extras) == 0 {
		return ""
	}
	if s, ok := extras[ChatFieldReasoningContent].(string); ok && s != "" {
		return s
	}
	if s, ok := extras[ChatFieldReasoning].(string); ok && s != "" {
		return s
	}
	details, ok := extras[ChatFieldReasoningDetails].([]interface{})
	if !ok {
		return ""
	}
	var text strings.Builder
	for _, detail := range details {
		if m, ok := detail.(map[string]interface{}); ok {
			if s, ok := m["text"].(string); ok {
				text.WriteString(s)
			}
		}
	}
	return text.String()
}
