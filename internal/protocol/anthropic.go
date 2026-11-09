package protocol

import (
	"encoding/json"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// Use official Anthropic SDK types directly
type (
	AnthropicMessagesRequest struct {
		Stream bool `json:"stream"`
		*anthropic.MessageNewParams
	}
	AnthropicBetaMessagesRequest struct {
		Stream bool `json:"stream"`
		*anthropic.BetaMessageNewParams
	}
)

func (r *AnthropicMessagesRequest) MarshalJSON() ([]byte, error) {
	if r.MessageNewParams == nil {
		return json.Marshal(map[string]any{"stream": r.Stream})
	}
	b, err := json.Marshal(r.MessageNewParams)
	if err != nil {
		return nil, err
	}
	// Splice the stream flag onto the marshalled bytes instead of decoding
	// the whole request (messages, tool schemas, ...) into a generic map.
	return sjson.SetBytes(b, "stream", r.Stream)
}

func (r *AnthropicBetaMessagesRequest) MarshalJSON() ([]byte, error) {
	if r.BetaMessageNewParams == nil {
		return json.Marshal(map[string]any{"stream": r.Stream})
	}
	b, err := json.Marshal(r.BetaMessageNewParams)
	if err != nil {
		return nil, err
	}
	// Splice the stream flag onto the marshalled bytes instead of decoding
	// the whole request (messages, tool schemas, ...) into a generic map.
	return sjson.SetBytes(b, "stream", r.Stream)
}

func (r *AnthropicBetaMessagesRequest) UnmarshalJSON(data []byte) error {
	r.BetaMessageNewParams = new(anthropic.BetaMessageNewParams)
	r.Stream = gjson.GetBytes(data, "stream").Bool()

	if err := json.Unmarshal(data, r.BetaMessageNewParams); err != nil {
		return err
	}
	dropStreamExtra(r.BetaMessageNewParams)
	return nil
}

func (r *AnthropicMessagesRequest) UnmarshalJSON(data []byte) error {
	r.MessageNewParams = new(anthropic.MessageNewParams)
	r.Stream = gjson.GetBytes(data, "stream").Bool()

	if err := json.Unmarshal(data, r.MessageNewParams); err != nil {
		return err
	}
	dropStreamExtra(r.MessageNewParams)
	return nil
}

// dropStreamExtra removes "stream" from the decoded params' extra fields. The
// params keep unknown top-level keys as extras (they carry the sampling
// fields the SDK's v2 no longer models), and "stream" is one of them; it
// belongs to the Stream flag above, and the SDK sets it per call, so left in
// the extras it would reach the provider on every request, including as
// "stream": true on a non-streaming call made for a streaming client.
func dropStreamExtra(params interface {
	ExtraFields() map[string]any
	SetExtraFields(map[string]any)
}) {
	extras := params.ExtraFields()
	if _, ok := extras["stream"]; !ok {
		return
	}
	kept := make(map[string]any, len(extras)-1)
	for k, v := range extras {
		if k != "stream" {
			kept[k] = v
		}
	}
	params.SetExtraFields(kept)
}
