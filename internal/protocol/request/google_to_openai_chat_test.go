package request

import (
	"encoding/json"
	"testing"

	"github.com/openai/openai-go/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/genai"
)

// TestConvertGoogleToOpenAIRequestComplex tests complex Google to OpenAI request conversions
func TestConvertGoogleToOpenAIRequestComplex(t *testing.T) {
	t.Run("multi-turn conversation with tools", func(t *testing.T) {
		// Simulate a complete tool calling conversation
		contents := []*genai.Content{
			{
				Role: "user",
				Parts: []*genai.Part{
					genai.NewPartFromText("What's the weather in NYC and Tokyo?"),
				},
			},
			{
				Role: "model",
				Parts: []*genai.Part{
					{
						FunctionCall: &genai.FunctionCall{
							ID:   "call_1",
							Name: "get_weather",
							Args: map[string]interface{}{"location": "NYC"},
						},
					},
					{
						FunctionCall: &genai.FunctionCall{
							ID:   "call_2",
							Name: "get_weather",
							Args: map[string]interface{}{"location": "Tokyo"},
						},
					},
				},
			},
			{
				Role: "user",
				Parts: []*genai.Part{
					{
						FunctionResponse: &genai.FunctionResponse{
							Name: "call_1",
							Response: map[string]interface{}{
								"output": "Sunny, 22°C in NYC",
							},
						},
					},
					{
						FunctionResponse: &genai.FunctionResponse{
							Name: "call_2",
							Response: map[string]interface{}{
								"output": "Rainy, 18°C in Tokyo",
							},
						},
					},
				},
			},
		}

		temp := float32(0.7)
		topP := float32(0.9)
		config := &genai.GenerateContentConfig{
			Temperature:     &temp,
			TopP:            &topP,
			MaxOutputTokens: 1000,
		}

		openaiReq := ConvertGoogleToOpenAIRequest("gemini-pro", contents, config)

		// Verify basic request structure
		assert.Equal(t, openai.ChatModel("gemini-pro"), openaiReq.Model)
		assert.InDelta(t, 0.7, openaiReq.Temperature.Value, 0.01)
		assert.InDelta(t, 0.9, openaiReq.TopP.Value, 0.01)
		assert.Equal(t, int64(1000), openaiReq.MaxTokens.Value)

		// Should have 3 messages: user, assistant (with tool calls), user (with tool results)
		assert.Len(t, openaiReq.Messages, 3)

		// First message: user query
		userMsgBytes, _ := json.Marshal(openaiReq.Messages[0])
		var userMsg map[string]interface{}
		json.Unmarshal(userMsgBytes, &userMsg)
		assert.Equal(t, "user", userMsg["role"])
		assert.Contains(t, userMsg["content"], "What's the weather")

		// Second message: assistant with tool calls
		assistantMsgBytes, _ := json.Marshal(openaiReq.Messages[1])
		var assistantMsg map[string]interface{}
		json.Unmarshal(assistantMsgBytes, &assistantMsg)
		assert.Equal(t, "assistant", assistantMsg["role"])
		toolCalls, ok := assistantMsg["tool_calls"].([]interface{})
		require.True(t, ok)
		assert.Len(t, toolCalls, 2)

		// Third message: user with tool results
		toolResultMsgBytes, _ := json.Marshal(openaiReq.Messages[2])
		var toolResultMsg map[string]interface{}
		json.Unmarshal(toolResultMsgBytes, &toolResultMsg)
		assert.Equal(t, "tool", toolResultMsg["role"])
	})

	t.Run("system instruction with complex parts", func(t *testing.T) {
		contents := []*genai.Content{
			{
				Role: "system",
				Parts: []*genai.Part{
					genai.NewPartFromText("You are a helpful assistant.\n"),
					genai.NewPartFromText("Always be concise and accurate."),
				},
			},
			{
				Role: "user",
				Parts: []*genai.Part{
					genai.NewPartFromText("Hello"),
				},
			},
		}

		openaiReq := ConvertGoogleToOpenAIRequest("gemini-pro", contents, &genai.GenerateContentConfig{})

		// System message should be first
		systemMsgBytes, _ := json.Marshal(openaiReq.Messages[0])
		var systemMsg map[string]interface{}
		json.Unmarshal(systemMsgBytes, &systemMsg)
		assert.Equal(t, "system", systemMsg["role"])
		assert.Contains(t, systemMsg["content"], "helpful assistant")
		assert.Contains(t, systemMsg["content"], "concise and accurate")

		// User message should be second
		assert.Len(t, openaiReq.Messages, 2)
	})

	t.Run("function response with JSON output", func(t *testing.T) {
		contents := []*genai.Content{
			{
				Role: "user",
				Parts: []*genai.Part{
					{
						FunctionResponse: &genai.FunctionResponse{
							Name: "get_data",
							Response: map[string]interface{}{
								"output": `{"temperature": 22, "condition": "sunny"}`,
							},
						},
					},
				},
			},
		}

		openaiReq := ConvertGoogleToOpenAIRequest("gemini-pro", contents, &genai.GenerateContentConfig{})

		toolResultMsgBytes, _ := json.Marshal(openaiReq.Messages[0])
		var toolResultMsg map[string]interface{}
		json.Unmarshal(toolResultMsgBytes, &toolResultMsg)

		assert.Equal(t, "tool", toolResultMsg["role"])
		assert.Contains(t, toolResultMsg["content"], "temperature")
	})

	t.Run("function response with nested data", func(t *testing.T) {
		contents := []*genai.Content{
			{
				Role: "user",
				Parts: []*genai.Part{
					{
						FunctionResponse: &genai.FunctionResponse{
							Name: "get_data",
							Response: map[string]interface{}{
								"data": map[string]interface{}{
									"temperature": 22,
									"condition":   "sunny",
									"forecast": []interface{}{
										map[string]interface{}{"day": "tomorrow", "temp": 20},
									},
								},
							},
						},
					},
				},
			},
		}

		openaiReq := ConvertGoogleToOpenAIRequest("gemini-pro", contents, &genai.GenerateContentConfig{})

		toolResultMsgBytes, _ := json.Marshal(openaiReq.Messages[0])
		var toolResultMsg map[string]interface{}
		json.Unmarshal(toolResultMsgBytes, &toolResultMsg)

		// Should marshal nested response as JSON string
		contentStr, ok := toolResultMsg["content"].(string)
		require.True(t, ok)
		var contentData map[string]interface{}
		err := json.Unmarshal([]byte(contentStr), &contentData)
		require.NoError(t, err)
		assert.Contains(t, contentData, "data")
	})
}

// TestConvertGoogleToolsToOpenAIComplex tests complex tool conversions
func TestConvertGoogleToolsToOpenAIComplex(t *testing.T) {
	t.Run("multiple tools with complex schemas", func(t *testing.T) {
		funcs := []*genai.FunctionDeclaration{
			{
				Name:        "get_weather",
				Description: "Get weather information",
				Parameters: &genai.Schema{
					Type: genai.TypeObject,
					Properties: map[string]*genai.Schema{
						"location": {
							Type:        genai.TypeString,
							Description: "The location to get weather for",
						},
						"unit": {
							Type:        genai.TypeString,
							Description: "Temperature unit (celsius or fahrenheit)",
							Enum:        []string{"celsius", "fahrenheit"},
						},
					},
					Required: []string{"location"},
				},
			},
			{
				Name:        "calculate",
				Description: "Perform mathematical calculations",
				Parameters: &genai.Schema{
					Type: genai.TypeObject,
					Properties: map[string]*genai.Schema{
						"expression": {
							Type:        genai.TypeString,
							Description: "Mathematical expression to evaluate",
						},
					},
					Required: []string{"expression"},
				},
			},
		}

		tools := ConvertGoogleToolsToOpenAI(funcs)

		assert.Len(t, tools, 2)

		// Check first tool
		firstTool := tools[0].GetFunction()
		require.NotNil(t, firstTool)
		assert.Equal(t, "get_weather", firstTool.Name)
		assert.Equal(t, "Get weather information", firstTool.Description.Value)

		// Verify parameters are properly converted
		require.NotNil(t, firstTool.Parameters)
		paramsBytes, _ := json.Marshal(firstTool.Parameters)
		var params map[string]interface{}
		json.Unmarshal(paramsBytes, &params)
		assert.Equal(t, "object", params["type"])

		props, ok := params["properties"].(map[string]interface{})
		require.True(t, ok)
		assert.Contains(t, props, "location")
		assert.Contains(t, props, "unit")
	})

	t.Run("nested schema properties", func(t *testing.T) {
		funcs := []*genai.FunctionDeclaration{
			{
				Name:        "process_data",
				Description: "Process complex data structures",
				Parameters: &genai.Schema{
					Type: genai.TypeObject,
					Properties: map[string]*genai.Schema{
						"items": {
							Type: genai.TypeArray,
							Items: &genai.Schema{
								Type: genai.TypeObject,
								Properties: map[string]*genai.Schema{
									"id":    {Type: genai.TypeString},
									"value": {Type: genai.TypeNumber},
								},
							},
						},
					},
				},
			},
		}

		tools := ConvertGoogleToolsToOpenAI(funcs)

		require.Len(t, tools, 1)
		fn := tools[0].GetFunction()
		require.NotNil(t, fn)

		paramsBytes, _ := json.Marshal(fn.Parameters)
		var params map[string]interface{}
		json.Unmarshal(paramsBytes, &params)
		props, ok := params["properties"].(map[string]interface{})
		require.True(t, ok)

		items, ok := props["items"].(map[string]interface{})
		require.True(t, ok)
		assert.Equal(t, "array", items["type"])
		assert.Contains(t, items, "items")
	})
}

// TestConvertGoogleToOpenAIRequest tests converting Google request to OpenAI format
func TestConvertGoogleToOpenAIRequest(t *testing.T) {
	t.Run("simple user content", func(t *testing.T) {
		contents := []*genai.Content{
			{
				Role: "user",
				Parts: []*genai.Part{
					genai.NewPartFromText("Hello, world!"),
				},
			},
		}

		openaiReq := ConvertGoogleToOpenAIRequest("gemini-pro", contents, &genai.GenerateContentConfig{})

		if string(openaiReq.Model) != "gemini-pro" {
			t.Errorf("expected model 'gemini-pro', got '%s'", openaiReq.Model)
		}
		if len(openaiReq.Messages) != 1 {
			t.Errorf("expected 1 message, got %d", len(openaiReq.Messages))
		}
	})

	t.Run("with model role", func(t *testing.T) {
		contents := []*genai.Content{
			{
				Role: "model",
				Parts: []*genai.Part{
					genai.NewPartFromText("Hi there!"),
				},
			},
		}

		openaiReq := ConvertGoogleToOpenAIRequest("gemini-pro", contents, &genai.GenerateContentConfig{})

		if len(openaiReq.Messages) != 1 {
			t.Errorf("expected 1 message, got %d", len(openaiReq.Messages))
		}
	})

	t.Run("with temperature", func(t *testing.T) {
		temp := float32(0.7)
		config := &genai.GenerateContentConfig{
			Temperature: &temp,
		}

		openaiReq := ConvertGoogleToOpenAIRequest("gemini-pro", nil, config)

		if openaiReq.Temperature.Value < 0.69 || openaiReq.Temperature.Value > 0.71 {
			t.Errorf("expected temperature ~0.7, got %f", openaiReq.Temperature.Value)
		}
	})

	t.Run("with function calls", func(t *testing.T) {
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

		openaiReq := ConvertGoogleToOpenAIRequest("gemini-pro", contents, &genai.GenerateContentConfig{})

		if len(openaiReq.Messages) != 1 {
			t.Errorf("expected 1 message, got %d", len(openaiReq.Messages))
		}
	})
}
