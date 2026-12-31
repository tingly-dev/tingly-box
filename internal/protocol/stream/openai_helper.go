package stream

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"github.com/tidwall/gjson"

	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/protocol/wire"
)

// OpenAIResponsesEvent writes one Responses API SSE event, flushes, and marks
// TTFT on the first content-bearing (*.delta) event. MarkFirstToken is idempotent.
func OpenAIResponsesEvent(c *gin.Context, event string, v any) {
	if isOpenAIResponsesContentEvent(event) {
		protocol.MarkFirstToken(c)
	}
	recordResponsesEventTermination(c, event, v)
	switch vv := v.(type) {
	case []byte:
		c.Writer.WriteString(fmt.Sprintf("event: %s\ndata: %s\n\n", event, string(vv)))
	case string:
		c.Writer.WriteString(fmt.Sprintf("event: %s\ndata: %s\n\n", event, vv))
	default:
		data, err := json.Marshal(v)
		if err != nil {
			logrus.WithContext(c.Request.Context()).Errorf("OpenAISSE: failed to marshal: %v", err)
			return
		}
		c.Writer.WriteString(fmt.Sprintf("event: %s\ndata: %s\n\n", event, data))
	}
}

// isOpenAIResponsesContentEvent reports whether a Responses API event carries
// content, which always arrives as a *.delta event.
func isOpenAIResponsesContentEvent(eventType string) bool {
	return strings.HasSuffix(eventType, ".delta")
}

// isOpenAIChatContentChunk reports whether an OpenAI Chat chunk carries content
// (text / tool calls / reasoning), skipping the leading role-only delta.
func isOpenAIChatContentChunk(chunk wire.ChatStreamChunk) bool {
	for _, choice := range chunk.Choices {
		if choice.Delta.Content != "" ||
			len(choice.Delta.ToolCalls) > 0 ||
			choice.Delta.ReasoningContent != "" {
			return true
		}
	}
	return false
}

// isOpenAIChatChunkMapContent is the raw-map variant of isOpenAIChatContentChunk
// for handlers that build OpenAI Chat chunks directly as maps.
func isOpenAIChatChunkMapContent(chunk map[string]interface{}) bool {
	choices, ok := chunk["choices"].([]map[string]interface{})
	if !ok {
		return false
	}
	for _, choice := range choices {
		delta, ok := choice["delta"].(map[string]interface{})
		if !ok {
			continue
		}
		if c, _ := delta["content"].(string); c != "" {
			return true
		}
		if tc, _ := delta["tool_calls"].([]map[string]interface{}); len(tc) > 0 {
			return true
		}
		if rc, _ := delta["reasoning_content"].(string); rc != "" {
			return true
		}
		if rf, _ := delta["refusal"].(string); rf != "" {
			return true
		}
	}
	return false
}

// OpenAISSE marshals v to JSON and writes it as an OpenAI-style SSE data line, then flushes.
// MENTION: Must keep extra space after "data:" to match OpenAI wire format.
func OpenAISSE(c *gin.Context, v any) {
	recordChatChunkTermination(c, v)
	switch vv := v.(type) {
	case []byte:
		c.Writer.WriteString(fmt.Sprintf("data: %s\n\n", string(vv)))
	case string:
		c.Writer.WriteString(fmt.Sprintf("data: %s\n\n", vv))
	default:
		data, err := json.Marshal(v)
		if err != nil {
			logrus.WithContext(c.Request.Context()).Errorf("OpenAISSE: failed to marshal: %v", err)
			return
		}
		c.Writer.WriteString(fmt.Sprintf("data: %s\n\n", data))
	}
}

// OpenAISSEDone writes the SSE [DONE] terminator and flushes.
func OpenAISSEDone(c *gin.Context) {
	c.Writer.WriteString("data: [DONE]\n\n")
}

// recordChatChunkTermination records the finish_reason a Chat Completions chunk
// delivers to the client for the output-token diagnostics (#2915). Only the
// terminal chunk carries one, so non-terminal chunks pay a map lookup.
func recordChatChunkTermination(c *gin.Context, v any) {
	var reason string
	switch vv := v.(type) {
	case map[string]interface{}:
		reason = chatChunkMapFinishReason(vv)
	case wire.ChatStreamChunk:
		reason = chatChunkWireFinishReason(vv)
	case *wire.ChatStreamChunk:
		if vv != nil {
			reason = chatChunkWireFinishReason(*vv)
		}
	case []byte:
		reason = chatChunkJSONFinishReason(vv)
	case string:
		reason = chatChunkJSONFinishReason([]byte(vv))
	}
	if reason != "" {
		protocol.RecordTranslatedStopReason(c, reason)
	}
}

func chatChunkMapFinishReason(chunk map[string]interface{}) string {
	switch choices := chunk["choices"].(type) {
	case []map[string]interface{}:
		if len(choices) > 0 {
			reason, _ := choices[0]["finish_reason"].(string)
			return reason
		}
	case []interface{}:
		if len(choices) > 0 {
			if choice, ok := choices[0].(map[string]interface{}); ok {
				reason, _ := choice["finish_reason"].(string)
				return reason
			}
		}
	}
	return ""
}

func chatChunkWireFinishReason(chunk wire.ChatStreamChunk) string {
	if len(chunk.Choices) == 0 || chunk.Choices[0].FinishReason == nil {
		return ""
	}
	return *chunk.Choices[0].FinishReason
}

func chatChunkJSONFinishReason(raw []byte) string {
	if !bytes.Contains(raw, []byte("finish_reason")) {
		return ""
	}
	return gjson.GetBytes(raw, "choices.0.finish_reason").String()
}

// recordResponsesEventTermination records the termination reason a terminal
// Responses API event delivers to the client for the output-token diagnostics
// (#2915). Terminal events occur once per stream, so the generic marshal path
// is cold.
func recordResponsesEventTermination(c *gin.Context, event string, v any) {
	switch event {
	case "response.completed", "response.incomplete", "response.failed", "response.cancelled":
	default:
		return
	}
	var raw []byte
	switch vv := v.(type) {
	case []byte:
		raw = vv
	case string:
		raw = []byte(vv)
	default:
		data, err := json.Marshal(v)
		if err != nil {
			return
		}
		raw = data
	}
	reason := protocol.ResponsesTerminationReason(
		gjson.GetBytes(raw, "response.incomplete_details.reason").String(),
		gjson.GetBytes(raw, "response.status").String(),
	)
	if reason != "" {
		protocol.RecordTranslatedStopReason(c, reason)
	}
}

// FilterSpecialFields removes special fields that have dedicated content blocks
// e.g., reasoning_content is handled as thinking block, not merged into text_delta
func FilterSpecialFields(extras map[string]interface{}) map[string]interface{} {
	if extras == nil || len(extras) == 0 {
		return extras
	}
	result := make(map[string]interface{})
	for k, v := range extras {
		if k != OpenaiFieldReasoningContent {
			result[k] = v
		}
	}
	return result
}

// ExtractReasoningText normalizes upstream thinking text from a decoded
// message/delta map into the DeepSeek-style reasoning_content spelling:
// reasoning_content passes through, reasoning is taken as-is, and
// reasoning_details entries concatenate by their text field, in that priority
// order. Only string values count — object-shaped variants stay untouched
// rather than being stringified. Returns "" when the map carries no thinking
// text, so callers can skip emitting the field entirely (#1773).
func ExtractReasoningText(extras map[string]interface{}) string {
	if len(extras) == 0 {
		return ""
	}
	if s, ok := extras[OpenaiFieldReasoningContent].(string); ok && s != "" {
		return s
	}
	if s, ok := extras["reasoning"].(string); ok && s != "" {
		return s
	}
	details, ok := extras["reasoning_details"].([]interface{})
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

// FilterOpenAIProtocolFields removes OpenAI protocol fields that should NOT appear in Anthropic message_delta.
// These fields are already properly handled via content_block events and should not be duplicated.
func FilterOpenAIProtocolFields(extras map[string]interface{}) map[string]interface{} {
	if extras == nil || len(extras) == 0 {
		return extras
	}
	result := make(map[string]interface{})
	// OpenAI protocol fields that must not appear in Anthropic message_delta
	// - content: handled via content_block_start/delta for text
	// - role: always "assistant" in responses, not needed in delta
	// - tool_calls: handled via content_block_start/delta/stop for tool_use
	// - refusal: handled via content_block for refusal text
	openAIProtocolFields := map[string]bool{
		"content":    true,
		"role":       true,
		"tool_calls": true,
		"refusal":    true,
	}
	for k, v := range extras {
		if !openAIProtocolFields[k] {
			result[k] = v
		}
	}
	return result
}

// GenerateObfuscationString generates a random string similar to "KOJz1A"
func GenerateObfuscationString() string {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		// Fallback to timestamp-based if crypto rand fails
		return base64.URLEncoding.EncodeToString([]byte(fmt.Sprintf("%d", time.Now().UnixNano())))[:6]
	}
	return base64.URLEncoding.EncodeToString(b)[:6]
}

// parseRawJSON parses raw JSON string into map[string]interface{}
func parseRawJSON(rawJSON string) map[string]interface{} {
	if rawJSON == "" {
		return nil
	}
	var result map[string]interface{}
	if err := json.Unmarshal([]byte(rawJSON), &result); err != nil {
		return nil
	}
	return result
}

// mergeMaps merges extra fields into the base map
func mergeMaps(base map[string]interface{}, extra map[string]interface{}) map[string]interface{} {
	if extra == nil || len(extra) == 0 {
		return base
	}
	if base == nil {
		base = make(map[string]interface{})
	}
	maps.Copy(base, extra)
	return base
}

// extractString extracts string value from interface{}, handling different types
func extractString(v interface{}) string {
	if v == nil {
		return ""
	}
	switch tv := v.(type) {
	case string:
		return tv
	case []byte:
		return string(tv)
	default:
		return fmt.Sprintf("%v", tv)
	}
}

// truncateToolCallID ensures tool call ID doesn't exceed OpenAI's 40 character limit
// OpenAI API requires tool_call.id to be <= 40 characters
func truncateToolCallID(id string) string {
	if len(id) <= maxToolCallIDLength {
		return id
	}
	// Truncate to max length and add a suffix to indicate truncation
	return id[:maxToolCallIDLength]
}

// rewriteToolCallIDForAnthropic converts an OpenAI-style tool call ID (call_...) to an
// Anthropic-style ID (toolu_...) for protocol compliance, then truncates if necessary.
func rewriteToolCallIDForAnthropic(id string) string {
	// MENTION: we keep this in comment but do not use it for loose.
	//const openAIPrefix = "call_"
	//const anthropicPrefix = "toolu_"
	//if len(id) >= len(openAIPrefix) && id[:len(openAIPrefix)] == openAIPrefix {
	//	id = anthropicPrefix + id[len(openAIPrefix):]
	//}
	return truncateToolCallID(id)
}

// pendingToolCall tracks a tool call being assembled from stream chunks
type pendingToolCall struct {
	id    string
	name  string
	input string
	emit  bool
}

// openaiChatSSEWriter returns a handleFunc that writes OpenAI Chat wire chunks
// (both normal chunks and error chunks) as SSE, and marks TTFT on the first
// content-bearing chunk.
func openaiChatSSEWriter(c *gin.Context) func(event interface{}) error {
	return func(event interface{}) error {
		if chunk, ok := event.(wire.ChatStreamChunk); ok {
			if isOpenAIChatContentChunk(chunk) {
				protocol.MarkFirstToken(c)
			}
		}
		OpenAISSE(c, event)
		return nil
	}
}

// writeSSEChunk writes a single SSE chunk — kept for callers in other files.
func writeSSEChunk(c *gin.Context, _ interface{ Flush() }, chunk any) {
	OpenAISSE(c, chunk)
}
