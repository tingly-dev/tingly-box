package protocol

import (
	"encoding/json"
	"testing"
)

// The SDK's content-part unions drop a message's whole content array when one
// element is not an object (a bare string part), and keep Responses-style
// input_text/output_text parts only as raw JSON no typed converter can read.
// OpenAIChatCompletionRequest must not lose content either way.
func TestOpenAIChatCompletionRequestKeepsNonStandardContentParts(t *testing.T) {
	cases := []struct {
		name, in, want string
	}{
		{
			name: "user mixed unknown parts",
			in: `{"model":"m","messages":[{"role":"user","content":[` +
				`{"type":"input_text","text":"it"},{"type":"mystery","content":"mc"},{"type":"text","text":"t"},"bare"]}]}`,
			want: `{"messages":[{"content":[{"text":"it","type":"text"},{"type":"mystery","content":"mc"},` +
				`{"text":"t","type":"text"},{"text":"bare","type":"text"}],"role":"user"}],"model":"m"}`,
		},
		{
			name: "bare string parts on every role",
			in: `{"model":"m","messages":[` +
				`{"role":"system","content":["s"]},` +
				`{"role":"user","content":["a","b"]},` +
				`{"role":"assistant","content":["c"]},` +
				`{"role":"tool","tool_call_id":"x","content":["d"]}]}`,
			want: `{"messages":[` +
				`{"content":[{"text":"s","type":"text"}],"role":"system"},` +
				`{"content":[{"text":"a","type":"text"},{"text":"b","type":"text"}],"role":"user"},` +
				`{"content":[{"text":"c","type":"text"}],"role":"assistant"},` +
				`{"content":[{"text":"d","type":"text"}],"tool_call_id":"x","role":"tool"}],"model":"m"}`,
		},
		{
			name: "input_text and output_text keep text and prompt_cache_breakpoint",
			in: `{"model":"m","messages":[` +
				`{"role":"user","content":[{"type":"input_text","text":"q","prompt_cache_breakpoint":{"ttl":"1h"}}]},` +
				`{"role":"assistant","content":[{"type":"output_text","text":"a","annotations":[]}]}]}`,
			want: `{"messages":[` +
				`{"content":[{"text":"q","prompt_cache_breakpoint":{"ttl":"1h","mode":"explicit"},"type":"text"}],"role":"user"},` +
				`{"content":[{"text":"a","type":"text"}],"role":"assistant"}],"model":"m"}`,
		},
		{
			name: "standard request unchanged",
			in:   `{"model":"m","messages":[{"role":"user","content":[{"type":"text","text":"t"},{"type":"image_url","image_url":{"url":"u"}}]},{"role":"assistant","content":"x"}]}`,
			want: `{"messages":[{"content":[{"text":"t","type":"text"},{"image_url":{"url":"u"},"type":"image_url"}],"role":"user"},{"content":"x","role":"assistant"}],"model":"m"}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var req OpenAIChatCompletionRequest
			if err := json.Unmarshal([]byte(tc.in), &req); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			got, err := json.Marshal(&req)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			if string(got) != tc.want {
				t.Errorf("got  %s\nwant %s", got, tc.want)
			}
		})
	}
}

// A non-object, non-string part (null, number, nested array) has no safe text
// form; rejecting the request beats sending the upstream an empty message.
func TestOpenAIChatCompletionRequestRejectsUnusableContentParts(t *testing.T) {
	for _, part := range []string{`null`, `1`, `["x"]`, `true`} {
		in := `{"model":"m","messages":[{"role":"user","content":[{"type":"text","text":"t"},` + part + `]}]}`
		var req OpenAIChatCompletionRequest
		if err := json.Unmarshal([]byte(in), &req); err == nil {
			got, _ := json.Marshal(&req)
			t.Errorf("part %s: want error, got %s", part, got)
		}
	}
}
