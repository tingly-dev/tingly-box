package request

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/tingly-dev/tingly-box/internal/protocol/msgparam"
)

const (
	// OpenAI tool call ID max length (40 characters per OpenAI API spec)
	maxToolCallIDLength = 40
)

type handler func(map[string]interface{}) map[string]interface{}

// truncateToolCallID ensures tool call ID doesn't exceed OpenAI's 40 character limit
// OpenAI API requires tool_call.id to be <= 40 characters
func truncateToolCallID(id string) string {
	if len(id) <= maxToolCallIDLength {
		return id
	}
	// Truncate to max length and add a suffix to indicate truncation
	return id[:maxToolCallIDLength]
}

// mapAnthropicToolIDs reserves existing short IDs before assigning distinct
// bounded IDs to long ones. Both calls and results share this request map.
func mapAnthropicToolIDs(messages []anthropic.MessageParam) map[string]string {
	var mapped map[string]string
	var pending []string
	for _, message := range messages {
		for _, block := range msgparam.Content(message) {
			var id string
			if block.OfToolUse != nil {
				id = block.OfToolUse.ID
			} else if block.OfToolResult != nil {
				id = block.OfToolResult.ToolUseID
			}
			if len(id) <= maxToolCallIDLength {
				continue
			}
			if mapped == nil {
				mapped = make(map[string]string)
			}
			if _, seen := mapped[id]; !seen {
				mapped[id] = ""
				pending = append(pending, id)
			}
		}
	}
	if mapped == nil {
		return nil
	}

	// Reserve existing short IDs before assigning generated IDs so a generated
	// value cannot alias a real tool call in the same request.
	for _, message := range messages {
		for _, block := range msgparam.Content(message) {
			var id string
			if block.OfToolUse != nil {
				id = block.OfToolUse.ID
			} else if block.OfToolResult != nil {
				id = block.OfToolResult.ToolUseID
			}
			if id != "" && len(id) <= maxToolCallIDLength {
				mapped[id] = id
			}
		}
	}

	for _, id := range pending {
		for n := 0; ; n++ {
			sum := sha256.Sum256([]byte(id + "\x00" + strconv.Itoa(n)))
			candidate := hex.EncodeToString(sum[:maxToolCallIDLength/2])
			if _, used := mapped[candidate]; !used {
				mapped[id], mapped[candidate] = candidate, candidate
				break
			}
		}
	}
	return mapped
}
