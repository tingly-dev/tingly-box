package smartrouting

import (
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/openai/openai-go/v4"
	"github.com/sirupsen/logrus"

	"github.com/tingly-dev/tingly-box/internal/loadbalance"
	"github.com/tingly-dev/tingly-box/internal/protocol/msgparam"
	"github.com/tingly-dev/tingly-box/internal/protocol/request"
)

// ServiceCapacityInfo holds seat-capacity info for a single service.
// Capacity is ModelCapacity (configured seat limit); 0 means unlimited.
// ActiveCount is the number of active affinity sessions currently locked to this service.
type ServiceCapacityInfo struct {
	ServiceID   string
	Capacity    int // seat limit (ModelCapacity); 0 = unlimited
	ActiveCount int // active affinity sessions
}

// ServiceQuotaInfo holds quota usage for a single service's upstream
// provider account. Pct is the provider's tightest countable *standard*
// quota window (ai/quota's ProviderUsage.Pct(quota.WindowKindLimit), not
// the unfiltered Pct()) — 0-100, no further unit conversion. Entries only
// exist for services whose standard quota is currently known; unknown is
// omitted rather than represented as 0%. Why Kind=limit only:
// .design/quota-semantics.md §8.1.
type ServiceQuotaInfo struct {
	ServiceID string
	Pct       float64
}

// ServiceLimitInfo holds the live load of a service against its configured
// limits (account + rule share), in percent of the hard limit. A Has* flag is
// false when the dimension is not limited, so ops can ignore unlimited
// services instead of reading them as idle. See .design/routing-limits.md.
type ServiceLimitInfo struct {
	ServiceID      string
	Concurrency    float64
	HasConcurrency bool
	Usage          float64
	HasUsage       bool
}

// RequestContext holds extracted request data for evaluation
type RequestContext struct {
	Model             string
	ThinkingEnabled   bool
	SystemMessages    []string
	UserMessages      []string
	LatestRole        string // Latest message role (user, assistant, tool, function, etc.)
	LatestContentType string
	// LatestUserHasText is true when the most recent user-role message contained
	// extractable text content. It is false when the last user message was a
	// tool_result (no text), which means GetLatestUserMessage() would return a
	// stale previous message — not suitable for latest_user matching.
	LatestUserHasText bool
	// FirstUserMessage is the text of the earliest user-role message in the
	// request's messages array (text and image blocks only; a tool_result-only
	// message yields ""). It is the initial prompt of the conversation as far
	// as this request carries it, and unlike LatestUserMessage it stays the
	// same across turns. Empty when the request has no user message, or when
	// the first user-role message has no extractable text (e.g. history was
	// truncated/compacted so the conversation now starts on a tool_result, or
	// the provider only sent a delta) — first_user then never matches.
	FirstUserMessage string
	// FirstUserContentType is "image" when the earliest user-role message
	// contains an image block; used by the first_user `type` operation.
	FirstUserContentType string
	// FirstUserHasText is true when FirstUserMessage holds extractable text.
	// It distinguishes "no first user message" from a first message whose
	// text extraction was empty, mirroring LatestUserHasText.
	FirstUserHasText bool
	// HasImage is true when ANY message in the conversation (any role,
	// any position — not just the latest) contains an image content block.
	// proxy_vision uses this because its responsibilities include cleaning
	// historical images from the request before the text-only downstream
	// model sees them — so a rule that only matched on the latest message
	// would let historical images slip through.
	HasImage        bool
	EstimatedTokens int

	// ClaudeCodeRequestKind is one of "main", "subagent", "compact" — populated by the
	// SmartRoutingStage only when the request scenario is claude_code. Empty otherwise.
	ClaudeCodeRequestKind string

	// Service runtime characteristics — populated by SmartRoutingStage before router evaluation.
	// These fields are set per-rule inside evaluateRule to avoid cross-rule contamination.
	ServiceStats    []loadbalance.ServiceStats // TTFT / latency snapshots
	ServiceCapacity []ServiceCapacityInfo      // seat utilization info
	ServiceQuota    []ServiceQuotaInfo         // cached upstream-provider quota usage (%)
	ServiceLimits   []ServiceLimitInfo         // live concurrency / usage-window load against configured limits
}

// GetLatestUserMessage returns the latest user message
func (rc *RequestContext) GetLatestUserMessage() string {
	if len(rc.UserMessages) == 0 {
		return ""
	}
	return rc.UserMessages[len(rc.UserMessages)-1]
}

// GetFirstUserMessage returns the text of the first user message in the
// provided history. It is deliberately NOT UserMessages[0]: that slice skips
// messages without text, so when the conversation's first user-role message is
// a tool_result (truncated/compacted history) UserMessages[0] is a later turn.
// first_user must not claim that later message is the first one. The value is
// empty unless the earliest user-role message itself carries text.
func (rc *RequestContext) GetFirstUserMessage() string {
	return rc.FirstUserMessage
}

// CombineMessages combines all messages of a type into a single string
func (rc *RequestContext) CombineMessages(messages []string) string {
	return strings.Join(messages, "\n")
}

// ExtractContext is the canonical entry point for building a RequestContext.
// It funnels every supported wire protocol through the existing protocol/request
// converters into the Anthropic Beta shape, then runs a single extractor against
// it. Returns nil for unrecognised request types.
func ExtractContext(req interface{}) *RequestContext {
	switch r := req.(type) {
	case *anthropic.BetaMessageNewParams:
		return ExtractContextFromBetaRequest(r)
	case *anthropic.MessageNewParams:
		return ExtractContextFromBetaRequest(request.ConvertAnthropicV1ToBetaRequest(r))
	case *openai.ChatCompletionNewParams:
		return ExtractContextFromBetaRequest(request.ConvertOpenAIToAnthropicRequest(r, 0))
	default:
		logrus.Debugf("[smart_routing] unknown request type %T, cannot extract context", req)
		return nil
	}
}

// ExtractContextFromBetaRequest extracts RequestContext from an Anthropic beta messages request
func ExtractContextFromBetaRequest(req *anthropic.BetaMessageNewParams) *RequestContext {
	if req == nil {
		return nil
	}
	ctx := &RequestContext{
		Model:           string(req.Model),
		ThinkingEnabled: req.Thinking.OfEnabled != nil,
	}

	if req.System != nil {
		for _, s := range req.System {
			if s.Text != "" {
				ctx.SystemMessages = append(ctx.SystemMessages, s.Text)
			}
		}
	}

	if len(req.Messages) > 0 {
		// Pass 1 — accumulate data that spans the entire history.
		// HasImage and UserMessages are cumulative: a single scan from
		// oldest to newest is enough. The same scan records the first
		// user-role message for first_user — the first user turn in the
		// request, not the first one with text, so a leading tool_result
		// (truncated history) correctly leaves first_user empty instead of
		// promoting a later turn.
		firstUserSeen := false
		for _, msg := range req.Messages {
			// HasImage tracks images across every role so proxy_vision
			// (which cleans historical images) matches when the image
			// lives in an assistant message or tool result — not only
			// when it's in a user message.
			if hasImageInBetaContent(msgparam.BetaContent(msg)) {
				ctx.HasImage = true
			}
			if msgparam.BetaRole(msg) != "user" {
				continue
			}
			contentStr := extractBetaContent(msgparam.BetaContent(msg))
			if contentStr != "" {
				ctx.UserMessages = append(ctx.UserMessages, contentStr)
			}
			if !firstUserSeen {
				firstUserSeen = true
				ctx.FirstUserMessage = contentStr
				ctx.FirstUserHasText = contentStr != ""
				if hasImageInBetaContent(msgparam.BetaContent(msg)) {
					ctx.FirstUserContentType = "image"
				}
			}
		}

		// Step 2 — locate: what is the role of the very last message?
		ctx.LatestRole = msgparam.BetaRole(req.Messages[len(req.Messages)-1])

		// Step 3 — locate then analyze: find the last user-role message and
		// inspect only that message for latest_user op fields. Walking
		// backwards keeps the intent explicit and avoids any state bleed from
		// earlier turns.
		for i := len(req.Messages) - 1; i >= 0; i-- {
			msg := req.Messages[i]
			if msgparam.BetaRole(msg) != "user" {
				continue
			}
			contentStr := extractBetaContent(msgparam.BetaContent(msg))
			ctx.LatestUserHasText = contentStr != ""
			if hasImageInBetaContent(msgparam.BetaContent(msg)) {
				ctx.LatestContentType = "image"
			}
			break
		}
	}

	allContent := strings.Join(append(ctx.SystemMessages, ctx.UserMessages...), "\n")
	ctx.EstimatedTokens = EstimateTokens(allContent)

	return ctx
}

// extractBetaContent extracts string content from Beta content blocks
func extractBetaContent(content []anthropic.BetaContentBlockParamUnion) string {
	var parts []string

	for _, blockUnion := range content {
		switch {
		case blockUnion.OfText != nil:
			parts = append(parts, blockUnion.OfText.Text)
		case blockUnion.OfImage != nil:
			parts = append(parts, "[image]")
		}
	}

	return strings.Join(parts, "\n")
}

// hasImageInBetaContent checks if content contains image
func hasImageInBetaContent(content []anthropic.BetaContentBlockParamUnion) bool {
	for _, blockUnion := range content {
		if blockUnion.OfImage != nil {
			return true
		}
	}
	return false
}
