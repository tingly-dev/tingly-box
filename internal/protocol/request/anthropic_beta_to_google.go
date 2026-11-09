package request

import (
	"github.com/anthropics/anthropic-sdk-go/v2"
	"google.golang.org/genai"
)

// ConvertAnthropicBetaToGoogleRequest converts Anthropic beta request to
// Google format via the shared normalized request view.
func ConvertAnthropicBetaToGoogleRequest(anthropicReq *anthropic.BetaMessageNewParams, defaultMaxTokens int64) (string, []*genai.Content, *genai.GenerateContentConfig) {
	_ = defaultMaxTokens
	return convertAnthropicViewToGoogleRequest(viewAnthropicBetaRequest(anthropicReq))
}

func ConvertAnthropicBetaToGoogleTools(tools []anthropic.BetaToolUnionParam) []*genai.FunctionDeclaration {
	return convertAnthropicToolViewsToGoogle(viewAnthropicBetaTools(tools))
}

func ConvertAnthropicBetaToGoogleToolChoice(tc *anthropic.BetaToolChoiceUnionParam) *genai.ToolConfig {
	return convertAnthropicToolChoiceViewToGoogle(viewAnthropicBetaToolChoice(tc))
}
