package request

import (
	"testing"

	"github.com/openai/openai-go/v4"
	"github.com/openai/openai-go/v4/packages/param"
	"github.com/openai/openai-go/v4/shared"
)

// TestConvertOpenAIToGoogleRequest tests converting OpenAI request to Google format
func TestConvertOpenAIToGoogleRequest(t *testing.T) {
	t.Run("simple user message", func(t *testing.T) {
		req := &openai.ChatCompletionNewParams{
			Model: openai.ChatModel("gpt-4"),
			Messages: []openai.ChatCompletionMessageParamUnion{
				openai.UserMessage("Hello, world!"),
			},
		}

		model, contents, config := ConvertOpenAIToGoogleRequest(req, 4096)

		if model != "gpt-4" {
			t.Errorf("expected model 'gpt-4', got '%s'", model)
		}
		if len(contents) != 1 {
			t.Errorf("expected 1 content, got %d", len(contents))
		}
		if contents[0].Role != "user" {
			t.Errorf("expected role 'user', got '%s'", contents[0].Role)
		}
		if len(contents[0].Parts) != 1 {
			t.Errorf("expected 1 part, got %d", len(contents[0].Parts))
		}
		if contents[0].Parts[0].Text != "Hello, world!" {
			t.Errorf("expected text 'Hello, world!', got '%s'", contents[0].Parts[0].Text)
		}
		if config.MaxOutputTokens != 4096 {
			t.Errorf("expected MaxOutputTokens 4096, got %d", config.MaxOutputTokens)
		}
	})

	t.Run("with system message", func(t *testing.T) {
		req := &openai.ChatCompletionNewParams{
			Model: openai.ChatModel("gpt-4"),
			Messages: []openai.ChatCompletionMessageParamUnion{
				openai.SystemMessage("You are a helpful assistant"),
				openai.UserMessage("Hello"),
			},
		}

		_, _, config := ConvertOpenAIToGoogleRequest(req, 4096)

		if config.SystemInstruction == nil {
			t.Error("expected system instruction")
		} else if config.SystemInstruction.Parts[0].Text != "You are a helpful assistant\n" {
			t.Errorf("unexpected system instruction: %q", config.SystemInstruction.Parts[0].Text)
		}
	})

	t.Run("with tool calls", func(t *testing.T) {
		req := &openai.ChatCompletionNewParams{
			Model: openai.ChatModel("gpt-4"),
			Messages: []openai.ChatCompletionMessageParamUnion{
				openai.UserMessage("Get weather"),
				openai.AssistantMessage("I'll check the weather"),
			},
		}

		_, contents, _ := ConvertOpenAIToGoogleRequest(req, 4096)

		if len(contents) != 2 {
			t.Errorf("expected 2 contents, got %d", len(contents))
		}
		if contents[1].Role != "model" {
			t.Errorf("expected role 'model', got '%s'", contents[1].Role)
		}
	})

	t.Run("with tools", func(t *testing.T) {
		tool := openai.ChatCompletionFunctionTool(shared.FunctionDefinitionParam{
			Name:        "get_weather",
			Description: param.Opt[string]{Value: "Get weather"},
			Parameters: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"location": map[string]interface{}{
						"type": "string",
					},
				},
			},
		})

		req := &openai.ChatCompletionNewParams{
			Model: openai.ChatModel("gpt-4"),
			Messages: []openai.ChatCompletionMessageParamUnion{
				openai.UserMessage("Get weather"),
			},
			Tools: []openai.ChatCompletionToolUnionParam{tool},
		}

		_, _, config := ConvertOpenAIToGoogleRequest(req, 4096)

		if config.Tools == nil {
			t.Error("expected tools")
		} else if len(config.Tools) == 0 {
			t.Error("expected tools to have function declarations")
		}
	})

	t.Run("with temperature", func(t *testing.T) {
		temp := float64(0.7)
		req := &openai.ChatCompletionNewParams{
			Model:       openai.ChatModel("gpt-4"),
			Messages:    []openai.ChatCompletionMessageParamUnion{openai.UserMessage("Hello")},
			Temperature: openai.Opt(temp),
		}

		_, _, config := ConvertOpenAIToGoogleRequest(req, 4096)

		if config.Temperature == nil {
			t.Error("expected temperature to be set")
		} else if *config.Temperature != float32(0.7) {
			t.Errorf("expected temperature 0.7, got %f", *config.Temperature)
		}
	})
}

// TestConvertOpenAIToGoogleRequest_ExplicitZeroSampling guards the
// "explicit 0 vs unset" rule on the Chat → Google conversion.
func TestConvertOpenAIToGoogleRequest_ExplicitZeroSampling(t *testing.T) {
	t.Run("explicit zeros are preserved", func(t *testing.T) {
		req := &openai.ChatCompletionNewParams{
			Model:       openai.ChatModel("gpt-4"),
			Messages:    []openai.ChatCompletionMessageParamUnion{openai.UserMessage("hi")},
			Temperature: param.NewOpt(0.0),
			TopP:        param.NewOpt(0.0),
		}

		_, _, config := ConvertOpenAIToGoogleRequest(req, 4096)

		if config.Temperature == nil || *config.Temperature != 0 {
			t.Fatalf("explicit temperature 0 must be kept, got %v", config.Temperature)
		}
		if config.TopP == nil || *config.TopP != 0 {
			t.Fatalf("explicit top_p 0 must be kept, got %v", config.TopP)
		}
	})

	t.Run("omitted fields stay nil", func(t *testing.T) {
		req := &openai.ChatCompletionNewParams{
			Model:    openai.ChatModel("gpt-4"),
			Messages: []openai.ChatCompletionMessageParamUnion{openai.UserMessage("hi")},
		}

		_, _, config := ConvertOpenAIToGoogleRequest(req, 4096)

		if config.Temperature != nil {
			t.Fatalf("unset temperature must stay nil, got %v", *config.Temperature)
		}
		if config.TopP != nil {
			t.Fatalf("unset top_p must stay nil, got %v", *config.TopP)
		}
	})
}

func TestOpenAIToGoogleMaxCompletionTokens(t *testing.T) {
	req := &openai.ChatCompletionNewParams{MaxTokens: openai.Int(100), MaxCompletionTokens: openai.Int(50)}
	_, _, config := ConvertOpenAIToGoogleRequest(req, 4096)
	if config.MaxOutputTokens != 50 {
		t.Fatalf("max output tokens = %d, want 50", config.MaxOutputTokens)
	}
}
