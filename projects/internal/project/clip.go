package project

import (
	"encoding/json"
	"unicode/utf8"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// Clipping is how a transcript page and the event stream ask for less: a
// tool call shows one line until it is opened, and opening it reads the call
// whole (?call=). The limits come from .research/workspace-network.md.
var (
	// clipOutput is how much of a tool's output a clipped read keeps: the
	// first lines, shown while the rest loads.
	clipOutput = 256
	// clipInput is the size of a tool input (its JSON) above which its long
	// strings are cut.
	clipInput = 512
	// clipSummary is what the summary fields keep (the path, the command, the
	// pattern on the call's line and in the trajectory), so they read right.
	clipSummary = 512
	// clipString is what every other string of a long input keeps.
	clipString = 64
)

// summaryKeys are the input fields a call's line and the trajectory show
// unopened.
var summaryKeys = map[string]bool{"command": true, "file_path": true, "notebook_path": true, "path": true, "pattern": true, "url": true, "query": true, "description": true, "subagent_type": true}

// unclippedTools are the calls a page shows or reads without opening them: a
// subagent's prompt and report, the checklist the progress panel parses.
var unclippedTools = []string{"Agent", "Task", "TodoWrite", "TaskCreate", "TaskUpdate", "TaskList", "TaskGet"}

// clippable reports whether e is large enough that ClipEvents might cut it.
func clippable(e *db.ThreadEvent) bool {
	return (e.Kind == db.EvToolResult && len(e.Content) > clipOutput) || (e.Kind == db.EvToolUse && len(e.Payload) > clipInput)
}

// ClipEvents cuts long tool output, and the long strings of a long tool input,
// out of events read for a transcript page or sent on the stream. A cut event
// says so (Clipped). Calls of unclippedTools are left alone, found among the
// events or, for a result whose call is not among them, in the thread.
func ClipEvents(store *db.Store, threadID string, events []db.ThreadEvent) error {
	keep := map[string]bool{}
	seen := map[string]bool{}
	for _, e := range events {
		if e.Kind == db.EvToolUse && e.RequestID != "" {
			seen[e.RequestID] = true
			if isUnclipped(e.Content) {
				keep[e.RequestID] = true
			}
		}
	}
	var ask []string
	for i := range events {
		if e := &events[i]; e.Kind == db.EvToolResult && clippable(e) && e.RequestID != "" && !seen[e.RequestID] {
			ask = append(ask, e.RequestID)
		}
	}
	if len(ask) > 0 {
		ids, err := store.CallsOf(threadID, ask, unclippedTools)
		if err != nil {
			return err
		}
		for _, id := range ids {
			keep[id] = true
		}
	}
	for i := range events {
		e := &events[i]
		if keep[e.RequestID] || !clippable(e) {
			continue
		}
		if e.Kind == db.EvToolResult {
			e.Content, e.Clipped = cut(e.Content, clipOutput), true
			continue
		}
		var in any
		if json.Unmarshal([]byte(e.Payload), &in) == nil {
			if b, err := json.Marshal(clipInputValue(in)); err == nil {
				e.Payload, e.Clipped = string(b), true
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

// clipInputValue cuts a decoded tool input: the summary fields at
// clipSummary, every other string at clipString.
func clipInputValue(in any) any {
	m, ok := in.(map[string]any)
	if !ok {
		return clipStrings(in)
	}
	for k, v := range m {
		if s, ok := v.(string); ok && summaryKeys[k] {
			m[k] = cut(s, clipSummary)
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
