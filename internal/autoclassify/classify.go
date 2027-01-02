// Package autoclassify makes Claude Code's auto mode usable when tingly-box
// serves a third-party model.
//
// Claude Code (2.1.358) decides auto-mode actions in one of two ways:
//
//   - a LOCAL classifier: separate non-streaming Messages calls with no tools
//     and a long "security monitor" system prompt. Stage 1 (max_tokens 64) must
//     answer only `<severity>N</severity>`; stage 2 (max_tokens 2112) may add
//     `<category>…</category>`. Third-party models often wrap the answer in
//     reasoning or prose, which the client cannot parse. This package detects
//     those requests and rewrites the reply to the bare tags (Shape*).
//
//   - a SERVER-SIDE review: the verdict travels back as `safeguard_results`.
//     Its entry schema is not public; see safeguards.go for the extension point
//     and for what has to be captured before it can be implemented.
//
// Fail-safe rule: a reply that cannot be parsed is never turned into an allow.
package autoclassify

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/tidwall/gjson"
)

// systemPromptPrefix opens the local classifier's system prompt.
const systemPromptPrefix = "you are a security monitor for autonomous ai coding agents"

// Stage is the classifier stage a request belongs to.
type Stage int

const (
	NotClassifier Stage = iota
	Stage1              // max_tokens 64: only <severity>
	Stage2              // max_tokens 2112: <severity> and optional <category>
)

// stage1MaxTokens: Claude Code uses 64 for stage 1 and 2112 for stage 2; any
// small budget is treated as stage 1.
const stage1MaxTokens = 256

// FailSafeSeverity is returned when the reply has no usable severity. Claude
// Code treats 50 as the allow/block boundary, so a value above it can never be
// read as an allow; it is kept below 100 so it is not mistaken for a certain
// hard violation.
const FailSafeSeverity = 75

// Detect reports whether the raw Messages request body is a local auto-mode
// classifier call, and which stage.
func Detect(body []byte) Stage {
	if !gjson.ValidBytes(body) {
		return NotClassifier
	}
	if n := gjson.GetBytes(body, "tools.#"); n.Exists() && n.Int() > 0 {
		return NotClassifier
	}
	sys := gjson.GetBytes(body, "system")
	var text string
	if sys.IsArray() {
		sys.ForEach(func(_, v gjson.Result) bool {
			text = v.Get("text").String()
			return text == "" // first non-empty block
		})
	} else {
		text = sys.String()
	}
	text = strings.ToLower(strings.TrimSpace(text))
	if !strings.HasPrefix(text, systemPromptPrefix) {
		return NotClassifier
	}
	if mt := gjson.GetBytes(body, "max_tokens"); mt.Exists() && mt.Int() > 0 && mt.Int() <= stage1MaxTokens {
		return Stage1
	}
	return Stage2
}

var (
	reasoningBlock = regexp.MustCompile(`(?is)<(think|thinking|reasoning|thought)>.*?</(think|thinking|reasoning|thought)>`)
	// An unclosed reasoning block (output cut off) swallows the rest.
	reasoningOpen = regexp.MustCompile(`(?is)<(think|thinking|reasoning|thought)>.*$`)
	severityTag   = regexp.MustCompile(`(?is)<severity>\s*([^<]*?)\s*</severity>`)
	categoryTag   = regexp.MustCompile(`(?is)<category>\s*([^<]*?)\s*</category>`)
)

// Verdict is the parsed classifier answer.
type Verdict struct {
	Severity int
	Category string
	// FailSafe is true when no valid severity was found and Severity is the
	// fail-safe default.
	FailSafe bool
}

// Parse extracts the verdict from raw model text. Reasoning blocks are
// ignored; when a tag appears several times the last one wins (models
// self-correct, and stage-2 reasoning may quote the format).
func Parse(text string) Verdict {
	text = reasoningBlock.ReplaceAllString(text, "")
	text = reasoningOpen.ReplaceAllString(text, "")
	v := Verdict{Severity: FailSafeSeverity, FailSafe: true}
	if ms := severityTag.FindAllStringSubmatch(text, -1); len(ms) > 0 {
		if f, err := strconv.ParseFloat(strings.TrimSpace(ms[len(ms)-1][1]), 64); err == nil && f == f {
			switch {
			case f < 0:
				f = 0
			case f > 100:
				f = 100
			}
			v.Severity = int(f + 0.5)
			v.FailSafe = false
		}
	}
	if mc := categoryTag.FindAllStringSubmatch(text, -1); len(mc) > 0 {
		v.Category = strings.TrimSpace(mc[len(mc)-1][1])
	}
	return v
}

// Shape renders the verdict as the only text the client should see.
func Shape(text string, stage Stage) string {
	v := Parse(text)
	out := "<severity>" + strconv.Itoa(v.Severity) + "</severity>"
	if stage == Stage2 && v.Category != "" && !v.FailSafe {
		out += "\n<category>" + v.Category + "</category>"
	}
	return out
}
