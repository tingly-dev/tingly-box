// Package agentskills discovers, parses, validates and watches Agent Skills.
//
// A skill is a directory with a SKILL.md whose YAML frontmatter carries a
// name and a description and whose body holds the instructions
// (https://agentskills.io/specification). The standard leaves activation to
// the client; this module only reads and writes the files. It is deliberately
// independent and stdlib-only: it knows nothing about Claude Code, Projects or
// the composer. Callers pass the directories to read and the label each source
// gets, and keep the policy about which names are usable (built-ins, reserved
// commands) for themselves.
//
// # Usage
//
//	l := agentskills.NewLoader(
//	    agentskills.Dir{Path: "/repo/.agents/skills", Source: agentskills.SourceSkill},
//	    agentskills.Dir{Path: "/repo/.claude/commands", Source: agentskills.SourceClaudeCommand, Flat: true},
//	)
//	list, problems := l.List()   // first directory wins by name
//	one, ok := l.Get("review")   // exact name
//
// The one activation convention this package carries is ArgumentsToken
// ($ARGUMENTS): a skill body may use it for the text typed after the name.
// That is this project's choice, not part of the spec.
package agentskills

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	// SkillFile is the file every skill directory must contain.
	SkillFile = "SKILL.md"
	// ArgumentsToken is the placeholder a body may use for the text typed
	// after the skill name.
	ArgumentsToken = "$ARGUMENTS"

	// MaxName is the spec's name limit.
	MaxName = 64
	// MaxDescription is the spec's description limit.
	MaxDescription = 1024
	// MaxCompatibility is the spec's compatibility limit.
	MaxCompatibility = 500
	// MaxPrompt bounds a skill body. The spec sets no limit; this is
	// Project's own guard against an accidental paste.
	MaxPrompt = 50000
)

// nameRe is the spec's name shape: lowercase letters, digits and hyphens, with
// no leading, trailing or doubled hyphen.
var nameRe = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// Source labels where a skill was found. It is chosen by the caller and only
// describes provenance; precedence is the order of the directories passed to
// a Loader.
type Source string

const (
	// SourceSkill is a project's canonical skill: .agents/skills.
	SourceSkill Source = "skill"
	// SourceClaudeSkill is a Claude Code skill read for compatibility.
	SourceClaudeSkill Source = "claude-skill"
	// SourceClaudeCommand is a Claude Code command (a flat .md file) read for
	// compatibility.
	SourceClaudeCommand Source = "claude-command"
)

// Skill is one parsed skill. Prompt is the SKILL.md body (the instructions).
// The optional frontmatter fields are kept so a save can write them back
// unchanged even though the editor does not show them.
type Skill struct {
	Name          string            `json:"name"`
	Description   string            `json:"description"`
	Prompt        string            `json:"prompt"`
	Source        Source            `json:"source"`
	Path          string            `json:"-"`
	Arguments     bool              `json:"arguments"`
	License       string            `json:"-"`
	Compatibility string            `json:"-"`
	AllowedTools  string            `json:"-"`
	Metadata      map[string]string `json:"-"`
	// Extra holds the other one-line top-level frontmatter keys (tags,
	// agents, argument-hint, ...), unvalidated, for callers with their own
	// conventions. Markdown does not write them back.
	Extra map[string]string `json:"-"`
}

// Frontmatter is the YAML header of a SKILL.md file.
type Frontmatter struct {
	Name          string            `yaml:"name"`
	Description   string            `yaml:"description"`
	License       string            `yaml:"license"`
	Compatibility string            `yaml:"compatibility"`
	AllowedTools  string            `yaml:"allowed-tools"`
	Metadata      map[string]string `yaml:"metadata"`
	Extra         map[string]string `yaml:"-"`
}

// UserInvocable reports whether a person may pick the skill by name. Claude
// Code's "user-invocable: false" marks background knowledge only the model
// loads, which a menu should not offer.
func (s Skill) UserInvocable() bool {
	return !strings.EqualFold(s.Extra["user-invocable"], "false")
}

// TakesArguments reports whether a body uses ArgumentsToken.
func TakesArguments(prompt string) bool { return strings.Contains(prompt, ArgumentsToken) }

// CheckName rejects a name the spec does not allow.
func CheckName(name string) error {
	if name == "" {
		return fmt.Errorf("the name is required")
	}
	if len(name) > MaxName {
		return fmt.Errorf("the name is longer than %d characters", MaxName)
	}
	if !nameRe.MatchString(name) {
		return fmt.Errorf("the name %q must be lowercase letters, digits and single hyphens", name)
	}
	return nil
}

// CheckDescription rejects a description the spec does not allow.
func CheckDescription(description string) error {
	if strings.TrimSpace(description) == "" {
		return fmt.Errorf("the description is required")
	}
	if utf8.RuneCountInString(description) > MaxDescription {
		return fmt.Errorf("the description is longer than %d characters", MaxDescription)
	}
	return nil
}

// CheckCompatibility rejects a compatibility note the spec does not allow.
func CheckCompatibility(compatibility string) error {
	if utf8.RuneCountInString(compatibility) > MaxCompatibility {
		return fmt.Errorf("the compatibility note is longer than %d characters", MaxCompatibility)
	}
	return nil
}

// Validate checks a skill about to be written: the spec's name and
// description rules, a non-empty body, and Project's own body limit.
func Validate(s Skill) error {
	if err := CheckName(s.Name); err != nil {
		return err
	}
	if err := CheckDescription(s.Description); err != nil {
		return err
	}
	if strings.TrimSpace(s.Prompt) == "" {
		return fmt.Errorf("skill %q needs instructions", s.Name)
	}
	if utf8.RuneCountInString(s.Prompt) > MaxPrompt {
		return fmt.Errorf("skill %q is longer than %d characters", s.Name, MaxPrompt)
	}
	if err := CheckCompatibility(s.Compatibility); err != nil {
		return err
	}
	return nil
}

// Markdown renders the skill as a SKILL.md file, keeping the optional
// frontmatter fields a previous read supplied. Output is the small YAML subset
// SplitFrontmatter reads back: a multi-line value becomes a "|" block, a value
// that needs quoting is double-quoted, and metadata is a flat map.
func (s Skill) Markdown() string {
	var b strings.Builder
	b.WriteString("---\n")
	writeScalar(&b, "name", s.Name)
	writeScalar(&b, "description", s.Description)
	if s.License != "" {
		writeScalar(&b, "license", s.License)
	}
	if s.Compatibility != "" {
		writeScalar(&b, "compatibility", s.Compatibility)
	}
	if s.AllowedTools != "" {
		writeScalar(&b, "allowed-tools", s.AllowedTools)
	}
	if len(s.Metadata) > 0 {
		keys := make([]string, 0, len(s.Metadata))
		for k := range s.Metadata {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		b.WriteString("metadata:\n")
		for _, k := range keys {
			fmt.Fprintf(&b, "  %s: %s\n", yamlScalar(k), yamlScalar(s.Metadata[k]))
		}
	}
	b.WriteString("---\n\n")
	b.WriteString(strings.TrimRight(s.Prompt, "\n"))
	b.WriteString("\n")
	return b.String()
}

// writeScalar writes "key: value", using a "|" block for a multi-line value.
func writeScalar(b *strings.Builder, key, value string) {
	if strings.ContainsAny(value, "\n\r") {
		fmt.Fprintf(b, "%s: |-\n", key)
		for _, line := range strings.Split(strings.ReplaceAll(value, "\r\n", "\n"), "\n") {
			fmt.Fprintf(b, "  %s\n", line)
		}
		return
	}
	fmt.Fprintf(b, "%s: %s\n", key, yamlScalar(value))
}

// yamlScalar renders one scalar safely: plain when it reads unambiguously,
// double-quoted otherwise.
func yamlScalar(v string) string {
	if plainScalar(v) {
		return v
	}
	return strconv.Quote(v)
}

// plainScalar reports whether v can be written unquoted in this subset.
func plainScalar(v string) bool {
	if v == "" || strings.TrimSpace(v) != v || strings.ContainsAny(v, "\n\r\t") {
		return false
	}
	if strings.ContainsAny(v[:1], "-?:,[]{}#&*!|>'\"%@`") {
		return false
	}
	if strings.Contains(v, ": ") || strings.Contains(v, " #") {
		return false
	}
	switch strings.ToLower(v) {
	case "true", "false", "null", "yes", "no", "on", "off", "~":
		return false
	}
	if _, err := strconv.ParseFloat(v, 64); err == nil {
		return false
	}
	return true
}
