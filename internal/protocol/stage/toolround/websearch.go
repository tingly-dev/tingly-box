package toolround

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// searchRun is one executed call of Config.WebSearchTool, with its result.
type searchRun struct {
	call   ToolCall
	result anthropic.BetaToolResultBlockParam
}

func (e *endpoint) isSearchCall(name string) bool {
	return e.config.WebSearchTool != "" && name == e.config.WebSearchTool
}

func (e *endpoint) searchRuns(calls []ToolCall, results []anthropic.BetaToolResultBlockParam) []searchRun {
	var runs []searchRun
	for i, call := range calls {
		if i < len(results) && e.isSearchCall(call.Name) {
			runs = append(runs, searchRun{call: call, result: results[i]})
		}
	}
	return runs
}

// searchFailure reports a failed server-run search as an error that names
// tingly-box as its source, so the client can tell it from an upstream error.
func searchFailure(runs []searchRun) error {
	for _, run := range runs {
		if run.result.IsError.Value {
			return fmt.Errorf("tingly-box web search failed (the search was run by tingly-box, not by the upstream model provider): %s", resultText(run.result))
		}
	}
	return nil
}

func resultText(result anthropic.BetaToolResultBlockParam) string {
	var out strings.Builder
	for _, c := range result.Content {
		if c.OfText != nil {
			out.WriteString(c.OfText.Text)
		}
	}
	return out.String()
}

var searchResultLine = regexp.MustCompile(`(?m)^\d+\. \*\*\[(.*?)\]\((.*?)\)\*\*`)

// serverToolID derives an Anthropic server tool id from a tool_use id.
func serverToolID(id string) string {
	var b strings.Builder
	b.WriteString("srvtoolu_")
	for _, r := range id {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

func (run searchRun) input() string {
	if len(run.call.Input) == 0 {
		return "{}"
	}
	return string(run.call.Input)
}

// blocks renders the run as the content blocks Anthropic's own web search
// returns: server_tool_use and its web_search_tool_result.
func (run searchRun) blocks() (use, result string) {
	id := serverToolID(run.call.ID)
	use = `{"type":"server_tool_use","name":"web_search","input":{}}`
	use, _ = sjson.Set(use, "id", id)
	use, _ = sjson.SetRaw(use, "input", run.input())

	items := []string{}
	for _, m := range searchResultLine.FindAllStringSubmatch(resultText(run.result), -1) {
		item := `{"type":"web_search_result","encrypted_content":"","page_age":null}`
		item, _ = sjson.Set(item, "title", m[1])
		item, _ = sjson.Set(item, "url", m[2])
		items = append(items, item)
	}
	result = `{"type":"web_search_tool_result","content":[]}`
	result, _ = sjson.Set(result, "tool_use_id", id)
	result, _ = sjson.SetRaw(result, "content", "["+strings.Join(items, ",")+"]")
	return use, result
}

// withSearchBlocks adds the searches to a complete message: their blocks after
// any leading thinking, and usage.server_tool_use.web_search_requests.
func withSearchBlocks(message *anthropic.BetaMessage, runs []searchRun) (*anthropic.BetaMessage, error) {
	if len(runs) == 0 {
		return message, nil
	}
	raw := message.RawJSON()
	if raw == "" {
		data, err := json.Marshal(message)
		if err != nil {
			return nil, fmt.Errorf("tool round: marshal message: %w", err)
		}
		raw = string(data)
	}
	var head, tail []string
	for _, block := range gjson.Get(raw, "content").Array() {
		if len(tail) == 0 && (block.Get("type").String() == "thinking" || block.Get("type").String() == "redacted_thinking") {
			head = append(head, block.Raw)
		} else {
			tail = append(tail, block.Raw)
		}
	}
	for _, run := range runs {
		use, result := run.blocks()
		head = append(head, use, result)
	}
	raw, err := sjson.SetRaw(raw, "content", "["+strings.Join(append(head, tail...), ",")+"]")
	if err == nil {
		raw, err = sjson.Set(raw, "usage.server_tool_use.web_search_requests", len(runs))
	}
	if err != nil {
		return nil, fmt.Errorf("tool round: add search blocks: %w", err)
	}
	var out anthropic.BetaMessage
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, fmt.Errorf("tool round: add search blocks: %w", err)
	}
	return &out, nil
}

// emitSearches streams the runs' blocks at the next client indices.
func (s *roundStream) emitSearches(runs []searchRun) error {
	for _, run := range runs {
		use, result := run.blocks()
		input := run.input()
		start := mustSetRaw(`{"type":"content_block_start","index":0,"content_block":{}}`, "content_block", mustSetRaw(use, "input", "{}"))
		index := s.take()
		for _, raw := range []string{
			start,
			mustSet(`{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":""}}`, "delta.partial_json", input),
			`{"type":"content_block_stop","index":0}`,
		} {
			if err := s.emitRaw(raw, index); err != nil {
				return err
			}
		}
		index = s.take()
		for _, raw := range []string{
			mustSetRaw(`{"type":"content_block_start","index":0,"content_block":{}}`, "content_block", result),
			`{"type":"content_block_stop","index":0}`,
		} {
			if err := s.emitRaw(raw, index); err != nil {
				return err
			}
		}
		s.searches++
	}
	return nil
}

func mustSetRaw(raw, path, value string) string {
	out, err := sjson.SetRaw(raw, path, value)
	if err != nil {
		panic(err)
	}
	return out
}
