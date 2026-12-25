package project

import (
	"fmt"
	"strings"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// Output style: how a project's agents write their messages, above all the
// last one of each turn. Off by default. Design: projects/.design/output-style.md.
const (
	OutputStyleConcise  = "concise"
	OutputStyleDetailed = "detailed"
	OutputStyleReport   = "report"
	OutputStyleCustom   = "custom"

	// OutputStyleScopeThreads and OutputStyleScopeCoordinator limit the style
	// to one side; the empty scope is both.
	OutputStyleScopeThreads     = "threads"
	OutputStyleScopeCoordinator = "coordinator"

	// MaxOutputStyleText is the longest custom style, in characters. It is a
	// few paragraphs on how to write, not a second system prompt.
	MaxOutputStyleText = 4000
)

// OutputStyleTarget is who a style is being built for.
type OutputStyleTarget int

const (
	OutputStyleForThreads OutputStyleTarget = iota
	OutputStyleForCoordinator
)

// OutputStylePreset is a built-in style.
type OutputStylePreset struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// The presets say how to write, never what to leave out: what a message must
// hold (a thread's report, NEEDS_INPUT, a PR link) is the agent's rules',
// and outputStyleFrame says so.
var outputStylePresets = []OutputStylePreset{
	{ID: OutputStyleConcise, Text: `- Lead with the result in the first sentence. No preamble, no narration of each step, no closing recap.
- Keep it short: a few sentences or a short list, about 150 words at most unless the user asks for more.
- Use headings and tables only when the content has real structure.
- Keep in full what the reader must act on: errors, failing checks, risks and questions.`},
	{ID: OutputStyleDetailed, Text: `- Lead with the result, then explain it: what was done and why, the alternatives weighed, and what was checked.
- Give the evidence: commands run and their outcome, file paths, links.
- Use short sections with headings when the answer has several parts.
- Name assumptions, risks and open questions explicitly.`},
	{ID: OutputStyleReport, Text: `Write the last message of each turn as a short report with these sections, leaving out any that would be empty:
**Outcome**: one or two sentences: done, partly done, or blocked.
**Changes**: what changed, with paths, branches or links.
**Verification**: how it was checked, and the result.
**Open items**: risks, questions, and decisions for the user.
Keep the messages before it brief.`},
}

// OutputStylePresets lists the built-in styles, in the order the settings show
// them.
func OutputStylePresets() []OutputStylePreset {
	return append([]OutputStylePreset(nil), outputStylePresets...)
}

func presetText(id string) string {
	for _, p := range outputStylePresets {
		if p.ID == id {
			return p.Text
		}
	}
	return ""
}

const outputStyleFrame = `<output_style>
The project's output style: how to write your messages, above all the last one of each turn, which is what gets read. It decides length, structure and tone, and wins over general guidance on those. What your other instructions say a message must contain still holds.
%s
</output_style>`

// OutputStyleFor is the output style p's agents of target run with, ready for
// ExecutionOptions.OutputStyle; "" when the project has none for them.
func OutputStyleFor(p *db.Project, target OutputStyleTarget) string {
	switch p.OutputStyleScope {
	case OutputStyleScopeThreads:
		if target != OutputStyleForThreads {
			return ""
		}
	case OutputStyleScopeCoordinator:
		if target != OutputStyleForCoordinator {
			return ""
		}
	}
	text := presetText(p.OutputStyle)
	if p.OutputStyle == OutputStyleCustom {
		text = strings.TrimSpace(p.OutputStyleText)
	}
	if text == "" {
		return ""
	}
	return fmt.Sprintf(outputStyleFrame, text)
}

// outputStyleKey is what p's agents get as their style, so a settings notice
// names a change only when it changes what they run with.
func outputStyleKey(p *db.Project) string {
	return OutputStyleFor(p, OutputStyleForThreads) + "\x00" + OutputStyleFor(p, OutputStyleForCoordinator)
}

// SetOutputStyle sets p's output style from its agents' next turn. text is
// the custom style's, kept (trimmed) whichever style is picked; style ""
// turns it off.
func (s *Service) SetOutputStyle(p *db.Project, style, text, scope string) error {
	if err := applyOutputStyle(p, style, text, scope); err != nil {
		return err
	}
	return s.SaveSettings(p, "Instructions")
}

// SetDefaultOutputStyle makes the style the one new projects start with, under
// the same rules as a project's own.
func (s *Service) SetDefaultOutputStyle(style, text, scope string) (*db.Project, error) {
	defer s.lockProject(defaultsLock)()
	d, err := s.Defaults()
	if err != nil {
		return nil, err
	}
	if err := applyOutputStyle(d, style, text, scope); err != nil {
		return nil, err
	}
	return d, s.SaveDefaults(d)
}

// applyOutputStyle checks a style and sets it on p.
func applyOutputStyle(p *db.Project, style, text, scope string) error {
	if style != "" && style != OutputStyleCustom && presetText(style) == "" {
		return fmt.Errorf("unknown output style %q", style)
	}
	if scope != "" && scope != OutputStyleScopeThreads && scope != OutputStyleScopeCoordinator {
		return fmt.Errorf("unknown output style scope %q", scope)
	}
	text = strings.TrimSpace(text)
	if n := len([]rune(text)); n > MaxOutputStyleText {
		return fmt.Errorf("the output style has %d characters, more than %d", n, MaxOutputStyleText)
	}
	if style == OutputStyleCustom && text == "" {
		return fmt.Errorf("a custom output style needs its text")
	}
	p.OutputStyle, p.OutputStyleText, p.OutputStyleScope = style, text, scope
	return nil
}
