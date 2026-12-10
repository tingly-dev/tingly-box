package request

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"google.golang.org/genai"
)

// TestConvertGooglePartsToString tests converting Google parts to string
func TestConvertGooglePartsToString(t *testing.T) {
	t.Run("single text part", func(t *testing.T) {
		parts := []*genai.Part{
			genai.NewPartFromText("Hello"),
		}
		result := ConvertGooglePartsToString(parts)
		if result != "Hello" {
			t.Errorf("expected 'Hello', got '%s'", result)
		}
	})

	t.Run("multiple text parts", func(t *testing.T) {
		parts := []*genai.Part{
			genai.NewPartFromText("Hello, "),
			genai.NewPartFromText("world!"),
		}
		result := ConvertGooglePartsToString(parts)
		if result != "Hello, world!" {
			t.Errorf("expected 'Hello, world!', got '%s'", result)
		}
	})

	t.Run("empty parts", func(t *testing.T) {
		parts := []*genai.Part{}
		result := ConvertGooglePartsToString(parts)
		if result != "" {
			t.Errorf("expected empty string, got '%s'", result)
		}
	})

	t.Run("parts with non-text content", func(t *testing.T) {
		parts := []*genai.Part{
			genai.NewPartFromText("Text"),
			{FunctionCall: &genai.FunctionCall{Name: "test"}},
			genai.NewPartFromText(" more"),
		}
		result := ConvertGooglePartsToString(parts)
		if result != "Text more" {
			t.Errorf("expected 'Text more', got '%s'", result)
		}
	})
}

// TestConvertGoogleToolChoice tests tool choice conversion
func TestConvertGoogleToolChoice(t *testing.T) {
	t.Run("auto mode", func(t *testing.T) {
		config := &genai.FunctionCallingConfig{
			Mode: genai.FunctionCallingConfigModeAuto,
		}

		openaiChoice := ConvertGoogleToolChoiceToOpenAI(config)
		anthropicChoice := ConvertGoogleToolChoiceToAnthropic(config)

		// Both should map to auto
		assert.Equal(t, "auto", openaiChoice.OfAuto.Value)
		assert.NotNil(t, anthropicChoice.OfAuto)
	})

	t.Run("any mode with specific function", func(t *testing.T) {
		config := &genai.FunctionCallingConfig{
			Mode:                 genai.FunctionCallingConfigModeAny,
			AllowedFunctionNames: []string{"get_weather"},
		}

		openaiChoice := ConvertGoogleToolChoiceToOpenAI(config)
		anthropicChoice := ConvertGoogleToolChoiceToAnthropic(config)

		// OpenAI should have specific tool
		assert.NotNil(t, openaiChoice.OfFunctionToolChoice)
		assert.Equal(t, "get_weather", openaiChoice.OfFunctionToolChoice.Function.Name)

		// Anthropic should have specific tool
		assert.Equal(t, "get_weather", anthropicChoice.OfTool.Name)
	})

	t.Run("none mode", func(t *testing.T) {
		config := &genai.FunctionCallingConfig{
			Mode: genai.FunctionCallingConfigModeNone,
		}

		openaiChoice := ConvertGoogleToolChoiceToOpenAI(config)
		anthropicChoice := ConvertGoogleToolChoiceToAnthropic(config)

		// Both should map to auto (since there's no direct "none" in their tool choice)
		assert.Equal(t, "auto", openaiChoice.OfAuto.Value)
		assert.NotNil(t, anthropicChoice.OfAuto)
	})
}

// TestConvertGooglePartsToStringComplex tests parts to string conversion with complex scenarios
func TestConvertGooglePartsToStringComplex(t *testing.T) {
	t.Run("mixed content with function calls", func(t *testing.T) {
		parts := []*genai.Part{
			genai.NewPartFromText("Let me check the weather"),
			{FunctionCall: &genai.FunctionCall{Name: "get_weather"}},
			genai.NewPartFromText(" for you."),
		}

		result := ConvertGooglePartsToString(parts)
		assert.Equal(t, "Let me check the weather for you.", result)
	})

	t.Run("only function calls", func(t *testing.T) {
		parts := []*genai.Part{
			{FunctionCall: &genai.FunctionCall{Name: "func1"}},
			{FunctionCall: &genai.FunctionCall{Name: "func2"}},
		}

		result := ConvertGooglePartsToString(parts)
		assert.Equal(t, "", result)
	})
}
