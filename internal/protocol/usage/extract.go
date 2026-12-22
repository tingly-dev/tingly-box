// Package usage centralizes token extraction and normalization logic for all
// supported provider protocols. Every handler calls into this package instead
// of re-implementing provider-specific rules inline.
//
// Normalization rules:
//   - OpenAI (Chat / Responses): prompt_tokens = total (cached + written +
//     uncached). Store inputTokens = total - cached so the frontend ratio
//     formula gives cache_read / (cache_read + uncached) = correct hit rate.
//     cache_write_tokens (gpt-5.6+) stays inside inputTokens because it is
//     billed at a premium rate, and is also reported as CacheWriteTokens.
//   - Anthropic: input_tokens = uncached only; cache_creation_input_tokens is
//     an additional write cost that belongs in the denominator.
//     Store inputTokens = input + creation so the formula covers total prompt cost.
//   - Google (Gemini): promptTokenCount = total (cached included), like OpenAI;
//     store inputTokens = prompt - cachedContent. thoughtsTokenCount sits
//     beside candidatesTokenCount and is billed as output, so it is added.
//
// Both sides therefore agree: inputTokens = uncached + written, and
// CacheWriteTokens is a subset of inputTokens, never an addition to it.
package usage

import (
	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/openai/openai-go/v4"
	"github.com/openai/openai-go/v4/responses"
	"google.golang.org/genai"

	protocol "github.com/tingly-dev/tingly-box/ai"
)

// FromOpenAIChatCompletion extracts normalized TokenUsage from an OpenAI Chat
// Completions usage block. CachedTokens and CacheWriteTokens are disjoint
// SUBSETS of PromptTokens. Only the read hits are subtracted: writes are billed
// at 1.25x the uncached input rate (gpt-5.6+), so they stay inside InputTokens
// and are reported separately for cost attribution — mirroring how Anthropic's
// cache_creation_input_tokens is folded in.
func FromOpenAIChatCompletion(u openai.CompletionUsage) *protocol.TokenUsage {
	cacheRead := int(u.PromptTokensDetails.CachedTokens)
	cacheWrite := int(u.PromptTokensDetails.CacheWriteTokens)
	reasoning := int(u.CompletionTokensDetails.ReasoningTokens)
	return protocol.NewTokenUsageFull(
		int(u.PromptTokens)-cacheRead,
		int(u.CompletionTokens),
		cacheRead,
		cacheWrite,
		reasoning,
	)
}

// HasChatUsage reports whether an OpenAI Chat usage block carries any count.
// Every field that can be the ONLY non-zero one must be listed: a usage chunk
// reporting nothing but cache writes is real, and omitting cache_write_tokens
// here would silently drop it. Keep this the single home for that decision —
// it was previously copy-pasted across converters, which is exactly how a new
// usage field gets picked up in some paths and dropped in others.
func HasChatUsage(u openai.CompletionUsage) bool {
	return u.PromptTokens != 0 || u.CompletionTokens != 0 ||
		u.PromptTokensDetails.CachedTokens != 0 ||
		u.PromptTokensDetails.CacheWriteTokens != 0 ||
		u.CompletionTokensDetails.ReasoningTokens != 0
}

// FromOpenAIResponses extracts normalized TokenUsage from an OpenAI Responses
// API usage block. Same semantics as Chat: InputTokens = total, CachedTokens
// and CacheWriteTokens are subsets.
func FromOpenAIResponses(u responses.ResponseUsage) *protocol.TokenUsage {
	cacheRead := int(u.InputTokensDetails.CachedTokens)
	cacheWrite := int(u.InputTokensDetails.CacheWriteTokens)
	reasoning := int(u.OutputTokensDetails.ReasoningTokens)
	out := protocol.NewTokenUsageFull(
		int(u.InputTokens)-cacheRead,
		int(u.OutputTokens),
		cacheRead,
		cacheWrite,
		reasoning,
	)
	// Retention-tier breakdown of the writes (30m default vs 12h premium).
	// Present only on gpt-5.6+ Responses usage; zero/absent on other channels.
	out.CacheWriteTTL30m = int(u.InputTokensDetails.CacheWriteTokensDetails.Ttl30mTokens)
	out.CacheWriteTTL12h = int(u.InputTokensDetails.CacheWriteTokensDetails.Ttl12hTokens)
	return out
}

// FromAnthropicMessage extracts normalized TokenUsage from an Anthropic v1
// (non-beta) Message usage block. CacheCreationInputTokens is added to
// InputTokens so the denominator covers all non-cache-read prompt cost.
// ThinkingTokens (extended thinking) is a subset of OutputTokens, same
// relationship as OpenAI's reasoning_tokens -- not subtracted.
func FromAnthropicMessage(u anthropic.Usage) *protocol.TokenUsage {
	usage := protocol.NewTokenUsageFull(
		int(u.InputTokens)+int(u.CacheCreationInputTokens),
		int(u.OutputTokens),
		int(u.CacheReadInputTokens),
		int(u.CacheCreationInputTokens),
		int(u.OutputTokensDetails.ThinkingTokens),
	)
	usage.Speed = string(u.Speed)
	return usage
}

// FromAnthropicBetaMessage extracts normalized TokenUsage from an Anthropic
// beta BetaMessage usage block. Same normalization as the non-beta path.
func FromAnthropicBetaMessage(u anthropic.BetaUsage) *protocol.TokenUsage {
	usage := protocol.NewTokenUsageFull(
		int(u.InputTokens)+int(u.CacheCreationInputTokens),
		int(u.OutputTokens),
		int(u.CacheReadInputTokens),
		int(u.CacheCreationInputTokens),
		int(u.OutputTokensDetails.ThinkingTokens),
	)
	usage.Speed = string(u.Speed)
	return usage
}

// FromGoogle extracts normalized TokenUsage from a Gemini usage block, or nil
// when there is none. PromptTokenCount already includes the cached content, so
// the cache hits are subtracted. ThoughtsTokenCount is NOT part of
// CandidatesTokenCount (Gemini bills both as output), so it is added to
// OutputTokens and also reported as ReasoningTokens, the subset convention the
// other providers use. Gemini reports no cache writes.
func FromGoogle(u *genai.GenerateContentResponseUsageMetadata) *protocol.TokenUsage {
	if u == nil {
		return nil
	}
	cacheRead := int(u.CachedContentTokenCount)
	thoughts := int(u.ThoughtsTokenCount)
	return protocol.NewTokenUsageFull(
		int(u.PromptTokenCount)-cacheRead,
		int(u.CandidatesTokenCount)+thoughts,
		cacheRead,
		0,
		thoughts,
	)
}

// Add returns the sum of two usages, for a request served by several upstream
// calls (tool-loop rounds). Either may be nil; neither is modified.
func Add(total, round *protocol.TokenUsage) *protocol.TokenUsage {
	if round == nil {
		return total
	}
	if total == nil {
		copied := *round
		return &copied
	}
	sum := *total
	sum.InputTokens += round.InputTokens
	sum.OutputTokens += round.OutputTokens
	sum.CacheReadTokens += round.CacheReadTokens
	sum.CacheWriteTokens += round.CacheWriteTokens
	sum.CacheWriteTTL30m += round.CacheWriteTTL30m
	sum.CacheWriteTTL12h += round.CacheWriteTTL12h
	sum.ReasoningTokens += round.ReasoningTokens
	sum.SystemTokens += round.SystemTokens
	return &sum
}

// ChatUsage converts normalized TokenUsage into an OpenAI Chat Completions
// CompletionUsage wire struct. OpenAI wire semantics: PromptTokens = TOTAL
// (uncached + cached), CachedTokens is a reported subset.
func ChatUsage(u *protocol.TokenUsage) openai.CompletionUsage {
	totalInput := u.InputTokens + u.CacheReadTokens
	cu := openai.CompletionUsage{
		PromptTokens:     int64(totalInput),
		CompletionTokens: int64(u.OutputTokens),
		TotalTokens:      int64(totalInput + u.OutputTokens),
	}
	if u.CacheReadTokens > 0 {
		cu.PromptTokensDetails.CachedTokens = int64(u.CacheReadTokens)
	}
	if u.CacheWriteTokens > 0 {
		cu.PromptTokensDetails.CacheWriteTokens = int64(u.CacheWriteTokens)
	}
	if u.ReasoningTokens > 0 {
		cu.CompletionTokensDetails.ReasoningTokens = int64(u.ReasoningTokens)
	}
	return cu
}
