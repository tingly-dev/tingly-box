package request

import (
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2"
)

// TestConvertAnthropicToGoogleRequest tests converting Anthropic request to Google format
func TestConvertAnthropicToGoogleRequest(t *testing.T) {
	t.Run("simple user message", func(t *testing.T) {
		req := &anthropic.MessageNewParams{
			Model:     anthropic.Model("claude-3"),
			MaxTokens: 4096,
			Messages: []anthropic.MessageParam{
				anthropic.NewUserMessage(anthropic.NewTextBlock("Hello, world!")),
			},
		}

		model, contents, _ := ConvertAnthropicToGoogleRequest(req, 4096)

		if model != "claude-3" {
			t.Errorf("expected model 'claude-3', got '%s'", model)
		}
		if len(contents) != 1 {
			t.Errorf("expected 1 content, got %d", len(contents))
		}
		if contents[0].Role != "user" {
			t.Errorf("expected role 'user', got '%s'", contents[0].Role)
		}
	})

	t.Run("with system instruction", func(t *testing.T) {
		req := &anthropic.MessageNewParams{
			Model:     anthropic.Model("claude-3"),
			MaxTokens: 4096,
			System: []anthropic.TextBlockParam{
				{Text: "You are helpful"},
			},
			Messages: []anthropic.MessageParam{
				anthropic.NewUserMessage(anthropic.NewTextBlock("Hello")),
			},
		}

		_, _, config := ConvertAnthropicToGoogleRequest(req, 4096)

		if config.SystemInstruction == nil {
			t.Error("expected system instruction")
		}
	})

	t.Run("with tool use", func(t *testing.T) {
		req := &anthropic.MessageNewParams{
			Model:     anthropic.Model("claude-3"),
			MaxTokens: 4096,
			Messages: []anthropic.MessageParam{
				anthropic.NewUserMessage(anthropic.NewTextBlock("Use tool")),
				anthropic.NewAssistantMessage(
					anthropic.NewToolUseBlock("call_123", map[string]interface{}{"loc": "NYC"}, "get_weather"),
				),
			},
		}

		_, contents, _ := ConvertAnthropicToGoogleRequest(req, 4096)

		if len(contents) != 2 {
			t.Errorf("expected 2 contents, got %d", len(contents))
		}
		if contents[1].Role != "model" {
			t.Errorf("expected role 'model', got '%s'", contents[1].Role)
		}
		if len(contents[1].Parts) != 1 {
			t.Errorf("expected 1 part, got %d", len(contents[1].Parts))
		}
		if contents[1].Parts[0].FunctionCall == nil {
			t.Error("expected function call")
		} else if contents[1].Parts[0].FunctionCall.Name != "get_weather" {
			t.Errorf("expected function name 'get_weather', got '%s'", contents[1].Parts[0].FunctionCall.Name)
		}
	})
}

func TestAnthropicGoogleSampling(t *testing.T) {
	v1 := &anthropic.MessageNewParams{Temperature: anthropic.Float(0), TopP: anthropic.Float(0.4)}
	_, _, cfg := ConvertAnthropicToGoogleRequest(v1, 4096)
	if cfg.Temperature == nil || *cfg.Temperature != 0 || cfg.TopP == nil || *cfg.TopP != float32(0.4) {
		t.Fatalf("sampling config: %#v", cfg)
	}
	beta := &anthropic.BetaMessageNewParams{Temperature: anthropic.Float(0), TopP: anthropic.Float(0.4)}
	_, _, cfg = ConvertAnthropicBetaToGoogleRequest(beta, 4096)
	if cfg.Temperature == nil || *cfg.Temperature != 0 || cfg.TopP == nil || *cfg.TopP != float32(0.4) {
		t.Fatalf("beta sampling config: %#v", cfg)
	}
}
