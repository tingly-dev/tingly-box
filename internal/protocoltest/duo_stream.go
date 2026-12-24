package protocoltest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// parseDuoFrames validates the normalized Anthropic client response, never raw
// provider input. It validates actual SSE frames, not marker substrings that
// could occur inside ordinary text. Error events fail regardless of position.
// Pings/comments may occur between frames; blank lines delimit each event and
// multiple data lines form one JSON payload as required by SSE.
func parseDuoFrames(raw []byte) (events []string, err error) {
	started, terminal, stopped := false, false, false
	active := map[int]string{}
	seen := map[int]bool{}
	initial := map[int]string{}
	event := ""
	var data []string
	dispatch := func() error {
		if event == "error" {
			return fmt.Errorf("upstream stream error event")
		}
		if len(data) == 0 {
			if event != "" {
				return fmt.Errorf("SSE event %q has no data", event)
			}
			return nil
		}
		if event == "" {
			return fmt.Errorf("SSE data frame missing event name")
		}
		var payload map[string]json.RawMessage
		if err := json.Unmarshal([]byte(strings.Join(data, "\n")), &payload); err != nil {
			return fmt.Errorf("invalid SSE JSON: %w", err)
		}
		var kind string
		if err := json.Unmarshal(payload["type"], &kind); err != nil || kind == "" {
			return fmt.Errorf("SSE payload missing event type")
		}
		if kind == "error" {
			return fmt.Errorf("upstream stream error payload")
		}
		if event != kind {
			return fmt.Errorf("SSE event %q does not match payload type %q", event, kind)
		}
		var compact bytes.Buffer
		if err := json.Compact(&compact, []byte(strings.Join(data, "\n"))); err != nil {
			return err
		}
		events = append(events, "event: "+event, "data: "+compact.String())
		if kind == "ping" {
			return nil
		}
		if stopped {
			return fmt.Errorf("event %q after message_stop", kind)
		}
		if kind == "message_start" {
			if started {
				return fmt.Errorf("duplicate message_start")
			}
			var message struct {
				Content []struct {
					Type string `json:"type"`
				} `json:"content"`
			}
			if err := json.Unmarshal(payload["message"], &message); err != nil {
				return fmt.Errorf("invalid message_start message: %w", err)
			}
			// SDKs seed their accumulator from the initial message. Existing
			// blocks count towards the next index and may receive later deltas.
			for index, block := range message.Content {
				seen[index] = true
				initial[index] = block.Type
			}
			started = true
			return nil
		}
		if !started {
			return fmt.Errorf("event %q before message_start", kind)
		}
		switch kind {
		case "content_block_start", "content_block_delta", "content_block_stop":
			if terminal {
				return fmt.Errorf("content event after message_delta")
			}
			var index int
			if err := json.Unmarshal(payload["index"], &index); err != nil || index < 0 {
				return fmt.Errorf("invalid content block index")
			}
			switch kind {
			case "content_block_start":
				if seen[index] {
					return fmt.Errorf("duplicate content block %d", index)
				}
				if index != len(seen) {
					return fmt.Errorf("content block start index %d, expected %d", index, len(seen))
				}
				var block struct {
					Type string `json:"type"`
				}
				if err := json.Unmarshal(payload["content_block"], &block); err != nil || block.Type == "" {
					return fmt.Errorf("invalid content block start")
				}
				seen[index] = true
				active[index] = block.Type
			case "content_block_delta":
				block, ok := active[index]
				if !ok {
					block, ok = initial[index]
					if !ok {
						return fmt.Errorf("delta for unopened block %d", index)
					}
					active[index] = block
					delete(initial, index)
				}
				var delta struct {
					Type string `json:"type"`
				}
				if err := json.Unmarshal(payload["delta"], &delta); err != nil || delta.Type == "" {
					return fmt.Errorf("invalid content block delta")
				}
				if delta.Type == "text_delta" && block != "text" {
					return fmt.Errorf("text delta in %s block", block)
				}
			case "content_block_stop":
				if _, ok := active[index]; !ok {
					if _, ok := initial[index]; !ok {
						return fmt.Errorf("stop for unopened block %d", index)
					}
				}
				delete(active, index)
				delete(initial, index)
			}
		case "message_delta":
			if len(active) != 0 {
				return fmt.Errorf("message_delta before content blocks closed")
			}
			terminal = true
		case "message_stop":
			if !terminal || len(active) != 0 {
				return fmt.Errorf("message_stop before message_delta/content block completion")
			}
			stopped = true
		default:
			return fmt.Errorf("unexpected stream event %q", kind)
		}
		return nil
	}
	for _, line := range strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if line == "" {
			if err := dispatch(); err != nil {
				return nil, err
			}
			event = ""
			data = nil
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		field, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "event":
			event = value
		case "data":
			data = append(data, value)
		}
	}
	if event != "" || len(data) > 0 {
		return nil, fmt.Errorf("unterminated SSE frame")
	}
	if !started || !stopped {
		return nil, fmt.Errorf("stream missing message_start/message_stop")
	}
	return events, nil
}
