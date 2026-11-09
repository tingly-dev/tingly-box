package servertransform

import (
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/internal/protocol/msgparam"
	protocoltransform "github.com/tingly-dev/tingly-box/internal/protocol/transform"
)

// applyThinkingCompact runs the transform through its real entry point.
func applyThinkingCompact(t *testing.T, keepLastNRounds int, req any) {
	t.Helper()
	transformer := NewThinkingCompactTransform(keepLastNRounds)
	var ctx *protocoltransform.TransformContext
	switch r := req.(type) {
	case *anthropic.MessageNewParams:
		ctx = protocoltransform.NewTransformContext(r)
	case *anthropic.BetaMessageNewParams:
		ctx = protocoltransform.NewTransformContext(r)
	default:
		t.Fatalf("unsupported request type %T", req)
	}
	require.NoError(t, transformer.Apply(ctx))
}

func TestRemoveV1ThinkingBlocks_TextOnly(t *testing.T) {
	content := []anthropic.ContentBlockParamUnion{
		anthropic.NewTextBlock("Hello"),
		anthropic.NewTextBlock("World"),
	}

	result, _ := removeV1ThinkingBlocks(content, 0)

	assert.Len(t, result, 2)
	assert.Equal(t, "Hello", result[0].OfText.Text)
	assert.Equal(t, "World", result[1].OfText.Text)
}

func TestRemoveV1ThinkingBlocks_WithThinking(t *testing.T) {
	content := []anthropic.ContentBlockParamUnion{
		anthropic.NewTextBlock("Before thinking"),
		anthropic.NewThinkingBlock("sig123", "Thinking content"),
		anthropic.NewTextBlock("After thinking"),
		anthropic.NewRedactedThinkingBlock("Redacted data"),
		anthropic.NewTextBlock("Final text"),
	}

	result, count := removeV1ThinkingBlocks(content, 0)

	assert.Equal(t, 2, count)
	assert.Len(t, result, 3)
	assert.Equal(t, "Before thinking", result[0].OfText.Text)
	assert.Equal(t, "After thinking", result[1].OfText.Text)
	assert.Equal(t, "Final text", result[2].OfText.Text)
}

func TestRemoveV1ThinkingBlocks_ToolUseWithThinking(t *testing.T) {
	content := []anthropic.ContentBlockParamUnion{
		anthropic.NewTextBlock("I'll use a tool"),
		anthropic.NewThinkingBlock("sig456", "Tool reasoning"),
		anthropic.NewToolUseBlock("tool-789", map[string]any{}, "search"),
	}

	result, _ := removeV1ThinkingBlocks(content, 0)

	assert.Len(t, result, 2)
	assert.Equal(t, "I'll use a tool", result[0].OfText.Text)
	assert.Equal(t, "search", result[1].OfToolUse.Name)
}

func TestRemoveBetaThinkingBlocks_WithThinking(t *testing.T) {
	content := []anthropic.BetaContentBlockParamUnion{
		anthropic.NewBetaTextBlock("Before thinking"),
		anthropic.NewBetaThinkingBlock("sig123", "Thinking content"),
		anthropic.NewBetaTextBlock("After thinking"),
		anthropic.NewBetaRedactedThinkingBlock("Redacted data"),
		anthropic.NewBetaTextBlock("Final text"),
	}

	result, count := removeBetaThinkingBlocks(content, 0)

	assert.Equal(t, 2, count)
	assert.Len(t, result, 3)
	assert.Equal(t, "Before thinking", result[0].OfText.Text)
	assert.Equal(t, "After thinking", result[1].OfText.Text)
	assert.Equal(t, "Final text", result[2].OfText.Text)
}

func TestThinkingCompact_Name(t *testing.T) {
	assert.Equal(t, "compact_thinking", NewThinkingCompactTransform(1).Name())
}

func TestThinkingCompactV1_RemovesThinkingFromPastRounds(t *testing.T) {
	req := &anthropic.MessageNewParams{
		Model:     anthropic.Model("claude-3-5-sonnet-20241022"),
		MaxTokens: 1024,
		Messages: []anthropic.MessageParam{
			// First round - should have thinking removed
			anthropic.NewUserMessage(anthropic.NewTextBlock("First question")),
			anthropic.NewAssistantMessage(
				anthropic.NewThinkingBlock("sig1", "Old thinking"),
				anthropic.NewTextBlock("Old response"),
			),
			// Second round - current, should keep thinking
			anthropic.NewUserMessage(anthropic.NewTextBlock("New question")),
			anthropic.NewAssistantMessage(
				anthropic.NewThinkingBlock("sig2", "Current thinking"),
				anthropic.NewTextBlock("Current response"),
			),
		},
	}

	applyThinkingCompact(t, 1, req)
	require.Len(t, req.Messages, 4)

	// First round assistant message - thinking removed (index 1)
	assert.Len(t, msgparam.Content(req.Messages[1]), 1)
	assert.Equal(t, "Old response", msgparam.Content(req.Messages[1])[0].OfText.Text)

	// Second round assistant message - thinking preserved (index 3, last message)
	assert.Len(t, msgparam.Content(req.Messages[3]), 2)
	assert.Equal(t, "Current thinking", msgparam.Content(req.Messages[3])[0].OfThinking.Thinking)
	assert.Equal(t, "Current response", msgparam.Content(req.Messages[3])[1].OfText.Text)
}

func TestThinkingCompactV1_EmptyMessages(t *testing.T) {
	req := &anthropic.MessageNewParams{
		Model:     anthropic.Model("claude-3-5-sonnet-20241022"),
		MaxTokens: 1024,
		Messages:  []anthropic.MessageParam{},
	}

	applyThinkingCompact(t, 1, req)
	assert.Empty(t, req.Messages)
}

func TestThinkingCompactV1_NilMessages(t *testing.T) {
	req := &anthropic.MessageNewParams{
		Model:     anthropic.Model("claude-3-5-sonnet-20241022"),
		MaxTokens: 1024,
		Messages:  nil,
	}

	applyThinkingCompact(t, 1, req)
	assert.Nil(t, req.Messages)
}

func TestThinkingCompactV1_WithToolUse(t *testing.T) {
	req := &anthropic.MessageNewParams{
		Model:     anthropic.Model("claude-3-5-sonnet-20241022"),
		MaxTokens: 1024,
		Messages: []anthropic.MessageParam{
			// First round - should have thinking removed
			anthropic.NewUserMessage(anthropic.NewTextBlock("First question")),
			anthropic.NewAssistantMessage(
				anthropic.NewThinkingBlock("sig1", "Old thinking"),
				anthropic.NewToolUseBlock("tool-1", map[string]any{"query": "test"}, "search"),
			),
			anthropic.NewUserMessage(
				anthropic.NewToolResultBlock("tool-1", "Search result", false),
			),
			// Current round - keep thinking
			anthropic.NewUserMessage(anthropic.NewTextBlock("New question")),
			anthropic.NewAssistantMessage(
				anthropic.NewThinkingBlock("sig2", "Current thinking"),
				anthropic.NewTextBlock("Current response"),
			),
		},
	}

	applyThinkingCompact(t, 1, req)
	require.Len(t, req.Messages, 5)

	// First round assistant message - thinking removed (index 1)
	assert.Len(t, msgparam.Content(req.Messages[1]), 1)
	assert.Equal(t, "search", msgparam.Content(req.Messages[1])[0].OfToolUse.Name)

	// Last assistant message - thinking preserved
	assert.Len(t, msgparam.Content(req.Messages[4]), 2)
	assert.Equal(t, "Current thinking", msgparam.Content(req.Messages[4])[0].OfThinking.Thinking)
}

func TestThinkingCompactBeta_RemovesThinkingFromPastRounds(t *testing.T) {
	req := &anthropic.BetaMessageNewParams{
		Model:     anthropic.Model("claude-3-5-sonnet-20241022"),
		MaxTokens: 1024,
		Messages: []anthropic.BetaMessageParam{
			// First round - should have thinking removed
			msgparam.NewBeta("user", []anthropic.BetaContentBlockParamUnion{anthropic.NewBetaTextBlock("First question")}),
			msgparam.NewBeta("assistant", []anthropic.BetaContentBlockParamUnion{
				anthropic.NewBetaThinkingBlock("sig1", "Old thinking"),
				anthropic.NewBetaTextBlock("Old response"),
			}),
			// Second round - current, should keep thinking
			msgparam.NewBeta("user", []anthropic.BetaContentBlockParamUnion{anthropic.NewBetaTextBlock("New question")}),
			msgparam.NewBeta("assistant", []anthropic.BetaContentBlockParamUnion{
				anthropic.NewBetaThinkingBlock("sig2", "Current thinking"),
				anthropic.NewBetaTextBlock("Current response"),
			}),
		},
	}

	applyThinkingCompact(t, 1, req)
	require.Len(t, req.Messages, 4)

	// First round assistant message - thinking removed (index 1)
	assert.Len(t, msgparam.BetaContent(req.Messages[1]), 1)
	assert.Equal(t, "Old response", msgparam.BetaContent(req.Messages[1])[0].OfText.Text)

	// Second round assistant message - thinking preserved (index 3, last message)
	assert.Len(t, msgparam.BetaContent(req.Messages[3]), 2)
	assert.Equal(t, "Current thinking", msgparam.BetaContent(req.Messages[3])[0].OfThinking.Thinking)
	assert.Equal(t, "Current response", msgparam.BetaContent(req.Messages[3])[1].OfText.Text)
}

func TestThinkingCompactBeta_WithToolUse(t *testing.T) {
	req := &anthropic.BetaMessageNewParams{
		Model:     anthropic.Model("claude-3-5-sonnet-20241022"),
		MaxTokens: 1024,
		Messages: []anthropic.BetaMessageParam{
			// First round - should have thinking removed
			msgparam.NewBeta("user", []anthropic.BetaContentBlockParamUnion{anthropic.NewBetaTextBlock("First question")}),
			msgparam.NewBeta("assistant", []anthropic.BetaContentBlockParamUnion{
				anthropic.NewBetaThinkingBlock("sig1", "Old thinking"),
				anthropic.NewBetaToolUseBlock("tool-1", map[string]any{"query": "test"}, "search"),
			}),
			msgparam.NewBeta("user", []anthropic.BetaContentBlockParamUnion{anthropic.NewBetaToolResultBlock("tool-1", "result", false)}),
			// Current round - keep thinking
			msgparam.NewBeta("user", []anthropic.BetaContentBlockParamUnion{anthropic.NewBetaTextBlock("New question")}),
			msgparam.NewBeta("assistant", []anthropic.BetaContentBlockParamUnion{
				anthropic.NewBetaThinkingBlock("sig2", "Current thinking"),
				anthropic.NewBetaTextBlock("Current response"),
			}),
		},
	}

	applyThinkingCompact(t, 1, req)
	require.Len(t, req.Messages, 5)

	// First round assistant message - thinking removed (index 1)
	assert.Len(t, msgparam.BetaContent(req.Messages[1]), 1)
	assert.Equal(t, "search", msgparam.BetaContent(req.Messages[1])[0].OfToolUse.Name)

	// Last assistant message - thinking preserved
	assert.Len(t, msgparam.BetaContent(req.Messages[4]), 2)
	assert.Equal(t, "Current thinking", msgparam.BetaContent(req.Messages[4])[0].OfThinking.Thinking)
}

func TestThinkingCompactV1_SingleRound(t *testing.T) {
	req := &anthropic.MessageNewParams{
		Model:     anthropic.Model("claude-3-5-sonnet-20241022"),
		MaxTokens: 1024,
		Messages: []anthropic.MessageParam{
			anthropic.NewUserMessage(anthropic.NewTextBlock("Question")),
			anthropic.NewAssistantMessage(
				anthropic.NewThinkingBlock("sig1", "Thinking"),
				anthropic.NewTextBlock("Response"),
			),
		},
	}

	applyThinkingCompact(t, 1, req)
	require.Len(t, req.Messages, 2)

	// Only round is current, so thinking should be preserved
	assert.Len(t, msgparam.Content(req.Messages[1]), 2)
	assert.Equal(t, "Thinking", msgparam.Content(req.Messages[1])[0].OfThinking.Thinking)
}

// TestThinkingCompactV1_ComplexToolUseFlow tests the complete flow with tool results
func TestThinkingCompactV1_ComplexToolUseFlow(t *testing.T) {
	req := &anthropic.MessageNewParams{
		Model:     anthropic.Model("claude-3-5-sonnet-20241022"),
		MaxTokens: 1024,
		Messages: []anthropic.MessageParam{
			// Round 1
			anthropic.NewUserMessage(anthropic.NewTextBlock("Search for something")),
			anthropic.NewAssistantMessage(
				anthropic.NewThinkingBlock("sig1", "Old thinking 1"),
				anthropic.NewToolUseBlock("tool-1", map[string]any{"query": "test"}, "search"),
			),
			anthropic.NewUserMessage(
				anthropic.NewToolResultBlock("tool-1", "result", false),
			),
			anthropic.NewAssistantMessage(
				anthropic.NewThinkingBlock("sig2", "Old thinking 2"),
				anthropic.NewTextBlock("Round 1 complete"),
			),
			// Round 2 (current)
			anthropic.NewUserMessage(anthropic.NewTextBlock("New question")),
			anthropic.NewAssistantMessage(
				anthropic.NewThinkingBlock("sig3", "Current thinking"),
				anthropic.NewTextBlock("Current response"),
			),
		},
	}

	applyThinkingCompact(t, 1, req)
	require.Len(t, req.Messages, 6)

	// Round 1 assistant messages should have thinking removed
	// Index 1: first assistant
	assert.Len(t, msgparam.Content(req.Messages[1]), 1)
	assert.Equal(t, "search", msgparam.Content(req.Messages[1])[0].OfToolUse.Name)

	// Index 3: second assistant
	assert.Len(t, msgparam.Content(req.Messages[3]), 1)
	assert.Equal(t, "Round 1 complete", msgparam.Content(req.Messages[3])[0].OfText.Text)

	// Round 2 assistant (current) should keep thinking
	// Index 5: current assistant
	assert.Len(t, msgparam.Content(req.Messages[5]), 2)
	assert.Equal(t, "Current thinking", msgparam.Content(req.Messages[5])[0].OfThinking.Thinking)
	assert.Equal(t, "Current response", msgparam.Content(req.Messages[5])[1].OfText.Text)
}

// TestThinkingCompactV1_KeepLastNRounds verifies that k=2 preserves the last 2 rounds' thinking
func TestThinkingCompactV1_KeepLastNRounds(t *testing.T) {
	req := &anthropic.MessageNewParams{
		Model:     anthropic.Model("claude-3-5-sonnet-20241022"),
		MaxTokens: 1024,
		Messages: []anthropic.MessageParam{
			// Round 1 - oldest, should have thinking removed when k=2
			anthropic.NewUserMessage(anthropic.NewTextBlock("First question")),
			anthropic.NewAssistantMessage(
				anthropic.NewThinkingBlock("sig1", "Oldest thinking"),
				anthropic.NewTextBlock("Old response"),
			),
			// Round 2 - should keep thinking when k=2
			anthropic.NewUserMessage(anthropic.NewTextBlock("Second question")),
			anthropic.NewAssistantMessage(
				anthropic.NewThinkingBlock("sig2", "Recent thinking"),
				anthropic.NewTextBlock("Recent response"),
			),
			// Round 3 - current, should keep thinking
			anthropic.NewUserMessage(anthropic.NewTextBlock("New question")),
			anthropic.NewAssistantMessage(
				anthropic.NewThinkingBlock("sig3", "Current thinking"),
				anthropic.NewTextBlock("Current response"),
			),
		},
	}

	applyThinkingCompact(t, 2, req) // Keep last 2 rounds
	require.Len(t, req.Messages, 6)

	// Round 1 assistant (index 1) - thinking removed
	assert.Len(t, msgparam.Content(req.Messages[1]), 1)
	assert.Equal(t, "Old response", msgparam.Content(req.Messages[1])[0].OfText.Text)

	// Round 2 assistant (index 3) - thinking preserved
	assert.Len(t, msgparam.Content(req.Messages[3]), 2)
	assert.Equal(t, "Recent thinking", msgparam.Content(req.Messages[3])[0].OfThinking.Thinking)
	assert.Equal(t, "Recent response", msgparam.Content(req.Messages[3])[1].OfText.Text)

	// Round 3 assistant (index 5, current) - thinking preserved
	assert.Len(t, msgparam.Content(req.Messages[5]), 2)
	assert.Equal(t, "Current thinking", msgparam.Content(req.Messages[5])[0].OfThinking.Thinking)
	assert.Equal(t, "Current response", msgparam.Content(req.Messages[5])[1].OfText.Text)
}

// TestThinkingCompact_NonAnthropicPassthrough verifies unsupported request
// types pass through untouched.
func TestThinkingCompact_NonAnthropicPassthrough(t *testing.T) {
	transformer := NewThinkingCompactTransform(1)
	// A GoogleRequest is in the chain's request union but not handled by this
	// transform; Apply must be a no-op rather than an error.
	ctx := &protocoltransform.TransformContext{Request: struct{ any }{}}
	require.NoError(t, transformer.Apply(ctx))
}
