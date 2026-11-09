package request

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/genai"

	"github.com/tingly-dev/tingly-box/internal/protocol/msgparam"
)

// TestConvertGoogleToAnthropicRequestComplex tests complex Google to Anthropic request conversions
func TestConvertGoogleToAnthropicRequestComplex(t *testing.T) {
	t.Run("multi-turn conversation with tool use and results", func(t *testing.T) {
		contents := []*genai.Content{
			{
				Role: "user",
				Parts: []*genai.Part{
					genai.NewPartFromText("Search for recent news about AI"),
				},
			},
			{
				Role: "model",
				Parts: []*genai.Part{
					{
						FunctionCall: &genai.FunctionCall{
							ID:   "toolu_123",
							Name: "search",
							Args: map[string]interface{}{"query": "AI news", "limit": 5},
						},
					},
				},
			},
			{
				Role: "user",
				Parts: []*genai.Part{
					{
						FunctionResponse: &genai.FunctionResponse{
							Name: "toolu_123",
							Response: map[string]interface{}{
								"results": []interface{}{
									"Article 1", "Article 2",
								},
							},
						},
					},
				},
			},
		}

		params := ConvertGoogleToAnthropicRequest("gemini-pro", contents, &genai.GenerateContentConfig{})

		// Should have 3 messages:
		// 1. user message (search query)
		// 2. assistant message (tool_use)
		// 3. user message (tool_result)
		assert.Len(t, params.Messages, 3)

		// First message should be user with search query
		assert.Equal(t, "user", msgparam.Role(params.Messages[0]))
		assert.Len(t, msgparam.Content(params.Messages[0]), 1)
		assert.NotNil(t, msgparam.Content(params.Messages[0])[0].OfText)

		// Second message should be assistant with tool_use
		assert.Equal(t, "assistant", msgparam.Role(params.Messages[1]))
		assert.Len(t, msgparam.Content(params.Messages[1]), 1)
		assert.NotNil(t, msgparam.Content(params.Messages[1])[0].OfToolUse)

		// Third message should be user with tool_result
		assert.Equal(t, "user", msgparam.Role(params.Messages[2]))
		assert.Len(t, msgparam.Content(params.Messages[2]), 1)
		assert.NotNil(t, msgparam.Content(params.Messages[2])[0].OfToolResult)
	})

	t.Run("complex system instruction with multiple parts", func(t *testing.T) {
		contents := []*genai.Content{
			{
				Role: "system",
				Parts: []*genai.Part{
					genai.NewPartFromText("You are an AI assistant.\n"),
					genai.NewPartFromText("Be helpful and accurate."),
				},
			},
		}

		params := ConvertGoogleToAnthropicRequest("gemini-pro", contents, &genai.GenerateContentConfig{})

		// System blocks should be concatenated
		require.Len(t, params.System, 1)
		assert.Contains(t, params.System[0].Text, "AI assistant")
		assert.Contains(t, params.System[0].Text, "helpful and accurate")
	})

	t.Run("assistant message with text and function call", func(t *testing.T) {
		contents := []*genai.Content{
			{
				Role: "model",
				Parts: []*genai.Part{
					genai.NewPartFromText("I'll search for that information."),
					{
						FunctionCall: &genai.FunctionCall{
							ID:   "toolu_456",
							Name: "search",
							Args: map[string]interface{}{"q": "test"},
						},
					},
				},
			},
		}

		params := ConvertGoogleToAnthropicRequest("gemini-pro", contents, &genai.GenerateContentConfig{})

		assert.Len(t, params.Messages, 1)
		assert.Len(t, msgparam.Content(params.Messages[0]), 2) // text + tool_use
		assert.NotNil(t, msgparam.Content(params.Messages[0])[0].OfText)
		assert.NotNil(t, msgparam.Content(params.Messages[0])[1].OfToolUse)
	})

	t.Run("tool result with complex JSON response", func(t *testing.T) {
		contents := []*genai.Content{
			{
				Role: "user",
				Parts: []*genai.Part{
					{
						FunctionResponse: &genai.FunctionResponse{
							Name: "toolu_789",
							Response: map[string]interface{}{
								"status": "success",
								"data": map[string]interface{}{
									"items": []interface{}{"a", "b", "c"},
									"count": 3,
								},
							},
						},
					},
				},
			},
		}

		params := ConvertGoogleToAnthropicRequest("gemini-pro", contents, &genai.GenerateContentConfig{})

		assert.Len(t, params.Messages, 1)
		assert.Equal(t, "user", msgparam.Role(params.Messages[0]))
		assert.Len(t, msgparam.Content(params.Messages[0]), 1)
		assert.NotNil(t, msgparam.Content(params.Messages[0])[0].OfToolResult)
		assert.Equal(t, "toolu_789", msgparam.Content(params.Messages[0])[0].OfToolResult.ToolUseID)

		// Verify the content is properly JSON-encoded
		resultContent := msgparam.Content(params.Messages[0])[0].OfToolResult.Content
		require.Len(t, resultContent, 1)
		var resultData map[string]interface{}
		err := json.Unmarshal([]byte(resultContent[0].OfText.Text), &resultData)
		require.NoError(t, err)
		assert.Equal(t, "success", resultData["status"])
	})
}

// TestConvertGoogleToolsToAnthropicComplex tests complex tool conversions to Anthropic format
func TestConvertGoogleToolsToAnthropicComplex(t *testing.T) {
	t.Run("complex nested schema with anyOf", func(t *testing.T) {
		funcs := []*genai.FunctionDeclaration{
			{
				Name:        "flexible_search",
				Description: "Search with flexible parameters",
				Parameters: &genai.Schema{
					Type: genai.TypeObject,
					Properties: map[string]*genai.Schema{
						"query": {
							Type:        genai.TypeString,
							Description: "Search query",
						},
						"filters": {
							Type: genai.TypeObject,
							Properties: map[string]*genai.Schema{
								"category": {Type: genai.TypeString},
								"date":     {Type: genai.TypeString},
							},
						},
					},
				},
			},
		}

		tools := ConvertGoogleToolsToAnthropic(funcs)

		require.Len(t, tools, 1)
		tool := tools[0].OfTool
		require.NotNil(t, tool)

		assert.Equal(t, "flexible_search", tool.Name)
		assert.Equal(t, "Search with flexible parameters", tool.Description.Value)

		// Verify input schema
		require.NotNil(t, tool.InputSchema.Properties)
		assert.Contains(t, tool.InputSchema.Properties, "query")
		assert.Contains(t, tool.InputSchema.Properties, "filters")
	})
}

// TestConvertGoogleToAnthropicRequest tests converting Google request to Anthropic format
func TestConvertGoogleToAnthropicRequest(t *testing.T) {
	t.Run("simple user content", func(t *testing.T) {
		contents := []*genai.Content{
			{
				Role: "user",
				Parts: []*genai.Part{
					genai.NewPartFromText("Hello, world!"),
				},
			},
		}

		params := ConvertGoogleToAnthropicRequest("gemini-pro", contents, &genai.GenerateContentConfig{})

		if string(params.Model) != "gemini-pro" {
			t.Errorf("expected model 'gemini-pro', got '%s'", params.Model)
		}
		if len(params.Messages) != 1 {
			t.Errorf("expected 1 message, got %d", len(params.Messages))
		}
	})

	t.Run("with system instruction", func(t *testing.T) {
		contents := []*genai.Content{
			{
				Role: "system",
				Parts: []*genai.Part{
					genai.NewPartFromText("You are helpful"),
				},
			},
		}

		params := ConvertGoogleToAnthropicRequest("gemini-pro", contents, &genai.GenerateContentConfig{})

		if len(params.System) != 1 {
			t.Errorf("expected 1 system block, got %d", len(params.System))
		}
	})

	t.Run("with function call", func(t *testing.T) {
		contents := []*genai.Content{
			{
				Role: "model",
				Parts: []*genai.Part{
					{
						FunctionCall: &genai.FunctionCall{
							ID:   "call_123",
							Name: "get_weather",
							Args: map[string]interface{}{"loc": "NYC"},
						},
					},
				},
			},
		}

		params := ConvertGoogleToAnthropicRequest("gemini-pro", contents, &genai.GenerateContentConfig{})

		if len(params.Messages) != 1 {
			t.Errorf("expected 1 message, got %d", len(params.Messages))
		}
	})
}
