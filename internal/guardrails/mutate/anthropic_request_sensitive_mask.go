package mutate

import (
	"github.com/anthropics/anthropic-sdk-go/v2"

	"github.com/tingly-dev/spii"
	"github.com/tingly-dev/tingly-box/internal/protocol/msgparam"
)

// MaskAnthropicV1RequestSensitive is MaskAnthropicV1RequestCredentials' auto-
// detected analogue: instead of substituting a fixed list of pre-registered
// credentials, it runs (*spii.Anonymizer).Detect over the request and aliases whatever it
// finds, recording the mapping in mapping for later restoration.
func MaskAnthropicV1RequestSensitive(
	req *anthropic.MessageNewParams,
	an *spii.Anonymizer,
	mapping *spii.Mapping,
) (bool, bool) {
	if req == nil || mapping == nil {
		return false, false
	}

	changed := false
	latestTurnChanged := false
	for i := range req.System {
		if next, ok := anonymize(an, req.System[i].Text, mapping); ok {
			req.System[i].Text = next
			changed = true
		}
	}
	for i := range req.Messages {
		blocks := msgparam.Content(req.Messages[i])
		messageChanged, tailChanged := maskAnthropicV1BlocksSensitive(blocks, an, mapping)
		req.Messages[i] = msgparam.WithContent(req.Messages[i], blocks)
		if messageChanged {
			changed = true
		}
		if i == len(req.Messages)-1 && tailChanged {
			latestTurnChanged = true
		}
	}
	return changed, latestTurnChanged
}

func maskAnthropicV1BlocksSensitive(
	blocks []anthropic.ContentBlockParamUnion,
	an *spii.Anonymizer,
	mapping *spii.Mapping,
) (bool, bool) {
	changed := false
	tailChanged := false
	for i := range blocks {
		block := &blocks[i]
		blockChanged := false
		if block.OfText != nil {
			if next, ok := anonymize(an, block.OfText.Text, mapping); ok {
				block.OfText.Text = next
				changed = true
				blockChanged = true
			}
		}
		if block.OfToolResult != nil {
			for j := range block.OfToolResult.Content {
				content := &block.OfToolResult.Content[j]
				if content.OfText != nil {
					if next, ok := anonymize(an, content.OfText.Text, mapping); ok {
						content.OfText.Text = next
						changed = true
						blockChanged = true
					}
				}
			}
		}
		if block.OfToolUse != nil {
			if next, ok := anonymizeValue(an, block.OfToolUse.Input, mapping); ok {
				if args, ok := next.(map[string]interface{}); ok {
					block.OfToolUse.Input = args
					changed = true
					blockChanged = true
				}
			}
		}
		if i == len(blocks)-1 && blockChanged {
			tailChanged = true
		}
	}
	return changed, tailChanged
}

// MaskAnthropicBetaRequestSensitive is the beta-protocol counterpart of
// MaskAnthropicV1RequestSensitive.
func MaskAnthropicBetaRequestSensitive(
	req *anthropic.BetaMessageNewParams,
	an *spii.Anonymizer,
	mapping *spii.Mapping,
) (bool, bool) {
	if req == nil || mapping == nil {
		return false, false
	}

	changed := false
	latestTurnChanged := false
	for i := range req.System {
		if next, ok := anonymize(an, req.System[i].Text, mapping); ok {
			req.System[i].Text = next
			changed = true
		}
	}
	for i := range req.Messages {
		blocks := msgparam.BetaContent(req.Messages[i])
		blockChanged := maskAnthropicBetaBlocksSensitive(blocks, an, mapping)
		req.Messages[i] = msgparam.WithBetaContent(req.Messages[i], blocks)
		if blockChanged {
			changed = true
		}
		if i == len(req.Messages)-1 && blockChanged {
			latestTurnChanged = true
		}
	}
	return changed, latestTurnChanged
}

func maskAnthropicBetaBlocksSensitive(
	blocks []anthropic.BetaContentBlockParamUnion,
	an *spii.Anonymizer,
	mapping *spii.Mapping,
) bool {
	changed := false
	for i := range blocks {
		block := &blocks[i]
		if block.OfText != nil {
			if next, ok := anonymize(an, block.OfText.Text, mapping); ok {
				block.OfText.Text = next
				changed = true
			}
		}
		if block.OfToolResult != nil {
			for j := range block.OfToolResult.Content {
				content := &block.OfToolResult.Content[j]
				if content.OfText != nil {
					if next, ok := anonymize(an, content.OfText.Text, mapping); ok {
						content.OfText.Text = next
						changed = true
					}
				}
			}
		}
		if block.OfToolUse != nil {
			if next, ok := anonymizeValue(an, block.OfToolUse.Input, mapping); ok {
				if args, ok := next.(map[string]interface{}); ok {
					block.OfToolUse.Input = args
					changed = true
				}
			}
		}
	}
	return changed
}
