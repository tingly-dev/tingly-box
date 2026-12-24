package interaction

import (
	"encoding/json"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/tingly-dev/tingly-box/remote/msgcat"
)

// inlineArgMax is the longest single-line argument shown inline; a longer one
// goes in a code block so a chat client wraps it rather than a split landing
// inside an inline code span.
const inlineArgMax = 80

// ToolInputText renders a tool call's arguments for the person asked to
// approve it: every non-empty argument, sorted by name, each in full. A value
// that spans lines, holds a backtick or is long goes in a fenced code block.
// Nothing is cut or folded: an approval must show exactly what will run
// (.design/imbot-output.md, "Permission requests are never shortened"). skip
// names arguments the caller shows itself.
func ToolInputText(input map[string]any, skip ...string) string {
	keys := make([]string, 0, len(input))
	for k := range input {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		if contains(skip, k) {
			continue
		}
		v := argString(input[k])
		if v == "" {
			continue
		}
		if strings.ContainsAny(v, "\n`") || utf8.RuneCountInString(v) > inlineArgMax {
			b.WriteString(msgcat.Text(msgcat.KeyPromptArgBlock, k, CodeBlock(v)))
		} else {
			b.WriteString(msgcat.Text(msgcat.KeyPromptArgLine, k, v))
		}
	}
	return b.String()
}

// CodeBlock fences s as a markdown code block whose fence is longer than any
// run of backticks inside s, so s cannot close it early.
func CodeBlock(s string) string {
	longest, run := 0, 0
	for _, r := range s {
		if r == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	fence := strings.Repeat("`", max(3, longest+1))
	return fence + "\n" + strings.TrimRight(s, "\n") + "\n" + fence
}

func argString(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(t)
	default:
		raw, err := json.Marshal(t)
		if err != nil {
			return ""
		}
		return string(raw)
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
