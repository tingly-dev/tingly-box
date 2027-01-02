package request

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/stretchr/testify/require"
)

// downgradeBody wraps messages and extra top-level fields into a request.
func downgradeBody(messages, extra string) string {
	if messages == "" {
		messages = `{"role":"user","content":"hi"}`
	}
	return fmt.Sprintf(`{"model":"m","max_tokens":64,"messages":[%s]%s}`, messages, extra)
}

func decodeBeta(t *testing.T, body string) *anthropic.BetaMessageNewParams {
	t.Helper()
	var beta anthropic.BetaMessageNewParams
	require.NoError(t, json.Unmarshal([]byte(body), &beta))
	return &beta
}

// Nested Beta-only content V1 cannot carry is refused with its path and
// type, instead of reaching a V1-wire provider dropped or as another type.
func TestAnthropicBetaToV1DowngradeRefusesNestedBetaOnly(t *testing.T) {
	cases := []struct {
		name string
		body string
		want []string // substrings of the error
	}{
		// Content blocks V1 has no variant for: V1 drops the message's whole
		// content array, so the error has to name the block itself.
		{"mcp_tool_use", downgradeBody(`{"role":"user","content":"hi"},
			{"role":"assistant","content":[{"type":"mcp_tool_use","id":"m1","name":"search","server_name":"s","input":{"q":"x"}}]}`, ""),
			[]string{`messages[1].content[0] (type "mcp_tool_use") has no V1 form`}},
		{"mcp_tool_use_after_text", downgradeBody(`{"role":"assistant","content":[{"type":"text","text":"calling"},
			{"type":"mcp_tool_use","id":"m1","name":"search","server_name":"s","input":{}}]}`, ""),
			[]string{`messages[0].content[1] (type "mcp_tool_use")`}},
		{"mcp_tool_result", downgradeBody(`{"role":"user","content":[{"type":"text","text":"result"},
			{"type":"mcp_tool_result","tool_use_id":"m1","content":"ok"}]}`, ""),
			[]string{`messages[0].content[1] (type "mcp_tool_result")`}},
		{"mcp_tool_listing", downgradeBody(`{"role":"user","content":[{"type":"mcp_tool_listing","mcp_server_name":"s","tools":[{"name":"t"}]}]}`, ""),
			[]string{`messages[0].content[0] (type "mcp_tool_listing")`}},
		{"compaction", downgradeBody(`{"role":"assistant","content":[{"type":"compaction","content":"summary"}]}`, ""),
			[]string{`messages[0].content[0] (type "compaction")`}},
		{"advisor_tool_result", downgradeBody(`{"role":"assistant","content":[{"type":"advisor_tool_result","tool_use_id":"a1",
			"content":{"type":"advisor_result","text":"advice"}}]}`, ""),
			[]string{`messages[0].content[0] (type "advisor_tool_result")`}},
		{"fallback", downgradeBody(`{"role":"assistant","content":[{"type":"fallback","from":{"model":"a"},"to":{"model":"b"}}]}`, ""),
			[]string{`messages[0].content[0] (type "fallback")`}},
		{"tool_addition", downgradeBody(`{"role":"user","content":[{"type":"tool_addition","tool":{"type":"tool_reference","tool_name":"t"}}]}`, ""),
			[]string{`messages[0].content[0] (type "tool_addition")`}},
		{"tool_removal", downgradeBody(`{"role":"user","content":[{"type":"tool_removal","tool":{"type":"tool_reference","tool_name":"t"}}]}`, ""),
			[]string{`messages[0].content[0] (type "tool_removal")`}},

		// Beta-only fields on messages and on blocks V1 shares.
		{"message_clear_at", downgradeBody(`{"role":"user","content":"hi","clear_at":"next_turn"}`, ""),
			[]string{`messages[0].clear_at has no V1 form`}},
		{"message_output_config", downgradeBody(`{"role":"user","content":"hi","output_config":{"effort":"low"}}`, ""),
			[]string{`messages[0].output_config has no V1 form`}},
		{"thinking_block_binding", downgradeBody("", `,"thinking":{"type":"enabled","budget_tokens":1024,"block_binding":{"prefix_mismatch_behavior":"error"}}`),
			[]string{`thinking.block_binding (in thinking, type "enabled") has no V1 form`}},

		// Tools V1 has no variant for: V1 drops their fields or decodes them
		// as another tool that keeps the Beta type string.
		{"computer_20250124", downgradeBody("", `,"tools":[{"type":"computer_20250124","name":"computer","display_width_px":1024,"display_height_px":768}]`),
			[]string{`tools[0].display_height_px (in tools[0], type "computer_20250124") has no V1 form`}},
		{"computer_20241022", downgradeBody("", `,"tools":[{"type":"computer_20241022","name":"computer","display_width_px":1024,"display_height_px":768}]`),
			[]string{`type "computer_20241022"`}},
		{"computer_20251124", downgradeBody("", `,"tools":[{"type":"computer_20251124","name":"computer","display_width_px":1024,"display_height_px":768}]`),
			[]string{`type "computer_20251124"`}},
		{"bash_20241022", downgradeBody("", `,"tools":[{"type":"bash_20241022","name":"bash"}]`),
			[]string{`tools[0] (type "bash_20241022") has no V1 form`}},
		{"text_editor_20241022", downgradeBody("", `,"tools":[{"type":"text_editor_20241022","name":"str_replace_editor"}]`),
			[]string{`tools[0] (type "text_editor_20241022") has no V1 form`}},
		{"mcp_toolset", downgradeBody("", `,"tools":[{"type":"mcp_toolset","mcp_server_name":"s"}]`),
			[]string{`tools[0].mcp_server_name (in tools[0], type "mcp_toolset") has no V1 form`}},
		{"advisor_20260301", downgradeBody("", `,"tools":[{"type":"advisor_20260301","name":"advisor","model":"claude-opus-4-1"}]`),
			[]string{`type "advisor_20260301"`}},
		{"unknown_toolset_type", downgradeBody("", `,"tools":[{"type":"browser_20260801","name":"browser"}]`),
			[]string{`tools[0] (type "browser_20260801") has no V1 form`}},
		{"bm25_input_examples", downgradeBody("", `,"tools":[{"type":"tool_search_tool_bm25_20251119","name":"tool_search_tool_bm25","input_examples":[{"query":"x"}]}]`),
			[]string{`tools[0].input_examples (in tools[0], type "tool_search_tool_bm25_20251119") has no V1 form`}},
		// A Beta-only tool among supported ones is still found.
		{"beta_only_tool_after_custom", downgradeBody("", `,"tools":[{"name":"get","input_schema":{"type":"object"}},{"type":"bash_20241022","name":"bash"}],"tool_choice":{"type":"auto"}`),
			[]string{`tools[1] (type "bash_20241022")`}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v1, err := ConvertAnthropicBetaToV1Request(decodeBeta(t, tc.body))
			require.Error(t, err, "converted to %+v", v1)
			for _, want := range tc.want {
				require.ErrorContains(t, err, want)
			}
		})
	}
}

// Every nested shape V1 models converts with the Beta wire unchanged.
func TestAnthropicBetaToV1DowngradeKeepsSupportedNested(t *testing.T) {
	cases := map[string]string{
		"system_blocks":    downgradeBody("", `,"system":[{"type":"text","text":"a","cache_control":{"type":"ephemeral","ttl":"1h"}},{"type":"text","text":"b"}]`),
		"tool_choices":     downgradeBody("", `,"tools":[{"name":"get","input_schema":{"type":"object"}}],"tool_choice":{"type":"any","disable_parallel_tool_use":true}`),
		"tool_choice_none": downgradeBody("", `,"tool_choice":{"type":"none"}`),
		"tool_result_blocks": downgradeBody(`{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"get","input":{"n":1}}]},
			{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":[
				{"type":"text","text":"ok"},
				{"type":"image","source":{"type":"url","url":"https://example.com/a.png"}},
				{"type":"search_result","source":"s","title":"t","content":[{"type":"text","text":"x"}]},
				{"type":"document","source":{"type":"text","media_type":"text/plain","data":"d"}},
				{"type":"tool_reference","tool_name":"get"}]}]}`, ""),
		"server_tool_rounds": downgradeBody(`{"role":"user","content":"search"},
			{"role":"assistant","content":[
				{"type":"server_tool_use","id":"s1","name":"web_search","input":{"query":"q"}},
				{"type":"web_search_tool_result","tool_use_id":"s1","content":[{"type":"web_search_result","url":"https://example.com","title":"t","encrypted_content":"e"}]},
				{"type":"text","text":"found","citations":[{"type":"web_search_result_location","url":"https://example.com","title":"t","encrypted_index":"e","cited_text":"c"}]}]}`, ""),
		"file_sources_and_container_upload": downgradeBody(`{"role":"user","content":[
				{"type":"image","source":{"type":"file","file_id":"f1"}},
				{"type":"document","source":{"type":"file","file_id":"f2"}},
				{"type":"container_upload","file_id":"f3"}]}`, ""),
		"v1_tools": downgradeBody("", `,"tools":[
				{"name":"get","description":"d","input_schema":{"type":"object","properties":{"a":{"type":"string"}}},"strict":true,"defer_loading":true,"input_examples":[{"a":"x"}],"eager_input_streaming":true},
				{"type":"bash_20250124","name":"bash"},
				{"type":"text_editor_20250728","name":"str_replace_based_edit_tool","max_characters":100},
				{"type":"memory_20250818","name":"memory"},
				{"type":"web_search_20250305","name":"web_search","max_uses":3,"allowed_domains":["example.com"]},
				{"type":"web_fetch_20250910","name":"web_fetch"},
				{"type":"code_execution_20250825","name":"code_execution"},
				{"type":"tool_search_tool_regex_20251119","name":"tool_search_tool_regex"}]`),
		"adaptive_thinking": downgradeBody("", `,"thinking":{"type":"adaptive"}`),
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			beta := decodeBeta(t, body)
			v1, err := ConvertAnthropicBetaToV1Request(beta)
			require.NoError(t, err)
			require.Equal(t, canonicalWire(t, beta), canonicalWire(t, v1))
		})
	}
}
