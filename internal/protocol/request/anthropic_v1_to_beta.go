package request

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"sync"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/packages/param"
	"github.com/sirupsen/logrus"
	"github.com/tidwall/gjson"
	"github.com/tingly-dev/tingly-box/internal/protocol"
)

// ConvertAnthropicV1ToBetaRequest projects an Anthropic v1 MessageNewParams onto
// the Beta MessageNewParams shape. Beta's wire format is a strict structural
// superset of v1's (same field names and shapes; Beta only adds optional
// fields), so a v1 request's own JSON round-trips losslessly into the Beta
// struct — every block type (text, image, tool_use, tool_result, documents,
// cache_control, ...) survives without hand-maintained per-type conversion.
// This previously did a field-by-field Go copy that silently dropped
// tool_result content and image data; the round-trip has no such gaps and
// needs no updates when the SDK adds new block types.
//
// This compatibility wrapper keeps the historical nil-on-failure behavior for
// context-extraction callers. Protocol boundaries that need an actionable
// error should use ConvertAnthropicV1ToBetaRequestWithError.
func ConvertAnthropicV1ToBetaRequest(req *anthropic.MessageNewParams) *anthropic.BetaMessageNewParams {
	converted, err := ConvertAnthropicV1ToBetaRequestWithError(req)
	if err != nil {
		logrus.WithError(err).Warn("ConvertAnthropicV1ToBetaRequest: wire conversion failed")
		return nil
	}
	return converted
}

// ConvertAnthropicV1ToBetaRequestWithError performs the same wire conversion
// and reports malformed or non-JSON parameter values to the caller.
func ConvertAnthropicV1ToBetaRequestWithError(req *anthropic.MessageNewParams) (*anthropic.BetaMessageNewParams, error) {
	if req == nil {
		return nil, nil
	}

	data, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("marshal Anthropic v1 request: %w", err)
	}
	var beta anthropic.BetaMessageNewParams
	if err := json.Unmarshal(data, &beta); err != nil {
		return nil, fmt.Errorf("unmarshal Anthropic v1 request as Beta: %w", err)
	}
	// The SDK no longer models the sampling fields; keep them from the wire.
	protocol.RestoreSamplingExtras(&beta, data)
	// The SDK models budget_tokens as required, so decoding an intentionally
	// omitted budget would otherwise marshal it again as zero.
	if req.Thinking.OfEnabled != nil && beta.Thinking.OfEnabled != nil && budgetExplicitlyOmitted(req.Thinking.OfEnabled.ExtraFields()) {
		extra := beta.Thinking.OfEnabled.ExtraFields()
		if extra == nil {
			extra = make(map[string]any)
		}
		extra["budget_tokens"] = param.Omit
		beta.Thinking.OfEnabled.SetExtraFields(extra)
	}
	return &beta, nil
}

// ConvertAnthropicBetaToV1Request is the provider-edge downgrade: the inverse
// projection for providers reached over the V1 wire. It is lossless for any
// request that originated as V1, so it refuses, rather than silently drops,
// what V1 cannot express: anthropic-beta header values, Beta-only top-level
// fields, and anything nested V1 would drop or read as something else
// (Beta-only blocks, tools and fields; see checkDowngradeLoss).
func ConvertAnthropicBetaToV1Request(req *anthropic.BetaMessageNewParams) (*anthropic.MessageNewParams, error) {
	if req == nil {
		return nil, nil
	}
	if len(req.Betas) > 0 {
		return nil, fmt.Errorf("downgrade Anthropic Beta request: anthropic-beta %v has no V1 form", req.Betas)
	}

	data, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("marshal Anthropic Beta request: %w", err)
	}
	var v1 anthropic.MessageNewParams
	if err := json.Unmarshal(data, &v1); err != nil {
		return nil, fmt.Errorf("unmarshal Anthropic Beta request as v1: %w", err)
	}
	// The SDK no longer models the sampling fields; keep them from the wire.
	protocol.RestoreSamplingExtras(&v1, data)
	if req.Thinking.OfEnabled != nil && v1.Thinking.OfEnabled != nil && budgetExplicitlyOmitted(req.Thinking.OfEnabled.ExtraFields()) {
		extra := v1.Thinking.OfEnabled.ExtraFields()
		if extra == nil {
			extra = make(map[string]any)
		}
		extra["budget_tokens"] = param.Omit
		v1.Thinking.OfEnabled.SetExtraFields(extra)
	}
	if betaOnly := betaOnlyTopLevelFields(data); len(betaOnly) > 0 {
		return nil, fmt.Errorf("downgrade Anthropic Beta request: Beta-only fields %v have no V1 form", betaOnly)
	}
	if err := checkDowngradeLoss(data, v1Data, &v1); err != nil {
		return nil, err
	}
	return &v1, nil
}

func budgetExplicitlyOmitted(extra map[string]any) bool {
	value, ok := extra["budget_tokens"]
	return ok && value == param.Omit
}

// betaOnlyTopLevelFields reports which top-level keys of the Beta request are
// Beta-only, i.e. declared on the Beta params but not on the V1 params. The
// SDK preserves unknown keys as param extras on decode (so they survive a
// decode/re-encode round trip), so "compare before/after JSON" cannot detect
// drops anymore; declared json tags are the source of truth for what each
// shape carries natively. Keys the SDK models on neither struct (e.g. the
// classic sampling fields, carried as extras) pass through untouched.
func betaOnlyTopLevelFields(from []byte) []string {
	v1, beta := v1DeclaredFields(), betaDeclaredFields()
	var betaOnly []string
	gjson.ParseBytes(from).ForEach(func(key, _ gjson.Result) bool {
		name := key.String()
		if beta[name] && !v1[name] {
			betaOnly = append(betaOnly, name)
		}
		return true
	})
	return betaOnly
}

// The declared key sets are fixed per SDK version; compute them once.
var (
	v1DeclaredFields   = sync.OnceValue(func() map[string]bool { return declaredJSONFields(reflect.TypeOf(anthropic.MessageNewParams{})) })
	betaDeclaredFields = sync.OnceValue(func() map[string]bool { return declaredJSONFields(reflect.TypeOf(anthropic.BetaMessageNewParams{})) })
)

// declaredJSONFields returns the set of wire keys declared by structType's
// json tags, including fields promoted from embedded structs.
func declaredJSONFields(structType reflect.Type) map[string]bool {
	known := map[string]bool{}
	if structType.Kind() != reflect.Struct {
		return known
	}
	for i := 0; i < structType.NumField(); i++ {
		field := structType.Field(i)
		if field.Anonymous && field.Type.Kind() == reflect.Struct {
			for k := range declaredJSONFields(field.Type) {
				known[k] = true
			}
			continue
		}
		tag, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if tag != "" && tag != "-" {
			known[tag] = true
		}
	}
	return known
}
