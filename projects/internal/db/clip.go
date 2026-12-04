package db

import (
	"encoding/json"
	"unicode/utf8"
)

// ClipLimit is how much of a long tool output a clipped read keeps, and how
// large a tool call's input may be before its long strings are cut.
const ClipLimit = 1024

// clipString is what a clipped tool input keeps of each long string: enough
// for the one-line summary (a path, the start of a command).
const clipString = 256

// summaryKeys are the input fields a call's one line and the trajectory show
// unopened (the file, the command, the pattern): cut only at ClipLimit, so a
// deep path is never shown wrong.
var summaryKeys = map[string]bool{"command": true, "file_path": true, "notebook_path": true, "path": true, "pattern": true, "url": true, "query": true, "description": true, "subagent_type": true}

// unclippedTools are the calls a page shows or reads without opening them: a
// subagent's prompt and report, the checklist the progress panel parses.
var unclippedTools = []string{"Agent", "Task", "TodoWrite", "TaskCreate", "TaskUpdate", "TaskList", "TaskGet"}

// ClipEvents cuts long tool output (and the long strings of a long tool
// input) out of events read for a transcript page, where a call shows one
// line until it is opened. A cut event says so (Clipped); reading its call
// (EventPage.Call) returns it whole. Calls of unclippedTools are left alone,
// found among events or, for a result whose call is not among them, in the
// thread.
func (s *Store) ClipEvents(threadID string, events []ThreadEvent) error {
	keep := map[string]bool{}
	var ask []string
	seen := map[string]bool{}
	for _, e := range events {
		if e.Kind == EvToolUse && e.RequestID != "" {
			seen[e.RequestID] = true
			if isUnclipped(e.Content) {
				keep[e.RequestID] = true
			}
		}
	}
	for _, e := range events {
		if e.Kind == EvToolResult && len(e.Content) > ClipLimit && e.RequestID != "" && !seen[e.RequestID] {
			ask = append(ask, e.RequestID)
		}
	}
	if len(ask) > 0 {
		var ids []string
		if err := s.db.Model(&ThreadEvent{}).Where("thread_id = ? AND kind = ? AND request_id IN ? AND content IN ?", threadID, EvToolUse, ask, unclippedTools).
			Pluck("request_id", &ids).Error; err != nil {
			return err
		}
		for _, id := range ids {
			keep[id] = true
		}
	}
	for i := range events {
		e := &events[i]
		if keep[e.RequestID] {
			continue
		}
		switch e.Kind {
		case EvToolResult:
			if len(e.Content) > ClipLimit {
				e.Content, e.Clipped = cut(e.Content, ClipLimit), true
			}
		case EvToolUse:
			if len(e.Payload) > ClipLimit {
				var in any
				if json.Unmarshal([]byte(e.Payload), &in) == nil {
					if b, err := json.Marshal(clipInput(in)); err == nil {
						e.Payload, e.Clipped = string(b), true
					}
				}
			}
		}
	}
	return nil
}

func isUnclipped(tool string) bool {
	for _, t := range unclippedTools {
		if t == tool {
			return true
		}
	}
	return false
}

// clipInput cuts a tool input: the summary fields at ClipLimit, every other
// string at clipString.
func clipInput(in any) any {
	m, ok := in.(map[string]any)
	if !ok {
		return clipStrings(in)
	}
	for k, v := range m {
		if s, ok := v.(string); ok && summaryKeys[k] {
			m[k] = cut(s, ClipLimit)
		} else {
			m[k] = clipStrings(v)
		}
	}
	return m
}

// clipStrings cuts every string of a decoded JSON value to clipString bytes.
func clipStrings(v any) any {
	switch x := v.(type) {
	case string:
		return cut(x, clipString)
	case map[string]any:
		for k, val := range x {
			x[k] = clipStrings(val)
		}
	case []any:
		for i, val := range x {
			x[i] = clipStrings(val)
		}
	}
	return v
}

// cut keeps at most n bytes of s, not splitting a character.
func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
