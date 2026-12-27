package ops

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/openai/openai-go/v4"
)

var updateGolden = flag.Bool("update", false, "rewrite testdata golden files from the current output")

// The cursor_compat goldens compare exact bytes of json.Marshal(req), not
// canonical JSON. The marshaled request is what goes upstream, and providers
// can care about field presence and shape (an omitted "content" vs
// "content":null vs "content":"", an extra field kept or dropped). Byte
// equality catches all of these; canonical JSON would hide presence/null
// differences behind a normalising decoder. The SDK marshals param structs in
// struct-field order, so exact bytes are deterministic and not brittle.
//
// Inputs are JSON request bodies decoded into ChatCompletionNewParams, the way
// the gateway receives them, so union variants and extra fields are populated
// as in production.
var cursorCompatGoldenCases = []struct {
	name string
	body string
}{
	{"string_content_all_roles", `{"model":"m","messages":[
		{"role":"system","content":"sys"},
		{"role":"developer","content":"dev"},
		{"role":"user","content":"hi","name":"bob"},
		{"role":"assistant","content":"hello"},
		{"role":"tool","tool_call_id":"c1","content":"result"},
		{"role":"function","name":"f","content":"fn"}]}`},
	{"user_text_parts", `{"model":"m","messages":[
		{"role":"user","content":[{"type":"text","text":"hello"},{"type":"text","text":"  "},{"type":"text","text":"world"}]}]}`},
	{"user_text_and_image", `{"model":"m","messages":[
		{"role":"user","content":[{"type":"text","text":"look"},{"type":"image_url","image_url":{"url":"data:image/png;base64,AAAA","detail":"low"}}]}]}`},
	{"user_image_only", `{"model":"m","messages":[
		{"role":"user","content":[{"type":"image_url","image_url":{"url":"https://x/y.png"}}]}]}`},
	{"user_file_and_audio", `{"model":"m","messages":[
		{"role":"user","content":[{"type":"file","file":{"file_id":"f1"}},{"type":"input_audio","input_audio":{"data":"AAAA","format":"wav"}},{"type":"text","text":"t"}]}]}`},
	{"user_unknown_part_types", `{"model":"m","messages":[
		{"role":"user","content":[{"type":"input_text","text":"it"},{"type":"mystery","content":"mc"},{"type":"text","text":"t"},"bare"]}]}`},
	// Parts the SDK has no variant for but keeps as raw JSON (unlike a bare
	// string part, which makes it drop the whole array, as above).
	{"user_unregistered_text_parts", `{"model":"m","messages":[
		{"role":"user","content":[{"type":"input_text","text":"it"},{"type":"mystery","content":"mc"},{"type":"text","text":"t"},{"type":"other","x":1}]}]}`},
	{"system_developer_unregistered_parts", `{"model":"m","messages":[
		{"role":"system","content":[{"type":"input_text","text":"s1"},{"type":"text","text":"s2"}]},
		{"role":"developer","content":[{"type":"mystery","content":"d1"}]}]}`},
	{"assistant_tool_unregistered_parts", `{"model":"m","messages":[
		{"role":"assistant","content":[{"type":"output_text","text":"a1"},{"type":"refusal","refusal":"no"}]},
		{"role":"tool","tool_call_id":"c1","content":[{"type":"input_text","text":"r1"},{"type":"image_url","image_url":{"url":"https://x/y.png"}}]}]}`},
	{"tool_parts_with_image", `{"model":"m","messages":[
		{"role":"tool","tool_call_id":"c1","content":[{"type":"text","text":"r"},{"type":"image_url","image_url":{"url":"https://x/y.png"}}]}]}`},
	{"user_empty_array", `{"model":"m","messages":[{"role":"user","content":[]}]}`},
	{"user_text_part_extra_field", `{"model":"m","messages":[
		{"role":"user","content":[{"type":"text","text":"cached","cache_control":{"type":"ephemeral"}}]}]}`},
	{"message_extra_field_with_array", `{"model":"m","messages":[
		{"role":"user","name":"bob","cache_control":{"type":"ephemeral"},"content":[{"type":"text","text":"a"}]}]}`},
	{"message_extra_field_with_string", `{"model":"m","messages":[
		{"role":"user","cache_control":{"type":"ephemeral"},"content":"a"}]}`},
	{"system_developer_tool_parts", `{"model":"m","messages":[
		{"role":"system","content":[{"type":"text","text":"s1"},{"type":"text","text":"s2"}]},
		{"role":"developer","content":[{"type":"text","text":"d1"}]},
		{"role":"tool","tool_call_id":"c1","content":[{"type":"text","text":"r1"},{"type":"text","text":"r2"}]}]}`},
	{"assistant_text_and_refusal", `{"model":"m","messages":[
		{"role":"assistant","content":[{"type":"text","text":"ok"},{"type":"refusal","refusal":"no"}]}]}`},
	{"assistant_refusal_only", `{"model":"m","messages":[
		{"role":"assistant","content":[{"type":"refusal","refusal":"no"}]}]}`},
	{"assistant_tool_calls_no_content", `{"model":"m","messages":[
		{"role":"assistant","tool_calls":[{"id":"c1","type":"function","function":{"name":"f","arguments":"{}"}}]},
		{"role":"assistant","content":null,"tool_calls":[{"id":"c2","type":"function","function":{"name":"g","arguments":"{\"a\":1}"}}]},
		{"role":"tool","tool_call_id":"c1","content":"r"}]}`},
	{"assistant_parts_with_tool_calls", `{"model":"m","messages":[
		{"role":"assistant","content":[{"type":"text","text":"calling"}],"tool_calls":[{"id":"c1","type":"function","function":{"name":"f","arguments":"{}"}}]}]}`},
	{"full_request_mixed", `{"model":"gpt-x","stream":true,"temperature":0.2,"max_tokens":100,
		"tools":[{"type":"function","function":{"name":"f","description":"d","parameters":{"type":"object","properties":{"a":{"type":"string"}}}}}],
		"tool_choice":"auto","metadata":{"k":"v"},"x_extra":{"y":1},
		"messages":[
		{"role":"system","content":"sys"},
		{"role":"user","content":[{"type":"text","text":"q1"},{"type":"image_url","image_url":{"url":"https://x/y.png"}}]},
		{"role":"assistant","content":"a1"},
		{"role":"user","content":"q2"}]}`},
}

func decodeChatRequest(t testing.TB, body string) *openai.ChatCompletionNewParams {
	t.Helper()
	var req openai.ChatCompletionNewParams
	if err := json.Unmarshal([]byte(body), &req); err != nil {
		t.Fatalf("decode request: %v", err)
	}
	return &req
}

func TestApplyCursorCompatContentNormalization_Golden(t *testing.T) {
	for _, tc := range cursorCompatGoldenCases {
		t.Run(tc.name, func(t *testing.T) {
			req := decodeChatRequest(t, tc.body)
			ApplyCursorCompatContentNormalization(req)
			got, err := json.Marshal(req)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			path := filepath.Join("testdata", "cursor_compat", tc.name+".golden.json")
			if *updateGolden {
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, append(got, '\n'), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read golden (run with -update to create): %v", err)
			}
			want = bytes.TrimSuffix(want, []byte("\n"))
			if !bytes.Equal(got, want) {
				t.Errorf("output differs from %s\n got: %s\nwant: %s", path, got, want)
			}
		})
	}
}

// cursorCompatBenchBody builds a Cursor-like conversation: n turns, mostly
// string content, every fourth user turn a text+image array, with long text.
func cursorCompatBenchBody(n int, textLen int) string {
	text := strings.Repeat("lorem ipsum dolor sit amet ", textLen/27+1)[:textLen]
	quoted, _ := json.Marshal(text)
	var sb strings.Builder
	sb.WriteString(`{"model":"m","messages":[{"role":"system","content":`)
	sb.Write(quoted)
	sb.WriteString(`}`)
	for i := 0; i < n; i++ {
		if i%4 == 0 {
			fmt.Fprintf(&sb, `,{"role":"user","content":[{"type":"text","text":%s},{"type":"image_url","image_url":{"url":"https://x/%d.png"}}]}`, quoted, i)
		} else {
			fmt.Fprintf(&sb, `,{"role":"user","content":%s}`, quoted)
		}
		fmt.Fprintf(&sb, `,{"role":"assistant","content":%s}`, quoted)
	}
	sb.WriteString(`]}`)
	return sb.String()
}

func BenchmarkApplyCursorCompatContentNormalization(b *testing.B) {
	for _, size := range []struct {
		name          string
		turns, textSz int
	}{
		{"turns=20/text=1KB", 20, 1 << 10},
		{"turns=200/text=4KB", 200, 4 << 10},
	} {
		b.Run(size.name, func(b *testing.B) {
			body := cursorCompatBenchBody(size.turns, size.textSz)
			orig := decodeChatRequest(b, body)
			b.ReportAllocs()
			b.SetBytes(int64(len(body)))
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				// The transform mutates the request, so each iteration gets a
				// copy. The copy is shallow per message (O(messages), no
				// content bytes) and is part of the timed loop for both the
				// old and new implementation.
				req := cloneMessagesForBench(orig)
				ApplyCursorCompatContentNormalization(req)
			}
		})
	}
}

// cloneMessagesForBench copies the message slice and each message's variant
// struct, so writes to a message's content fields or slot do not reach orig.
func cloneMessagesForBench(orig *openai.ChatCompletionNewParams) *openai.ChatCompletionNewParams {
	req := *orig
	req.Messages = make([]openai.ChatCompletionMessageParamUnion, len(orig.Messages))
	for i, m := range orig.Messages {
		switch {
		case m.OfSystem != nil:
			v := *m.OfSystem
			m.OfSystem = &v
		case m.OfUser != nil:
			v := *m.OfUser
			m.OfUser = &v
		case m.OfAssistant != nil:
			v := *m.OfAssistant
			m.OfAssistant = &v
		}
		req.Messages[i] = m
	}
	return &req
}
