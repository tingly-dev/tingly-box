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
	RestoreSamplingExtras(r.BetaMessageNewParams, data)
	return nil
}

func (r *AnthropicMessagesRequest) UnmarshalJSON(data []byte) error {
	r.MessageNewParams = new(anthropic.MessageNewParams)
	r.Stream = gjson.GetBytes(data, "stream").Bool()

	if err := json.Unmarshal(data, r.MessageNewParams); err != nil {
		return err
	}
	RestoreSamplingExtras(r.MessageNewParams, data)
	return nil
}

// samplingExtraFields are the request members the v2 SDK removed from the typed
// params. The SDK drops unknown top-level keys on decode, so the proxy restores
// these from the same bytes; the classic 2023-06-01 wire still accepts them.
// They travel as float64, the type request.SamplingTemperature/TopP expect.
var samplingExtraFields = []string{"temperature", "top_p", "top_k"}

// RestoreSamplingExtras copies the sampling fields present in raw into params'
// extra fields. Callers pass the exact bytes the params were decoded from; raw
// is not retained. The V2 wire drops them again in the client before sending.
func RestoreSamplingExtras(params interface {
	ExtraFields() map[string]any
	SetExtraFields(map[string]any)
}, raw []byte) {
	var all map[string]json.RawMessage
	if json.Unmarshal(raw, &all) != nil {
		return
	}
	var fields map[string]any
	for _, name := range samplingExtraFields {
		field, ok := all[name]
		if !ok {
			continue
		}
		var v any
		if err := json.Unmarshal(field, &v); err != nil || v == nil {
			continue // a JSON null means unset; never forward it
		}
		if fields == nil {
			fields = map[string]any{}
		}
		fields[name] = v
	}
	if len(fields) == 0 {
		return
	}
	merged := map[string]any{}
	for k, v := range params.ExtraFields() {
		merged[k] = v
	}
	for k, v := range fields {
		merged[k] = v
	}
	params.SetExtraFields(merged)
}
