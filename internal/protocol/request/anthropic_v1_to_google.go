package request

import (
	"github.com/anthropics/anthropic-sdk-go/v2"
	"google.golang.org/genai"
)

// ConvertAnthropicToGoogleRequest converts Anthropic request to Google format.
// The conversion is shared with the Beta variant via the normalized request
// view (see anthropic_view.go).
func ConvertAnthropicToGoogleRequest(anthropicReq *anthropic.MessageNewParams, defaultMaxTokens int64) (string, []*genai.Content, *genai.GenerateContentConfig) {
	_ = defaultMaxTokens
	return convertAnthropicViewToGoogleRequest(viewAnthropicV1Request(anthropicReq))
}

func ConvertAnthropicToGoogleTools(tools []anthropic.ToolUnionParam) []*genai.FunctionDeclaration {
	return convertAnthropicToolViewsToGoogle(tools)
}

func ConvertAnthropicToGoogleToolChoice(tc *anthropic.ToolChoiceUnionParam) *genai.ToolConfig {
	if tc == nil {
		return convertAnthropicToolChoiceViewToGoogle(anthropic.ToolChoiceUnionParam{})
	}
	return convertAnthropicToolChoiceViewToGoogle(*tc)
}
