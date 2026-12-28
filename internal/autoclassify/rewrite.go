package autoclassify

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/tidwall/gjson"
)

// RewriteMessageJSON rewrites a non-streaming Anthropic Messages response body
// so its content is a single text block holding only the shaped verdict.
// ok is false when body is not a message object (left untouched by callers).
func RewriteMessageJSON(body []byte, stage Stage) ([]byte, bool) {
	root := gjson.ParseBytes(body)
	if !root.IsObject() || root.Get("type").String() != "message" {
		return nil, false
	}
	var text strings.Builder
	root.Get("content").ForEach(func(_, b gjson.Result) bool {
		if b.Get("type").String() == "text" {
			text.WriteString(b.Get("text").String())
		}
		return true
	})
	var m map[string]json.RawMessage
	if json.Unmarshal(body, &m) != nil {
		return nil, false
	}
	var cb bytes.Buffer
	enc := json.NewEncoder(&cb)
	enc.SetEscapeHTML(false)
	_ = enc.Encode([]map[string]string{{"type": "text", "text": Shape(text.String(), stage)}})
	m["content"] = bytes.TrimSpace(cb.Bytes())
	m["stop_reason"] = json.RawMessage(`"end_turn"`)
	m["stop_sequence"] = json.RawMessage(`null`)
	var ob bytes.Buffer
	oe := json.NewEncoder(&ob)
	oe.SetEscapeHTML(false)
	if oe.Encode(m) != nil {
		return nil, false
	}
	return bytes.TrimSpace(ob.Bytes()), true
}

type sseEvent struct{ name, data string }

func parseSSE(body []byte) []sseEvent {
	var evs []sseEvent
	for _, frame := range strings.Split(strings.ReplaceAll(string(body), "\r\n", "\n"), "\n\n") {
		var e sseEvent
		for _, line := range strings.Split(frame, "\n") {
			switch {
			case strings.HasPrefix(line, "event:"):
				e.name = strings.TrimSpace(line[6:])
			case strings.HasPrefix(line, "data:"):
				e.data += strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " ")
			}
		}
		if e.data != "" {
			evs = append(evs, e)
		}
	}
	return evs
}

// RewriteSSE collapses a streamed Messages response into a short, complete
// stream whose only content block is the shaped verdict. Thinking blocks and
// tool_use blocks are dropped. A stream that was cut off (no message_stop)
// still yields the fail-safe verdict rather than an error.
func RewriteSSE(body []byte, stage Stage) []byte {
	var (
		start     gjson.Result
		usage     = `{"output_tokens":0}`
		text      strings.Builder
		textBlock = map[int64]bool{}
	)
	for _, e := range parseSSE(body) {
		d := gjson.Parse(e.data)
		switch d.Get("type").String() {
		case "message_start":
			start = d.Get("message")
		case "content_block_start":
			textBlock[d.Get("index").Int()] = d.Get("content_block.type").String() == "text"
			if d.Get("content_block.type").String() == "text" {
				text.WriteString(d.Get("content_block.text").String())
			}
		case "content_block_delta":
			if textBlock[d.Get("index").Int()] && d.Get("delta.type").String() == "text_delta" {
				text.WriteString(d.Get("delta.text").String())
			}
		case "message_delta":
			if u := d.Get("usage"); u.Exists() {
				usage = u.Raw
			}
		}
	}
	msg := map[string]any{"id": "msg_autoclassify", "type": "message", "role": "assistant",
		"content": []any{}, "model": "", "stop_reason": nil, "stop_sequence": nil,
		"usage": json.RawMessage(`{"input_tokens":0,"output_tokens":0}`)}
	if start.IsObject() {
		_ = json.Unmarshal([]byte(start.Raw), &msg)
		msg["content"] = []any{}
		msg["stop_reason"] = nil
	}
	var buf bytes.Buffer
	emit := func(name string, v any) {
		buf.WriteString("event: " + name + "\ndata: ")
		enc := json.NewEncoder(&buf) // no HTML escaping: keep <severity> readable
		enc.SetEscapeHTML(false)
		_ = enc.Encode(v) // Encode ends the line
		buf.WriteString("\n")
	}
	emit("message_start", map[string]any{"type": "message_start", "message": msg})
	emit("content_block_start", map[string]any{"type": "content_block_start", "index": 0,
		"content_block": map[string]string{"type": "text", "text": ""}})
	emit("content_block_delta", map[string]any{"type": "content_block_delta", "index": 0,
		"delta": map[string]string{"type": "text_delta", "text": Shape(text.String(), stage)}})
	emit("content_block_stop", map[string]any{"type": "content_block_stop", "index": 0})
	emit("message_delta", map[string]any{"type": "message_delta",
		"delta": map[string]any{"stop_reason": "end_turn", "stop_sequence": nil},
		"usage": json.RawMessage(usage)})
	emit("message_stop", map[string]string{"type": "message_stop"})
	return buf.Bytes()
}
