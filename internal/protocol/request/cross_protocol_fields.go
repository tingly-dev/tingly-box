package request

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/responses"
	"github.com/openai/openai-go/v3/shared"
	"github.com/sirupsen/logrus"
	"google.golang.org/genai"
)

// Cross-protocol scalar fields. The policy (see
// .design/request-defaults-and-profile-resolution.md) is "map when the target
// supports it, clamp an out-of-range number to the target's range, and drop
// with a warning when there is no equivalent" — never a hard error and never a
// silent drop.

// Temperature ranges: Anthropic accepts 0..1, OpenAI Chat/Responses and Google
// accept 0..2.
const (
	openAITemperatureMax    = 2.0
	anthropicTemperatureMax = 1.0
	googleTemperatureMax    = 2.0

	// top_p is 0..1 on every supported target.
	topPMax = 1.0

	// Anthropic accepts at most this many stop sequences.
	anthropicMaxStopSequences = 4
)

// clampFloat keeps v inside [lo, hi], reporting whether it had to move.
func clampFloat(v, lo, hi float64) (float64, bool) {
	switch {
	case v < lo:
		return lo, true
	case v > hi:
		return hi, true
	default:
		return v, false
	}
}

// clampInt64 keeps v inside [lo, hi], reporting whether it had to move.
func clampInt64(v, lo, hi int64) (int64, bool) {
	switch {
	case v < lo:
		return lo, true
	case v > hi:
		return hi, true
	default:
		return v, false
	}
}

func warnClampedFloat(field, target string, from, to float64) {
	logrus.Warnf("protocol convert: clamped %s to the %s range: %v -> %v", field, target, from, to)
}

func warnClampedInt(field, target string, from, to int64) {
	logrus.Warnf("protocol convert: clamped %s to the %s range: %d -> %d", field, target, from, to)
}

func warnDropped(field, target, reason string) {
	logrus.Warnf("protocol convert: dropped %s for %s target: %s", field, target, reason)
}

// ───────────────────────── stop sequences ─────────────────────────

// chatStopSequences reads Chat's stop union into a list: the string form is one
// sequence, the array form is many, and an unset union is nil.
func chatStopSequences(stop openai.ChatCompletionNewParamsStopUnion) []string {
	if stop.OfString.Valid() {
		return []string{stop.OfString.Value}
	}
	if len(stop.OfStringArray) > 0 {
		return stop.OfStringArray
	}
	return nil
}

// chatStopUnion is the inverse of chatStopSequences.
func chatStopUnion(seqs []string) openai.ChatCompletionNewParamsStopUnion {
	if len(seqs) == 0 {
		return openai.ChatCompletionNewParamsStopUnion{}
	}
	return openai.ChatCompletionNewParamsStopUnion{OfStringArray: seqs}
}

// capAnthropicStopSequences enforces Anthropic's four-sequence limit.
func capAnthropicStopSequences(target string, seqs []string) []string {
	if len(seqs) > anthropicMaxStopSequences {
		logrus.Warnf("protocol convert: capped stop_sequences for %s target from %d to %d (Anthropic limit)",
			target, len(seqs), anthropicMaxStopSequences)
		return seqs[:anthropicMaxStopSequences]
	}
	return seqs
}

// ───────────────────────── response_format ─────────────────────────

// hasChatResponseFormat reports whether the Chat union asks for a non-default
// format. OfText is Chat's default (plain text), so it is not a loss when a
// target without response_format (Anthropic) ignores it.
func hasChatResponseFormat(rf openai.ChatCompletionNewParamsResponseFormatUnion) bool {
	return rf.OfJSONObject != nil || rf.OfJSONSchema != nil
}

// chatResponseFormatToResponses maps Chat's response_format to Responses'
// text.format. Text is Responses' default, so it yields nothing to set.
func chatResponseFormatToResponses(rf openai.ChatCompletionNewParamsResponseFormatUnion) (responses.ResponseFormatTextConfigUnionParam, bool) {
	switch {
	case rf.OfJSONSchema != nil:
		js := rf.OfJSONSchema.JSONSchema
		schema, ok := jsonSchemaObject(js.Schema)
		if !ok && js.Schema != nil {
			warnDropped("response_format.json_schema.schema", "responses", "schema is not a JSON object")
		}
		return responses.ResponseFormatTextConfigUnionParam{OfJSONSchema: &responses.ResponseFormatTextJSONSchemaConfigParam{
			Name:        js.Name,
			Schema:      schema,
			Strict:      js.Strict,
			Description: js.Description,
		}}, true
	case rf.OfJSONObject != nil:
		return responses.ResponseFormatTextConfigUnionParam{OfJSONObject: &shared.ResponseFormatJSONObjectParam{}}, true
	case rf.OfText != nil:
		// text is the Responses default; nothing to set.
		return responses.ResponseFormatTextConfigUnionParam{}, false
	}
	return responses.ResponseFormatTextConfigUnionParam{}, false
}

// responsesFormatToChat maps Responses' text.format to Chat's response_format.
func responsesFormatToChat(f responses.ResponseFormatTextConfigUnionParam) (openai.ChatCompletionNewParamsResponseFormatUnion, bool) {
	switch {
	case f.OfJSONSchema != nil:
		return openai.ChatCompletionNewParamsResponseFormatUnion{OfJSONSchema: &shared.ResponseFormatJSONSchemaParam{
			JSONSchema: shared.ResponseFormatJSONSchemaJSONSchemaParam{
				Name:        f.OfJSONSchema.Name,
				Schema:      f.OfJSONSchema.Schema,
				Strict:      f.OfJSONSchema.Strict,
				Description: f.OfJSONSchema.Description,
			},
		}}, true
	case f.OfJSONObject != nil:
		return openai.ChatCompletionNewParamsResponseFormatUnion{OfJSONObject: &shared.ResponseFormatJSONObjectParam{}}, true
	case f.OfText != nil:
		// text is the Chat default; nothing to set.
		return openai.ChatCompletionNewParamsResponseFormatUnion{}, false
	}
	return openai.ChatCompletionNewParamsResponseFormatUnion{}, false
}

// chatResponseFormatToGoogle sets Google's responseMimeType/responseSchema from
// Chat's response_format. Google expresses JSON mode as a MIME type plus an
// optional schema, not a format union.
func chatResponseFormatToGoogle(rf openai.ChatCompletionNewParamsResponseFormatUnion, config *genai.GenerateContentConfig) {
	switch {
	case rf.OfJSONObject != nil:
		config.ResponseMIMEType = "application/json"
	case rf.OfJSONSchema != nil:
		js := rf.OfJSONSchema.JSONSchema
		schema, ok := jsonSchemaToGenai(js.Schema)
		if !ok {
			warnDropped("response_format.json_schema.schema", "google", "schema could not be converted")
			if js.Schema == nil {
				config.ResponseMIMEType = "application/json"
			}
			return
		}
		config.ResponseMIMEType = "application/json"
		config.ResponseSchema = schema
	case rf.OfText != nil:
		// Google's default is text/plain; nothing to set.
	}
}

// googleResponseFormatToChat reads Google's responseMimeType/responseSchema into
// Chat's response_format.
func googleResponseFormatToChat(config *genai.GenerateContentConfig) (openai.ChatCompletionNewParamsResponseFormatUnion, bool) {
	if config == nil {
		return openai.ChatCompletionNewParamsResponseFormatUnion{}, false
	}
	switch strings.ToLower(config.ResponseMIMEType) {
	case "", "text/plain", "text/plain; charset=utf-8":
		return openai.ChatCompletionNewParamsResponseFormatUnion{}, false
	case "application/json":
		if config.ResponseSchema != nil {
			if schema, ok := genaiSchemaToJSONSchema(config.ResponseSchema); ok {
				name := config.ResponseSchema.Title
				if name == "" {
					name = "response"
				}
				return openai.ChatCompletionNewParamsResponseFormatUnion{OfJSONSchema: &shared.ResponseFormatJSONSchemaParam{
					JSONSchema: shared.ResponseFormatJSONSchemaJSONSchemaParam{
						Name:   name,
						Schema: schema,
					},
				}}, true
			}
			warnDropped("response_format.schema", "chat", "Google schema could not be converted; keeping JSON mode only")
		}
		return openai.ChatCompletionNewParamsResponseFormatUnion{OfJSONObject: &shared.ResponseFormatJSONObjectParam{}}, true
	default:
		warnDropped("responseMimeType", "chat", fmt.Sprintf("%q has no Chat equivalent", config.ResponseMIMEType))
		return openai.ChatCompletionNewParamsResponseFormatUnion{}, false
	}
}

// jsonSchemaObject returns v as a JSON object. A non-object schema is dropped.
func jsonSchemaObject(v any) (map[string]any, bool) {
	if v == nil {
		return nil, false
	}
	if m, ok := v.(map[string]any); ok {
		return m, true
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, false
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, false
	}
	return m, true
}

// jsonSchemaToGenai converts a JSON Schema object to genai.Schema, normalizing
// Google's uppercase type names. Returns false when the value is not an object
// or cannot be decoded.
func jsonSchemaToGenai(v any) (*genai.Schema, bool) {
	m, ok := jsonSchemaObject(v)
	if !ok {
		return nil, false
	}
	b, err := json.Marshal(m)
	if err != nil {
		return nil, false
	}
	var schema genai.Schema
	if err := json.Unmarshal(b, &schema); err != nil {
		return nil, false
	}
	NormalizeSchemaTypes(&schema)
	return &schema, true
}

// genaiSchemaToJSONSchema converts genai.Schema back to a JSON Schema object,
// normalizing Google's uppercase type names to lowercase.
func genaiSchemaToJSONSchema(schema *genai.Schema) (map[string]any, bool) {
	if schema == nil {
		return nil, false
	}
	b, err := json.Marshal(schema)
	if err != nil {
		return nil, false
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, false
	}
	lowercaseSchemaTypes(m)
	return m, true
}

// lowercaseSchemaTypes recursively lowercases "type" values in a JSON Schema
// object, undoing NormalizeSchemaTypes for a Google -> JSON Schema move.
func lowercaseSchemaTypes(schema map[string]any) {
	if schema == nil {
		return
	}
	if t, ok := schema["type"].(string); ok {
		schema["type"] = strings.ToLower(t)
	}
	if props, ok := schema["properties"].(map[string]any); ok {
		for _, prop := range props {
			if m, ok := prop.(map[string]any); ok {
				lowercaseSchemaTypes(m)
			}
		}
	}
	if items, ok := schema["items"].(map[string]any); ok {
		lowercaseSchemaTypes(items)
	}
	if anyOf, ok := schema["anyOf"].([]any); ok {
		for _, alt := range anyOf {
			if m, ok := alt.(map[string]any); ok {
				lowercaseSchemaTypes(m)
			}
		}
	}
}
