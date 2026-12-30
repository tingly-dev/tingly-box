package request

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/protocol/msgparam"
)

// TestConvertAnthropicV1ToBetaRequest_ToolResultContent guards against
// tool_result content being silently dropped when the v1 request is
// projected onto the Beta shape for smart-routing context extraction — the
// same class of defect as issue #1427, found in this sibling converter while
// fixing that issue (a prior hand-written field-by-field copy hardcoded the
// content to ""). The current implementation is a JSON round-trip, which is
// lossless by construction.
func TestConvertAnthropicV1ToBetaRequest_ToolResultContent(t *testing.T) {
	req := &anthropic.MessageNewParams{
		Model:     anthropic.Model("claude-3-5-sonnet-20241022"),
		MaxTokens: 1024,
		Messages: []anthropic.MessageParam{
			anthropic.NewUserMessage(anthropic.NewToolResultBlock("call_1", "The secret word is ZANZIBAR", false)),
		},
	}

	result := ConvertAnthropicV1ToBetaRequest(req)

	require.Len(t, result.Messages, 1)
	require.Len(t, msgparam.BetaContent(result.Messages[0]), 1)
	toolResult := msgparam.BetaContent(result.Messages[0])[0].OfToolResult
	require.NotNil(t, toolResult)
	require.Len(t, toolResult.Content, 1)
	assert.Equal(t, "The secret word is ZANZIBAR", toolResult.Content[0].OfText.Text)
}

// TestConvertAnthropicV1ToBetaRequest_ToolResultMultipleBlocksPreserved checks
// that a tool_result with several content blocks survives the round-trip as
// distinct blocks (the JSON round-trip preserves structure exactly, unlike a
// hand-written converter that might flatten/join them).
func TestConvertAnthropicV1ToBetaRequest_ToolResultMultipleBlocksPreserved(t *testing.T) {
	req := &anthropic.MessageNewParams{
		Model:     anthropic.Model("claude-3-5-sonnet-20241022"),
		MaxTokens: 1024,
		Messages: []anthropic.MessageParam{
			msgparam.New("user", []anthropic.ContentBlockParamUnion{
				{
					OfToolResult: &anthropic.ToolResultBlockParam{
						ToolUseID: "call_1",
						Content: []anthropic.ToolResultBlockParamContentUnion{
							{OfText: &anthropic.TextBlockParam{Text: "line one"}},
							{OfText: &anthropic.TextBlockParam{Text: "line two"}},
						},
					},
				},
			}),
		},
	}

	result := ConvertAnthropicV1ToBetaRequest(req)

	toolResult := msgparam.BetaContent(result.Messages[0])[0].OfToolResult
	require.NotNil(t, toolResult)
	require.Len(t, toolResult.Content, 2)
	assert.Equal(t, "line one", toolResult.Content[0].OfText.Text)
	assert.Equal(t, "line two", toolResult.Content[1].OfText.Text)
}

// TestConvertAnthropicV1ToBetaRequest_ImagePreserved guards against image
// content being dropped — the prior field-by-field converter created an
// empty BetaImageBlockParam with no Source at all, discarding the image
// entirely. The round-trip carries the real source through.
func TestConvertAnthropicV1ToBetaRequest_ImagePreserved(t *testing.T) {
	req := &anthropic.MessageNewParams{
		Model:     anthropic.Model("claude-3-5-sonnet-20241022"),
		MaxTokens: 1024,
		Messages: []anthropic.MessageParam{
			msgparam.New("user", []anthropic.ContentBlockParamUnion{
				{
					OfImage: &anthropic.ImageBlockParam{
						Source: anthropic.ImageBlockParamSourceUnion{
							OfBase64: &anthropic.Base64ImageSourceParam{
								Data:      "AAAA",
								MediaType: "image/png",
							},
						},
					},
				},
			}),
		},
	}

	result := ConvertAnthropicV1ToBetaRequest(req)

	image := msgparam.BetaContent(result.Messages[0])[0].OfImage
	require.NotNil(t, image)
	require.NotNil(t, image.Source.OfBase64)
	assert.Equal(t, "AAAA", image.Source.OfBase64.Data)
	assert.Equal(t, anthropic.BetaBase64ImageSourceMediaType("image/png"), image.Source.OfBase64.MediaType)
}

// TestConvertAnthropicV1ToBetaRequest_ModelAndThinking checks the scalar
// fields smart-routing context extraction reads survive the round-trip.
func TestConvertAnthropicV1ToBetaRequest_ModelAndThinking(t *testing.T) {
	req := &anthropic.MessageNewParams{
		Model:     anthropic.Model("claude-3-5-sonnet-20241022"),
		MaxTokens: 1024,
		Thinking: anthropic.ThinkingConfigParamUnion{
			OfEnabled: &anthropic.ThinkingConfigEnabledParam{BudgetTokens: 2048},
		},
		System: []anthropic.TextBlockParam{{Text: "You are a helpful assistant."}},
	}

	result := ConvertAnthropicV1ToBetaRequest(req)

	assert.Equal(t, anthropic.Model("claude-3-5-sonnet-20241022"), result.Model)
	assert.Equal(t, int64(1024), result.MaxTokens)
	require.NotNil(t, result.Thinking.OfEnabled)
	assert.Equal(t, int64(2048), result.Thinking.OfEnabled.BudgetTokens)
	require.Len(t, result.System, 1)
	assert.Equal(t, "You are a helpful assistant.", result.System[0].Text)
}

func TestConvertAnthropicV1ToBetaRequest_Nil(t *testing.T) {
	assert.Nil(t, ConvertAnthropicV1ToBetaRequest(nil))
}

func TestConvertAnthropicV1ToBetaRequestPreservesWireSubset(t *testing.T) {
	raw := []byte(`{
		"model":"claude-sonnet",
		"max_tokens":1024,
		"metadata":{"user_id":"user-1"},
		"system":[{"type":"text","text":"system","cache_control":{"type":"ephemeral"}}],
		"messages":[
			{"role":"user","content":[
				{"type":"text","text":"look"},
				{"type":"image","source":{"type":"base64","media_type":"image/png","data":"aGVsbG8="}}
			]},
			{"role":"assistant","content":[{"type":"tool_use","id":"tool-1","name":"lookup","input":{"city":"Paris"}}]},
			{"role":"user","content":[{"type":"tool_result","tool_use_id":"tool-1","content":[{"type":"text","text":"sunny"}]}]}
		],
		"tools":[{"name":"lookup","description":"weather lookup","input_schema":{"type":"object","properties":{"city":{"type":"string"}},"required":["city"]}}],
		"tool_choice":{"type":"tool","name":"lookup","disable_parallel_tool_use":true},
		"stop_sequences":["done"],
		"temperature":0.2,
		"top_k":20,
		"top_p":0.8,
		"thinking":{"type":"enabled","budget_tokens":256}
	}`)

	var v1 anthropic.MessageNewParams
	if err := json.Unmarshal(raw, &v1); err != nil {
		t.Fatalf("decode v1 request: %v", err)
	}
	beta, err := ConvertAnthropicV1ToBetaRequestWithError(&v1)
	if err != nil {
		t.Fatalf("ConvertAnthropicV1ToBetaRequestWithError() error = %v", err)
	}

	want := decodeJSONObject(t, mustMarshalJSON(t, &v1))
	got := decodeJSONObject(t, mustMarshalJSON(t, beta))
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Beta wire request differs from v1 subset\n got: %#v\nwant: %#v", got, want)
	}
}

func TestConvertAnthropicV1ToBetaRequestNil(t *testing.T) {
	if got := ConvertAnthropicV1ToBetaRequest(nil); got != nil {
		t.Fatalf("ConvertAnthropicV1ToBetaRequest(nil) = %#v, want nil", got)
	}
	got, err := ConvertAnthropicV1ToBetaRequestWithError(nil)
	if err != nil || got != nil {
		t.Fatalf("ConvertAnthropicV1ToBetaRequestWithError(nil) = %#v, %v", got, err)
	}
}

func mustMarshalJSON(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("json.Marshal(%T): %v", value, err)
	}
	return data
}

func decodeJSONObject(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var value map[string]any
	if err := json.Unmarshal(data, &value); err != nil {
		t.Fatalf("decode JSON object: %v", err)
	}
	return value
}

// The proxy decodes inbound requests through protocol's wrapper, which restores
// the sampling fields the v2 SDK drops; the v1<->beta converters must carry
// them across the projection.
func TestConvertAnthropicV1ToBetaRequestKeepsSampling(t *testing.T) {
	raw := []byte(`{"model":"claude-sonnet","max_tokens":8,
		"messages":[{"role":"user","content":[{"type":"text","text":"hi"}]}],
		"temperature":0.2,"top_p":0.8,"top_k":20}`)
	var v1 protocol.AnthropicMessagesRequest
	require.NoError(t, json.Unmarshal(raw, &v1))
	beta, err := ConvertAnthropicV1ToBetaRequestWithError(v1.MessageNewParams)
	require.NoError(t, err)
	out, err := json.Marshal(beta)
	require.NoError(t, err)
	assert.Equal(t, 0.2, gjson.GetBytes(out, "temperature").Float())
	assert.Equal(t, 0.8, gjson.GetBytes(out, "top_p").Float())
	assert.Equal(t, int64(20), gjson.GetBytes(out, "top_k").Int())
}

func TestConvertAnthropicBetaToV1RequestKeepsSampling(t *testing.T) {
	raw := []byte(`{"model":"claude-sonnet","max_tokens":8,
		"messages":[{"role":"user","content":[{"type":"text","text":"hi"}]}],
		"temperature":0.3,"top_p":0.7,"top_k":10}`)
	var beta protocol.AnthropicBetaMessagesRequest
	require.NoError(t, json.Unmarshal(raw, &beta))
	v1, err := ConvertAnthropicBetaToV1Request(beta.BetaMessageNewParams)
	require.NoError(t, err)
	out, err := json.Marshal(v1)
	require.NoError(t, err)
	assert.Equal(t, 0.3, gjson.GetBytes(out, "temperature").Float())
	assert.Equal(t, 0.7, gjson.GetBytes(out, "top_p").Float())
	assert.Equal(t, int64(10), gjson.GetBytes(out, "top_k").Int())
}
