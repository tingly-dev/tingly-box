package request

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/packages/param"
	"github.com/stretchr/testify/require"
)

// Beta-wire requests for the downgrade. fast says whether copyBetaToV1 is
// expected to take the request; the rest must fall back to the JSON round
// trip. Either way the result must match the round trip byte for byte.
var betaDowngradeCorpus = []struct {
	name string
	body string
	fast bool
}{
	{"text", `{"model":"m","max_tokens":64,"messages":[{"role":"user","content":"hi"}]}`, true},

	{"system_sampling_metadata", `{"model":"m","max_tokens":64,"temperature":0.2,"top_p":0.9,"top_k":40,
		"stop_sequences":["END"],"metadata":{"user_id":"u-1"},"service_tier":"auto",
		"system":[{"type":"text","text":"sys","cache_control":{"type":"ephemeral","ttl":"1h"}}],
		"messages":[{"role":"user","content":[{"type":"text","text":"hi","cache_control":{"type":"ephemeral"}}]}]}`, true},

	{"images", `{"model":"m","max_tokens":64,"messages":[{"role":"user","content":[
		{"type":"image","source":{"type":"base64","media_type":"image/png","data":"iVBORw0KGgo="}},
		{"type":"image","source":{"type":"url","url":"https://example.com/a.png"},"cache_control":{"type":"ephemeral"}},
		{"type":"text","text":"describe"}]}]}`, true},

	{"documents_and_citations", `{"model":"m","max_tokens":64,"messages":[
		{"role":"user","content":[
			{"type":"document","source":{"type":"base64","media_type":"application/pdf","data":"JVBERi0="},"title":"t","context":"c","citations":{"enabled":true}},
			{"type":"document","source":{"type":"text","media_type":"text/plain","data":"plain body"}},
			{"type":"document","source":{"type":"url","url":"https://example.com/a.pdf"}},
			{"type":"text","text":"summarize"}]},
		{"role":"assistant","content":[{"type":"text","text":"it says","citations":[
			{"type":"char_location","cited_text":"plain","document_index":1,"document_title":"d","start_char_index":0,"end_char_index":5}]}]},
		{"role":"user","content":"more"}]}`, true},

	{"tools_and_choice", `{"model":"m","max_tokens":64,
		"tools":[
			{"name":"Bash","description":"run","input_schema":{"type":"object","properties":{"command":{"type":"string"},"timeout":{"type":"number"}},"required":["command"],"additionalProperties":false,"$schema":"http://json-schema.org/draft-07/schema#"}},
			{"name":"get_weather","description":"w","input_schema":{"type":"object","properties":{"location":{"type":"string"}}},"cache_control":{"type":"ephemeral"}},
			{"type":"web_search_20250305","name":"web_search","max_uses":3,"allowed_domains":["example.com"]},
			{"type":"bash_20250124","name":"bash"},
			{"type":"text_editor_20250728","name":"str_replace_based_edit_tool"}],
		"tool_choice":{"type":"tool","name":"get_weather","disable_parallel_tool_use":true},
		"messages":[{"role":"user","content":"weather?"}]}`, true},

	{"tool_round_trip", `{"model":"m","max_tokens":64,"tool_choice":{"type":"auto"},"messages":[
		{"role":"user","content":"weather in Paris?"},
		{"role":"assistant","content":[{"type":"text","text":"checking"},{"type":"tool_use","id":"toolu_1","name":"get_weather","input":{"location":"Paris","days":[1,2],"opts":{"metric":true,"n":null}}}]},
		{"role":"user","content":[
			{"type":"tool_result","tool_use_id":"toolu_1","content":"18C"},
			{"type":"tool_result","tool_use_id":"toolu_2","is_error":true,"cache_control":{"type":"ephemeral"},"content":[
				{"type":"text","text":"failed"},
				{"type":"image","source":{"type":"base64","media_type":"image/png","data":"iVBORw0KGgo="}}]}]}]}`, true},

	{"server_tool_blocks", `{"model":"m","max_tokens":64,"messages":[
		{"role":"user","content":"search"},
		{"role":"assistant","content":[
			{"type":"server_tool_use","id":"srvtoolu_1","name":"web_search","input":{"query":"q"}},
			{"type":"web_search_tool_result","tool_use_id":"srvtoolu_1","content":[
				{"type":"web_search_result","url":"https://example.com","title":"t","encrypted_content":"enc","page_age":"1d"}]},
			{"type":"text","text":"found"}]},
		{"role":"user","content":"thanks"}]}`, true},

	{"thinking", `{"model":"m","max_tokens":2048,"thinking":{"type":"enabled","budget_tokens":1024},"messages":[
		{"role":"user","content":"think"},
		{"role":"assistant","content":[
			{"type":"thinking","thinking":"hmm","signature":"sig=="},
			{"type":"redacted_thinking","data":"opaque"},
			{"type":"text","text":"answer"}]},
		{"role":"user","content":"again"}]}`, true},

	{"thinking_adaptive", `{"model":"m","max_tokens":2048,"thinking":{"type":"adaptive"},"messages":[{"role":"user","content":"hi"}]}`, true},

	{"thinking_disabled", `{"model":"m","max_tokens":64,"thinking":{"type":"disabled"},"messages":[{"role":"user","content":"hi"}]}`, true},

	{"explicit_nulls", `{"model":"m","max_tokens":64,"temperature":null,"messages":[{"role":"user","content":"hi"}]}`, true},

	// Fields V1 gained after Beta: no longer Beta-only, so they copy.
	{"container", `{"model":"m","max_tokens":64,"container":"c-1","messages":[{"role":"user","content":[
		{"type":"container_upload","file_id":"f-1"},{"type":"text","text":"hi"}]}]}`, true},
	{"file_image_source", `{"model":"m","max_tokens":64,"messages":[{"role":"user","content":[
		{"type":"image","source":{"type":"file","file_id":"f-1"}}]}]}`, true},
	{"code_execution_tool_and_defer_loading", `{"model":"m","max_tokens":64,"tools":[
		{"type":"code_execution_20250825","name":"code_execution"},
		{"name":"t","input_schema":{"type":"object"},"defer_loading":true}],
		"messages":[{"role":"user","content":"hi"}]}`, true},

	// Beta-only content: the round trip refuses what is top level and drops
	// or reinterprets what is nested. The fast path hands the request to it,
	// or for a union value without a fixed discriminator (tools), round-trips
	// just that value.
	{"beta_only_mcp_servers", `{"model":"m","max_tokens":64,
		"messages":[{"role":"user","content":"hi"}],
		"mcp_servers":[{"type":"url","name":"s","url":"https://example.com/mcp"}]}`, false},
	{"beta_only_context_management", `{"model":"m","max_tokens":64,"context_management":{"edits":[{"type":"clear_tool_uses_20250919"}]},"messages":[{"role":"user","content":"hi"}]}`, false},
	{"beta_only_mcp_blocks", `{"model":"m","max_tokens":64,"messages":[
		{"role":"user","content":"go"},
		{"role":"assistant","content":[{"type":"mcp_tool_use","id":"m1","name":"n","server_name":"s","input":{}}]},
		{"role":"user","content":[{"type":"mcp_tool_result","tool_use_id":"m1","content":"ok"}]}]}`, false},
	{"beta_only_tool", `{"model":"m","max_tokens":64,"tools":[{"type":"computer_20250124","name":"computer","display_width_px":1024,"display_height_px":768}],
		"messages":[{"role":"user","content":"hi"}]}`, true},
	{"beta_only_tool_unknown_type", `{"model":"m","max_tokens":64,"tools":[{"type":"000"}],"messages":[{"role":"user","content":"hi"}]}`, true},
	{"custom_tool_without_schema", `{"model":"m","max_tokens":64,"tools":[{"name":"0","input_schema":""}],"messages":[{"role":"user","content":"hi"}]}`, true},
	{"invalid_utf8", "{\"model\":\"m\",\"max_tokens\":64,\"messages\":[{\"role\":\"user\",\"content\":[{\"type\":\"text\",\"text\":\"a\xffb\"}]}]}", false},
	{"schema_empty_extra_key", `{"model":"m","max_tokens":64,"tools":[{"name":"t","input_schema":{"type":"object","":""}}],"messages":[{"role":"user","content":"hi"}]}`, false},
}

// assertSameDowngrade checks the public conversion against the JSON round
// trip: the same error, or the same wire bytes.
func assertSameDowngrade(t *testing.T, beta *anthropic.BetaMessageNewParams) *anthropic.MessageNewParams {
	t.Helper()
	want, wantErr := convertAnthropicBetaToV1RequestJSON(beta)
	got, gotErr := ConvertAnthropicBetaToV1Request(beta)
	if wantErr != nil {
		require.EqualError(t, gotErr, wantErr.Error())
		require.Nil(t, got)
		return nil
	}
	require.NoError(t, gotErr)
	wantWire, err := json.Marshal(want)
	require.NoError(t, err)
	gotWire, err := json.Marshal(got)
	require.NoError(t, err)
	require.Equal(t, string(wantWire), string(gotWire))
	return got
}

func betaAssistant(blocks ...anthropic.BetaContentBlockParamUnion) anthropic.BetaMessageParam {
	return anthropic.BetaMessageParam{Role: anthropic.BetaMessageParamRoleAssistant, Content: blocks}
}

func takesFastPath(beta *anthropic.BetaMessageNewParams) bool {
	var v1 anthropic.MessageNewParams
	return copyBetaToV1(reflect.ValueOf(&v1).Elem(), reflect.ValueOf(beta).Elem())
}

func TestAnthropicBetaToV1CopyMatchesRoundTrip(t *testing.T) {
	for _, tc := range betaDowngradeCorpus {
		t.Run(tc.name, func(t *testing.T) {
			var beta anthropic.BetaMessageNewParams
			require.NoError(t, json.Unmarshal([]byte(tc.body), &beta))
			assertSameDowngrade(t, &beta)
			require.Equal(t, tc.fast, takesFastPath(&beta), "fast path")
		})
	}
	// The V1 corpus, upgraded the way the client edge does it.
	for name, raw := range v1WireCorpus {
		t.Run("v1/"+name, func(t *testing.T) {
			var v1 anthropic.MessageNewParams
			require.NoError(t, json.Unmarshal([]byte(raw), &v1))
			beta, err := ConvertAnthropicV1ToBetaRequestWithError(&v1)
			require.NoError(t, err)
			assertSameDowngrade(t, beta)
			require.True(t, takesFastPath(beta), "fast path")
		})
	}
}

// Requests built in Go rather than decoded: param metadata, null sentinels
// and non-JSON values must reach the same wire either way.
func TestAnthropicBetaToV1CopyMatchesRoundTripForBuiltRequests(t *testing.T) {
	base := func() anthropic.BetaMessageNewParams {
		return anthropic.BetaMessageNewParams{
			Model:     "m",
			MaxTokens: 64,
			Messages:  []anthropic.BetaMessageParam{anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock("hi"))},
		}
	}
	omitBudget := func(r *anthropic.BetaMessageNewParams) {
		r.Thinking = anthropic.BetaThinkingConfigParamOfEnabled(1024)
		r.Thinking.OfEnabled.SetExtraFields(map[string]any{"budget_tokens": param.Omit})
	}
	cases := []struct {
		name  string
		build func(*anthropic.BetaMessageNewParams)
		fast  bool
	}{
		{"plain", func(*anthropic.BetaMessageNewParams) {}, true},
		{"omitted_thinking_budget", omitBudget, true},
		{"extra_field", func(r *anthropic.BetaMessageNewParams) {
			r.Metadata.SetExtraFields(map[string]any{"user_id": "x"})
		}, false},
		{"override", func(r *anthropic.BetaMessageNewParams) {
			r.Metadata = param.Override[anthropic.BetaMetadataParam](json.RawMessage(`{"user_id":"o"}`))
		}, false},
		{"null_struct", func(r *anthropic.BetaMessageNewParams) {
			r.Metadata = param.NullStruct[anthropic.BetaMetadataParam]()
		}, false},
		{"null_slice", func(r *anthropic.BetaMessageNewParams) {
			r.StopSequences = param.NullSlice[[]string]()
		}, false},
		{"empty_slice", func(r *anthropic.BetaMessageNewParams) { r.StopSequences = []string{} }, false},
		{"null_opt", func(r *anthropic.BetaMessageNewParams) { r.TopK = param.Null[int64]() }, true},
		{"struct_tool_input", func(r *anthropic.BetaMessageNewParams) {
			r.Messages = append(r.Messages, betaAssistant(
				anthropic.NewBetaToolUseBlock("toolu_1", struct {
					Location string `json:"location"`
				}{"Paris"}, "get_weather")))
		}, false},
		{"int_tool_input", func(r *anthropic.BetaMessageNewParams) {
			r.Messages = append(r.Messages, betaAssistant(
				anthropic.NewBetaToolUseBlock("toolu_1", map[string]any{"n": 3}, "count")))
		}, false},
		{"nan_temperature", func(r *anthropic.BetaMessageNewParams) { r.Temperature = param.NewOpt(math.NaN()) }, false},
		{"two_union_variants", func(r *anthropic.BetaMessageNewParams) {
			r.Messages[0].Content[0].OfImage = &anthropic.BetaImageBlockParam{
				Source: anthropic.BetaImageBlockParamSourceUnion{OfURL: &anthropic.BetaURLImageSourceParam{URL: "https://example.com/a.png"}},
			}
		}, false},
		{"schema_extra_key_names_a_field", func(r *anthropic.BetaMessageNewParams) {
			r.Tools = []anthropic.BetaToolUnionParam{{OfTool: &anthropic.BetaToolParam{
				Name: "t",
				InputSchema: anthropic.BetaToolInputSchemaParam{
					Properties:  map[string]any{"a": map[string]any{"type": "string"}},
					ExtraFields: map[string]any{"required": []any{"a"}, "additionalProperties": false},
				},
			}}}
		}, true},
		{"betas_header", func(r *anthropic.BetaMessageNewParams) {
			r.Betas = []anthropic.AnthropicBeta{anthropic.AnthropicBetaMCPClient2025_04_04}
		}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			beta := base()
			tc.build(&beta)
			if len(beta.Betas) > 0 {
				_, err := ConvertAnthropicBetaToV1Request(&beta)
				require.ErrorContains(t, err, "anthropic-beta")
				return
			}
			assertSameDowngrade(t, &beta)
			require.Equal(t, tc.fast, takesFastPath(&beta), "fast path")
		})
	}
}

// The copy shares strings and JSON leaves but not the structure, so editing
// the V1 request (as rules do downstream) leaves the Beta request alone.
func TestAnthropicBetaToV1CopyIsIndependent(t *testing.T) {
	beta := benchmarkBetaRequest(1, 1<<10)
	before, err := json.Marshal(beta)
	require.NoError(t, err)
	v1, err := ConvertAnthropicBetaToV1Request(beta)
	require.NoError(t, err)
	v1.Messages[0].Content[0].OfText.Text = "changed"
	v1.Messages = append(v1.Messages[:1], v1.Messages[2:]...)
	v1.Tools[0].OfTool.Name = "changed"
	v1.System[0].Text = "changed"
	after, err := json.Marshal(beta)
	require.NoError(t, err)
	require.Equal(t, string(before), string(after))
}

// benchmarkBetaRequest builds a Claude Code-shaped request: a system prompt,
// a tool list with JSON Schemas, and turns of tool use whose results carry
// text and a base64 image of imageBytes.
func benchmarkBetaRequest(turns, imageBytes int) *anthropic.BetaMessageNewParams {
	var body strings.Builder
	body.WriteString(`{"model":"claude-sonnet-4-5","max_tokens":32000,`)
	body.WriteString(`"thinking":{"type":"enabled","budget_tokens":16000},"metadata":{"user_id":"u"},`)
	body.WriteString(`"system":[{"type":"text","text":"You are Claude Code."},{"type":"text","text":` +
		fmt.Sprintf("%q", strings.Repeat("Follow the rules. ", 400)) + `,"cache_control":{"type":"ephemeral"}}],`)
	body.WriteString(`"tools":[`)
	for i := range 20 {
		if i > 0 {
			body.WriteByte(',')
		}
		fmt.Fprintf(&body, `{"name":"Tool%d","description":%q,"input_schema":{"type":"object","properties":{"path":{"type":"string","description":"file path"},"limit":{"type":"number"},"flags":{"type":"array","items":{"type":"string"}}},"required":["path"],"additionalProperties":false,"$schema":"http://json-schema.org/draft-07/schema#"}}`,
			i, strings.Repeat("Does a thing. ", 40))
	}
	body.WriteString(`],"messages":[{"role":"user","content":[{"type":"text","text":"start"}]}`)
	image := base64.StdEncoding.EncodeToString(make([]byte, imageBytes*3/4))
	for i := range turns {
		fmt.Fprintf(&body, `,{"role":"assistant","content":[{"type":"thinking","thinking":%q,"signature":"c2ln"},{"type":"text","text":"Reading."},{"type":"tool_use","id":"toolu_%d","name":"Tool1","input":{"path":"/src/file%d.go","limit":200}}]}`,
			strings.Repeat("Let me think. ", 20), i, i)
		fmt.Fprintf(&body, `,{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_%d","content":[{"type":"text","text":%q}`,
			i, strings.Repeat("package main // source line\n", 60))
		if i == turns-1 {
			fmt.Fprintf(&body, `,{"type":"image","source":{"type":"base64","media_type":"image/png","data":%q}}`, image)
		}
		body.WriteString(`]}]}`)
	}
	body.WriteString(`]}`)
	var beta anthropic.BetaMessageNewParams
	if err := json.Unmarshal([]byte(body.String()), &beta); err != nil {
		panic(err)
	}
	return &beta
}

func TestAnthropicBetaToV1CopyMatchesRoundTripOnLargeRequest(t *testing.T) {
	beta := benchmarkBetaRequest(40, 896<<10)
	require.True(t, takesFastPath(beta))
	assertSameDowngrade(t, beta)
}

// ~1 MB request: 40 tool turns and an image of 896 KB base64.
func BenchmarkConvertAnthropicBetaToV1Request(b *testing.B) {
	beta := benchmarkBetaRequest(40, 896<<10)
	raw, _ := json.Marshal(beta)
	b.Logf("request wire size: %d bytes", len(raw))
	b.Run("copy", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := ConvertAnthropicBetaToV1Request(beta); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("json_round_trip", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := convertAnthropicBetaToV1RequestJSON(beta); err != nil {
				b.Fatal(err)
			}
		}
	})
}

// The union rule rests on unionDiscriminator agreeing with the SDK decoder:
// for every V1 union a request can hold, each discriminator value it maps
// must make the real decoder pick that same variant. This walks the types,
// so an SDK bump that changes how a union decodes fails here.
func TestUnionDiscriminatorMatchesSDKDecoder(t *testing.T) {
	seen := map[reflect.Type]bool{}
	unions := 0
	var walk func(reflect.Type)
	walk = func(typ reflect.Type) {
		for typ.Kind() == reflect.Pointer || typ.Kind() == reflect.Slice || typ.Kind() == reflect.Map {
			typ = typ.Elem()
		}
		if typ.Kind() != reflect.Struct || seen[typ] {
			return
		}
		seen[typ] = true
		isUnion := false
		for i := range typ.NumField() {
			f := typ.Field(i)
			if f.Anonymous && f.Type == apiUnionType {
				isUnion = true
			}
			if f.IsExported() {
				walk(f.Type)
			}
		}
		if !isUnion {
			return
		}
		key, index := unionDiscriminator(typ)
		if key == "" {
			return
		}
		unions++
		for value, j := range index {
			u := reflect.New(typ)
			raw, err := json.Marshal(map[string]string{key: value})
			require.NoError(t, err)
			_ = json.Unmarshal(raw, u.Interface())
			for i := range typ.NumField() {
				f := typ.Field(i)
				if !f.IsExported() {
					continue
				}
				require.Equal(t, i == j, !u.Elem().Field(i).IsZero(),
					"%s: %s=%q should decode into %s, %s is set", typ.Name(), key, value, typ.Field(j).Name, f.Name)
			}
		}
	}
	walk(reflect.TypeFor[anthropic.MessageNewParams]())
	require.Greater(t, unions, 10)
}

// Any request the Beta SDK decodes must downgrade exactly as the round trip
// does. testdata/fuzz holds the inputs that once broke this: invalid UTF-8,
// a custom tool without input_schema, an empty schema key, a Beta tool with
// an unknown type.
//
//	go test -run XXX -fuzz FuzzAnthropicBetaToV1Copy ./internal/protocol/request/
func FuzzAnthropicBetaToV1Copy(f *testing.F) {
	for _, tc := range betaDowngradeCorpus {
		f.Add([]byte(tc.body))
	}
	for _, raw := range v1WireCorpus {
		f.Add([]byte(raw))
	}
	f.Fuzz(func(t *testing.T, body []byte) {
		var beta anthropic.BetaMessageNewParams
		if json.Unmarshal(body, &beta) != nil {
			return
		}
		assertSameDowngrade(t, &beta)
	})
}
