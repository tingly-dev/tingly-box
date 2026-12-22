package request

import (
	"fmt"

	"github.com/openai/openai-go/v4/responses"
	"google.golang.org/genai"
)

// ConvertResponsesToGoogleRequest uses the gateway's Responses history
// normalization and its Google converter, not a second provider-specific
// implementation. The Google endpoint is stateless; a remote response ID
// cannot substitute for explicit conversation history.
func ConvertResponsesToGoogleRequest(req *responses.ResponseNewParams, defaultMaxTokens int64) (string, []*genai.Content, *genai.GenerateContentConfig, error) {
	if req.PreviousResponseID.Value != "" || req.Conversation.OfString.Value != "" || req.Conversation.OfConversationObject != nil {
		return "", nil, nil, fmt.Errorf("previous_response_id or conversation is unsupported for Google providers; send explicit input history")
	}
	if req.Background.Value {
		return "", nil, nil, fmt.Errorf("background responses are unsupported for Google providers")
	}
	for _, item := range req.Input.OfInputItemList {
		if item.OfItemReference != nil {
			return "", nil, nil, fmt.Errorf("stored item references are unsupported for Google providers; send explicit history")
		}
	}
	model, contents, config := ConvertOpenAIToGoogleRequest(ConvertOpenAIResponsesToChat(req, defaultMaxTokens), defaultMaxTokens)
	if format := req.Text.Format; format.OfJSONSchema != nil {
		config.ResponseMIMEType = "application/json"
		config.ResponseJsonSchema = format.OfJSONSchema.Schema
	} else if format.OfJSONObject != nil {
		config.ResponseMIMEType = "application/json"
	}
	// Parallel tool results belong to the same user turn.
	merged := make([]*genai.Content, 0, len(contents))
	for _, content := range contents {
		if len(merged) > 0 && merged[len(merged)-1].Role == content.Role {
			merged[len(merged)-1].Parts = append(merged[len(merged)-1].Parts, content.Parts...)
		} else {
			merged = append(merged, content)
		}
	}
	return model, merged, config, nil
}
