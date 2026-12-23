package nonstream

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"google.golang.org/genai"
)

// TestGoogleFinishReasonMapping tests finish reason mapping functions
func TestGoogleFinishReasonMapping(t *testing.T) {
	t.Run("MapGoogleFinishReasonToOpenAI", func(t *testing.T) {
		tests := []struct {
			input    genai.FinishReason
			expected string
		}{
			{genai.FinishReasonStop, "stop"},
			{genai.FinishReasonMaxTokens, "length"},
			{genai.FinishReasonSafety, "content_filter"},
			{genai.FinishReasonRecitation, "stop"},
			{genai.FinishReasonLanguage, "stop"},
			{genai.FinishReasonOther, "stop"},
		}

		for _, tt := range tests {
			t.Run(string(tt.input), func(t *testing.T) {
				result := MapGoogleFinishReasonToOpenAI(tt.input)
				assert.Equal(t, tt.expected, result)
			})
		}
	})

	t.Run("MapGoogleFinishReasonToAnthropic", func(t *testing.T) {
		tests := []struct {
			input    genai.FinishReason
			expected string
		}{
			{genai.FinishReasonStop, "end_turn"},
			{genai.FinishReasonMaxTokens, "max_tokens"},
			{genai.FinishReasonSafety, "content_filter"},
			{genai.FinishReasonRecitation, "end_turn"},
			{genai.FinishReasonOther, "end_turn"},
		}

		for _, tt := range tests {
			t.Run(string(tt.input), func(t *testing.T) {
				result := MapGoogleFinishReasonToAnthropic(tt.input)
				assert.Equal(t, tt.expected, result)
			})
		}
	})

	t.Run("MapGoogleFinishReasonToAnthropicBeta", func(t *testing.T) {
		tests := []struct {
			input    genai.FinishReason
			expected string
		}{
			{genai.FinishReasonStop, "end_turn"},
			{genai.FinishReasonMaxTokens, "max_tokens"},
			{genai.FinishReasonSafety, "refusal"},
			{genai.FinishReasonOther, "end_turn"},
		}

		for _, tt := range tests {
			t.Run(string(tt.input), func(t *testing.T) {
				result := MapGoogleFinishReasonToAnthropicBeta(tt.input)
				assert.Equal(t, tt.expected, string(result))
			})
		}
	})
}
