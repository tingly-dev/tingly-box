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

// Placeholder stands in for a native web tool tingly-box cannot run: the
// model is offered an ordinary function tool under the native name, and a call
// to it fails that one call.
type Placeholder struct {
	// Kind is "search" or "fetch".
	Kind string
	// Message is the error result the model sees, naming tingly-box as the source.
	Message string
}

// searchRun is one executed call shown to the client as a server tool run:
// a call of Config.WebSearchTool, or a failed placeholder call.
type searchRun struct {
	call        ToolCall
	result      anthropic.BetaToolResultBlockParam
	kind        string
	placeholder bool
}

func (e *endpoint) isSearchCall(name string) bool {
	return e.config.WebSearchTool != "" && name == e.config.WebSearchTool
}

func (e *endpoint) searchRuns(calls []ToolCall, results []anthropic.BetaToolResultBlockParam) []searchRun {
	var runs []searchRun
	for i, call := range calls {
		if i >= len(results) {
			break
		}
		if ph, ok := e.config.Placeholders[call.Name]; ok {
			runs = append(runs, searchRun{call: call, result: results[i], kind: ph.Kind, placeholder: true})
		} else if e.isSearchCall(call.Name) {
			runs = append(runs, searchRun{call: call, result: results[i], kind: "search"})
		}
	}
	return runs
}

// searchCount is the number of web searches that ran, for web_search_requests.
func searchCount(runs []searchRun) int {
	n := 0
	for _, run := range runs {
		if !run.placeholder && run.kind == "search" {
			n++
		}
	}
	return n
}

// searchFailure reports a failed server-run search as an error that names
// tingly-box as its source, so the client can tell it from an upstream error.
func searchFailure(runs []searchRun) error {
	for _, run := range runs {
		if !run.placeholder && run.result.IsError.Value {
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
	name := "web_" + run.kind
	use = `{"type":"server_tool_use","input":{}}`
	use, _ = sjson.Set(use, "name", name)
	use, _ = sjson.Set(use, "id", id)
	use, _ = sjson.SetRaw(use, "input", run.input())

	if run.placeholder {
		result = `{"type":"web_search_tool_result","content":{"type":"web_search_tool_result_error","error_code":"unavailable"}}`
		if run.kind == "fetch" {
			result = `{"type":"web_fetch_tool_result","content":{"type":"web_fetch_tool_error","error_code":"unavailable"}}`
		}
		result, _ = sjson.Set(result, "tool_use_id", id)
		return use, result
	}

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
		if n := searchCount(runs); n > 0 {
			raw, err = sjson.Set(raw, "usage.server_tool_use.web_search_requests", n)
		}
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
	}
	s.searches += searchCount(runs)
	return nil
}

func mustSetRaw(raw, path, value string) string {
	out, err := sjson.SetRaw(raw, path, value)
	if err != nil {
		panic(err)
	}
	return out
}
