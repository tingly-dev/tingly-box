package nonstream

import (
	"fmt"

	"github.com/openai/openai-go/v4/responses"
)

// IsEmptyResponsesIncomplete reports whether a Responses API response that
// ended incomplete was rejected by the upstream before the request was
// processed: it reported zero input and output usage and produced no content.
// Genuine truncation (max_output_tokens) reports non-zero usage and/or output,
// so it keeps mapping to Anthropic's max_tokens stop reason. Mapping this
// empty shape does is misleading: the client reports an output-token limit
// that was never hit.
func IsEmptyResponsesIncomplete(rs *responses.Response) bool {
	if rs == nil || rs.Usage.InputTokens != 0 || rs.Usage.OutputTokens != 0 {
		return false
	}
	for _, output := range rs.Output {
		switch output.Type {
		case "function_call", "custom_tool_call", "mcp_call":
			return false
		}
		for _, content := range output.Content {
			if content.Text != "" {
				return false
			}
		}
	}
	return true
}

// EmptyResponsesIncompleteMessage describes an empty incomplete Responses API
// terminal, preserving the upstream incomplete reason. Streaming and
// non-streaming converters share it so both surface the upstream rejection
// instead of a fabricated output-token limit error.
func EmptyResponsesIncompleteMessage(reason string) string {
	return fmt.Sprintf(
		"upstream Responses API rejected the request before processing it: response.incomplete (reason=%q) reported zero input/output usage and no output; real output-token truncation reports non-zero usage",
		reason,
	)
}
