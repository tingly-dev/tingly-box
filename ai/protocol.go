// This file defines protocol/usage types shared across AI provider
// integrations — API style/type enums, the Client interface, and token usage
// accounting (including cross-protocol usage-map conversion).
package ai

// APIStyle represents the API style/version for a provider
type APIStyle string

const (
	APIStyleOpenAI         APIStyle = "openai"
	APIStyleAnthropic      APIStyle = "anthropic"
	APIStyleGoogle         APIStyle = "google"
	APIStyleLibreTranslate APIStyle = "libretranslate"
	APIStyleDeepL          APIStyle = "deepl"
)

// APIType represents the target API style for protocol conversion
type APIType string

const (
	// TypeOpenAIChat converts requests to OpenAI Chat Completions format
	TypeOpenAIChat APIType = "openai_chat"

	// TypeOpenAIResponses converts requests to OpenAI Responses API format
	TypeOpenAIResponses APIType = "openai_responses"

	// TypeAnthropicV1 converts requests to Anthropic v1 Messages API format
	TypeAnthropicV1 APIType = "anthropic_v1"

	// TypeAnthropicBeta converts requests to Anthropic v1beta Messages API format
	TypeAnthropicBeta APIType = "anthropic_beta"

	// TypeGoogle converts requests to Google Gemini API format
	TypeGoogle APIType = "google"
)

// Client is the unified interface for AI provider clients
type Client interface {
	// APIStyle returns the type of provider this client implements
	APIStyle() APIStyle

	// Close closes any resources held by the client
	Close() error
}

// ReasoningEffort is the reasoning effort level for OpenAI-compatible APIs.
// It is a plain string so this package needs no OpenAI SDK dependency.
type ReasoningEffort string

const (
	ReasoningEffortNone    ReasoningEffort = "none"
	ReasoningEffortMinimal ReasoningEffort = "minimal"
	ReasoningEffortLow     ReasoningEffort = "low"
	ReasoningEffortMedium  ReasoningEffort = "medium"
	ReasoningEffortHigh    ReasoningEffort = "high"
	ReasoningEffortXhigh   ReasoningEffort = "xhigh"
	ReasoningEffortMax     ReasoningEffort = "max"
)

// OpenAIConfig contains additional metadata that may be used by provider transforms
type OpenAIConfig struct {
	// HasThinking indicates whether the request contains thinking content
	// This can be used by providers like DeepSeek to handle reasoning_content
	HasThinking bool

	// ReasoningEffort specifies the reasoning effort level for OpenAI-compatible APIs
	// Valid values: "none", "minimal", "low", "medium", "high", "xhigh", "max"
	// Defaults to "low" when HasThinking is true
	ReasoningEffort ReasoningEffort

	// Future fields can be added here as needed for provider-specific transformations
}

// TokenUsage represents comprehensive token usage statistics.
// This structure provides a unified interface for tracking token usage
// across all supported protocols (OpenAI, Anthropic, Google).
type TokenUsage struct {
	// InputTokens is the number of input/prompt tokens consumed (excluding cache)
	InputTokens int `json:"input_tokens"`

	// OutputTokens is the number of output/completion tokens consumed
	OutputTokens int `json:"output_tokens"`

	// CacheReadTokens is the number of cache-read-hit tokens consumed — the
	// discounted half of caching. Total prompt cost = InputTokens + CacheReadTokens.
	CacheReadTokens int `json:"cache_read_tokens,omitempty"`

	// CacheWriteTokens is the premium-rate half: a SUBSET of InputTokens —
	// never add it on top of InputTokens or the write cost is counted twice.
	// Sourced from Anthropic cache_creation_input_tokens and, since gpt-5.6,
	// OpenAI cache_write_tokens (billed at 1.25x the uncached input rate).
	// Normalization folds it into InputTokens on both sides (Anthropic:
	// InputTokens += cache_creation; OpenAI: cache_write is left inside
	// prompt_tokens and only cached_tokens is subtracted).
	CacheWriteTokens int `json:"cache_write_tokens,omitempty"`

	// CacheWriteTTL30m / CacheWriteTTL12h split CacheWriteTokens by the cache
	// retention tier the write was made at (OpenAI Responses API
	// cache_write_tokens_details, gpt-5.6+): 30-minute default retention vs
	// the premium 12-hour tier. They are disjoint SUBSETS of CacheWriteTokens
	// (30m + 12h = CacheWriteTokens when reported). Sourced only from the
	// Responses path; Chat Completions and Anthropic never report a split, in
	// which case both stay zero and the write tier is unknown.
	CacheWriteTTL30m int `json:"cache_write_ttl_30m_tokens,omitempty"`
	CacheWriteTTL12h int `json:"cache_write_ttl_12h_tokens,omitempty"`

	// ReasoningTokens is the number of tokens used for internal reasoning
	// (e.g. o1/o3 reasoning models). These are a subset of OutputTokens.
	ReasoningTokens int `json:"reasoning_tokens,omitempty"`

	// SystemTokens represents tokens consumed by system-level operations
	// such as prompt templates, system instructions, or framework overhead
	SystemTokens int `json:"system_tokens,omitempty"`

	// Speed is the inference speed mode Anthropic billed this request at
	// ("standard" or "fast", added in anthropic-sdk-go v1.81.0). Fast mode is
	// billed at a different rate for the same token counts, so it rides
	// alongside the usage block rather than as a token count. Empty for
	// providers that don't report it.
	Speed string `json:"speed,omitempty"`
}

// TotalTokens returns the total tokens consumed (input + output, excluding cache).
// Cache tokens are tracked separately for cost calculation purposes.
func (u *TokenUsage) TotalTokens() int {
	return u.InputTokens + u.OutputTokens
}

// HasUsage returns true if any token count is non-zero.
func (u *TokenUsage) HasUsage() bool {
	return u.InputTokens > 0 || u.OutputTokens > 0 ||
		u.CacheReadTokens > 0 || u.SystemTokens > 0
}

// HasCacheUsage returns true if cache tokens are present.
func (u *TokenUsage) HasCacheUsage() bool {
	return u.CacheReadTokens > 0
}

// ToAnthropicUsageMap converts canonical usage into Anthropic message usage shape.
//
// Anthropic's wire input_tokens counts ONLY uncached tokens — cache writes sit
// beside it in cache_creation_input_tokens. Canonical InputTokens folds writes
// in, so the fold is undone here; emitting both unchanged would bill the write
// portion twice.
func (u *TokenUsage) ToAnthropicUsageMap() map[string]interface{} {
	usage := map[string]interface{}{
		"input_tokens":  u.UncachedInputTokens(),
		"output_tokens": u.OutputTokens,
	}
	if u.CacheReadTokens > 0 {
		usage["cache_read_input_tokens"] = u.CacheReadTokens
	}
	if u.CacheWriteTokens > 0 {
		usage["cache_creation_input_tokens"] = u.CacheWriteTokens
	}
	if u.ReasoningTokens > 0 {
		// Mirrors Anthropic's own usage.output_tokens_details.thinking_tokens
		// -- a subset of output_tokens.
		usage["output_tokens_details"] = map[string]interface{}{
			"thinking_tokens": u.ReasoningTokens,
		}
	}
	if u.Speed != "" {
		usage["speed"] = u.Speed
	}
	return usage
}

// UncachedInputTokens returns InputTokens with the cache-write portion removed:
// the tokens that were neither read from nor written to the cache. This is what
// Anthropic's input_tokens field expects. Defensive against upstreams that
// report a write count exceeding the prompt.
func (u *TokenUsage) UncachedInputTokens() int {
	if u.CacheWriteTokens <= 0 {
		return u.InputTokens
	}
	if n := u.InputTokens - u.CacheWriteTokens; n > 0 {
		return n
	}
	return 0
}

// ToAnthropicMessageDeltaUsageMap converts canonical usage into Anthropic stream
// message_delta usage shape for protocol conversion. Native Anthropic streams put
// input usage on message_start, but converters such as OpenAI→Anthropic only get
// authoritative input usage at the terminal upstream event, so the final
// message_delta carries the complete normalized usage.
func (u *TokenUsage) ToAnthropicMessageDeltaUsageMap() map[string]interface{} {
	return u.ToAnthropicUsageMap()
}

// PromptTotalTokens returns the prompt total as OpenAI reports it on the wire:
// uncached + written + read. Canonical InputTokens already folds writes in, so
// only the read hits are added back.
func (u *TokenUsage) PromptTotalTokens() int {
	return u.InputTokens + u.CacheReadTokens
}

// promptCacheDetails builds the cache breakdown shared by the Chat
// (prompt_tokens_details) and Responses (input_tokens_details) usage shapes, or
// nil when there is nothing to report. cache_write_tokens stays absent rather
// than zero: an absent value means the channel does not report writes at all
// (Azure, pre-gpt-5.6), which is not the same as "no writes happened".
func (u *TokenUsage) promptCacheDetails() map[string]interface{} {
	if u.CacheReadTokens <= 0 && u.CacheWriteTokens <= 0 {
		return nil
	}
	details := map[string]interface{}{"cached_tokens": u.CacheReadTokens}
	if u.CacheWriteTokens > 0 {
		details["cache_write_tokens"] = u.CacheWriteTokens
	}
	return details
}

// ToOpenAIChatUsageMap converts canonical usage into OpenAI Chat Completions
// usage shape. Prompt/input tokens on the wire include cached tokens.
func (u *TokenUsage) ToOpenAIChatUsageMap() map[string]interface{} {
	inputTokens := u.PromptTotalTokens()
	usage := map[string]interface{}{
		"prompt_tokens":     inputTokens,
		"completion_tokens": u.OutputTokens,
		"total_tokens":      inputTokens + u.OutputTokens,
	}
	if details := u.promptCacheDetails(); details != nil {
		usage["prompt_tokens_details"] = details
	}
	if u.ReasoningTokens > 0 {
		usage["completion_tokens_details"] = map[string]interface{}{
			"reasoning_tokens": u.ReasoningTokens,
		}
	}
	return usage
}

// ToOpenAIResponsesUsageMap converts canonical usage into OpenAI Responses API
// usage shape. Input tokens on the wire include cached tokens.
func (u *TokenUsage) ToOpenAIResponsesUsageMap() map[string]interface{} {
	inputTokens := u.PromptTotalTokens()
	usage := map[string]interface{}{
		"input_tokens":  inputTokens,
		"output_tokens": u.OutputTokens,
		"total_tokens":  inputTokens + u.OutputTokens,
	}
	if details := u.promptCacheDetails(); details != nil {
		usage["input_tokens_details"] = details
	}
	if u.ReasoningTokens > 0 {
		usage["output_tokens_details"] = map[string]interface{}{
			"reasoning_tokens": u.ReasoningTokens,
		}
	}
	return usage
}

// NewTokenUsage creates a new TokenUsage with the given token counts.
func NewTokenUsage(inputTokens, outputTokens int) *TokenUsage {
	return &TokenUsage{
		InputTokens:  inputTokens,
		OutputTokens: outputTokens,
	}
}

// NewTokenUsageWithCache creates a new TokenUsage with cache token count.
func NewTokenUsageWithCache(inputTokens, outputTokens, cacheTokens int) *TokenUsage {
	return NewTokenUsageWithCacheDetails(inputTokens, outputTokens, cacheTokens, 0)
}

// NewTokenUsageWithCacheDetails creates a TokenUsage with cache read/write detail counts.
func NewTokenUsageWithCacheDetails(inputTokens, outputTokens, cacheReadTokens, cacheWriteTokens int) *TokenUsage {
	return &TokenUsage{
		InputTokens:      inputTokens,
		OutputTokens:     outputTokens,
		CacheReadTokens:  cacheReadTokens,
		CacheWriteTokens: cacheWriteTokens,
	}
}

// NewTokenUsageFull creates a TokenUsage with every detail count: cache read,
// cache write and reasoning. inputTokens must already have cacheReadTokens
// subtracted while still including cacheWriteTokens — see
// TokenUsage.CacheWriteTokens.
func NewTokenUsageFull(inputTokens, outputTokens, cacheReadTokens, cacheWriteTokens, reasoningTokens int) *TokenUsage {
	usage := NewTokenUsageWithCacheDetails(inputTokens, outputTokens, cacheReadTokens, cacheWriteTokens)
	usage.ReasoningTokens = reasoningTokens
	return usage
}

// ZeroTokenUsage returns a TokenUsage with zero values.
func ZeroTokenUsage() *TokenUsage {
	return &TokenUsage{}
}
