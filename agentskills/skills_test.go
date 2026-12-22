package agentskills

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckName(t *testing.T) {
	valid := []string{"review", "code-review", "a", "a2b", "pdf-processing", strings.Repeat("a", 64), "1password"}
	for _, name := range valid {
		if err := CheckName(name); err != nil {
			t.Errorf("CheckName(%q) = %v, want nil", name, err)
		}
	}
	invalid := []string{"", "Review", "a_b", "-lead", "trail-", "double--hyphen", "with space", strings.Repeat("a", 65)}
	for _, name := range invalid {
		if err := CheckName(name); err == nil {
			t.Errorf("CheckName(%q) = nil, want an error", name)
		}
	}
}

func TestParseSkill(t *testing.T) {
	s, err := ParseSkill("---\nname: review\ndescription: Review the diff\nlicense: MIT\nallowed-tools: Read Bash\nmetadata:\n  author: me\n---\n\nReview $ARGUMENTS\n", "fallback")
	if err != nil {
		t.Fatalf("ParseSkill: %v", err)
	}
	if s.Name != "review" || s.Description != "Review the diff" || s.Prompt != "Review $ARGUMENTS" {
		t.Errorf("parsed = %+v", s)
	}
	if s.License != "MIT" || s.AllowedTools != "Read Bash" {
		t.Errorf("optional fields = %q / %q", s.License, s.AllowedTools)
	}
	if len(s.Metadata) != 1 || s.Metadata["author"] != "me" {
		t.Errorf("metadata = %v", s.Metadata)
	}
	if !s.Arguments {
		t.Error("a $ARGUMENTS body takes arguments")
	}
}

func TestParseSkillUsesDirectoryNameAndToleratesMissingFrontmatter(t *testing.T) {
	s, err := ParseSkill("# Do the thing\n\nMore detail.\n", "do-thing")
	if err != nil {
		t.Fatalf("ParseSkill: %v", err)
	}
	if s.Name != "do-thing" {
		t.Errorf("name = %q, want the directory name", s.Name)
	}
	if s.Description != "Do the thing" {
		t.Errorf("description = %q, want the first non-empty line", s.Description)
	}
	if s.Prompt != "# Do the thing\n\nMore detail." {
		t.Errorf("prompt = %q", s.Prompt)
	}
	if s.Arguments {
		t.Error("no $ARGUMENTS in the body")
	}
}

func TestParseSkillRequiresDescription(t *testing.T) {
	if _, err := ParseSkill("---\nname: review\n---\nbody", "review"); err == nil || !strings.Contains(err.Error(), "description is required") {
		t.Fatalf("err = %v, want a missing-description error", err)
	}
}

func TestParseSkillLooseFrontmatterForColonIdiom(t *testing.T) {
	s, err := ParseSkill("---\nname: review\ndescription: Use when: reviewing a diff\n---\nbody", "review")
	if err != nil {
		t.Fatalf("the common `description: Use when: ...` idiom must read: %v", err)
	}
	if s.Description != "Use when: reviewing a diff" {
		t.Errorf("description = %q", s.Description)
	}
}

func TestParseCommandFile(t *testing.T) {
	s, err := ParseCommandFile("---\ndescription: \"Ship it\"\n---\n\nDo $ARGUMENTS\n", "deploy")
	if err != nil {
		t.Fatalf("ParseCommandFile: %v", err)
	}
	if s.Name != "deploy" || s.Description != "Ship it" || s.Prompt != "Do $ARGUMENTS" || !s.Arguments {
		t.Errorf("parsed = %+v", s)
	}

	s, err = ParseCommandFile("Just explain it.\nSecond line.\n", "explain")
	if err != nil {
		t.Fatalf("ParseCommandFile: %v", err)
	}
	if s.Description != "Just explain it." || s.Prompt != "Just explain it.\nSecond line." {
		t.Errorf("parsed = %+v", s)
	}
}

func TestMarkdownRoundTripKeepsOptionalFields(t *testing.T) {
	want := Skill{
		Name: "review", Description: "Review \"the\" diff", Prompt: "Do it.\n\n$ARGUMENTS",
		License: "MIT", Compatibility: "needs git", AllowedTools: "Read",
		Metadata: map[string]string{"version": "1.0"},
	}
	got, err := ParseSkill(want.Markdown(), "review")
	if err != nil {
		t.Fatalf("round trip: %v", err)
	}
	if got.Name != want.Name || got.Description != want.Description || got.Prompt != want.Prompt {
		t.Errorf("core fields = %+v", got)
	}
	if got.License != want.License || got.Compatibility != want.Compatibility || got.AllowedTools != want.AllowedTools {
		t.Errorf("optional fields = %+v", got)
	}
	if len(got.Metadata) != 1 || got.Metadata["version"] != "1.0" {
		t.Errorf("metadata = %v", got.Metadata)
	}
}

func writeSkill(t *testing.T, dir, name, content string) string {
	t.Helper()
	sub := filepath.Join(dir, name)
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(sub, SkillFile)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoaderPrecedenceAndDeduplication(t *testing.T) {
	neutral, claudeSkills, claudeCommands := t.TempDir(), t.TempDir(), t.TempDir()
	writeSkill(t, neutral, "review", "---\nname: review\ndescription: neutral review\n---\nneutral")
	writeSkill(t, claudeSkills, "review", "---\nname: review\ndescription: claude review\n---\nclaude")
	writeSkill(t, claudeSkills, "explain", "---\nname: explain\ndescription: claude explain\n---\nexplain")
	if err := os.WriteFile(filepath.Join(claudeCommands, "legacy.md"), []byte("---\ndescription: old\n---\nold body"), 0o644); err != nil {
		t.Fatal(err)
	}

	l := NewLoader(
		Dir{Path: neutral, Source: SourceSkill},
		Dir{Path: claudeSkills, Source: SourceClaudeSkill},
		Dir{Path: claudeCommands, Source: SourceClaudeCommand, Flat: true},
	)
	list, problems := l.List()
	got := make([]string, len(list))
	byName := map[string]Skill{}
	for i, s := range list {
		got[i] = s.Name
		byName[s.Name] = s
	}
	if want := []string{"explain", "legacy", "review"}; strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("names = %v, want %v", got, want)
	}
	if byName["review"].Source != SourceSkill || byName["review"].Description != "neutral review" {
		t.Errorf("the neutral source must win: %+v", byName["review"])
	}
	if byName["explain"].Source != SourceClaudeSkill || byName["legacy"].Source != SourceClaudeCommand {
		t.Errorf("sources = %+v", byName)
	}
	if len(problems) == 0 || !strings.Contains(problems[len(problems)-1].Error(), "review") {
		t.Errorf("the duplicate must be reported: %v", problems)
	}
	if got, ok := l.Get("explain"); !ok || got.Source != SourceClaudeSkill {
		t.Errorf("Get(explain) = %+v, %v", got, ok)
	}
	if _, ok := l.Get("missing"); ok {
		t.Error("Get(missing) found a skill")
	}
}

func TestLoaderSkipsBadFilesAndWatchesEdits(t *testing.T) {
	dir := t.TempDir()
	writeSkill(t, dir, "good", "---\nname: good\ndescription: fine\n---\nbody")
	writeSkill(t, dir, "bad", "---\nname: bad\n---\nno description")

	l := NewLoader(Dir{Path: dir, Source: SourceSkill})
	list, problems := l.List()
	if len(list) != 1 || list[0].Name != "good" {
		t.Fatalf("list = %+v", list)
	}
	if len(problems) != 1 || !strings.Contains(problems[0].Error(), "description") {
		t.Fatalf("problems = %v", problems)
	}

	// An edit on disk is seen by the next List without a new Loader.
	writeSkill(t, dir, "good", "---\nname: good\ndescription: fine\n---\nnew body with $ARGUMENTS")
	list, _ = l.List()
	if len(list) != 1 || list[0].Prompt != "new body with $ARGUMENTS" || !list[0].Arguments {
		t.Fatalf("the cached parse must refresh: %+v", list)
	}
}

func TestLoaderMissingDirectoryIsEmpty(t *testing.T) {
	l := NewLoader(Dir{Path: filepath.Join(t.TempDir(), "nope"), Source: SourceSkill})
	if list, problems := l.List(); len(list) != 0 || len(problems) != 0 {
		t.Errorf("missing dir = %v / %v, want empty", list, problems)
	}
}

func TestParseSkillKeepsUnknownScalarKeys(t *testing.T) {
	s, err := ParseSkill("---\nname: review\ndescription: Review the diff\ntags: a, b\nagents: \"x y\"\nnested:\n  k: v\n---\nbody\n", "review")
	if err != nil {
		t.Fatalf("ParseSkill: %v", err)
	}
	if s.Extra["tags"] != "a, b" || s.Extra["agents"] != "x y" {
		t.Errorf("extra = %v, want tags and agents", s.Extra)
	}
	if _, ok := s.Extra["nested"]; ok {
		t.Errorf("a key that opens a block is not a scalar: %v", s.Extra)
	}
}

func names(list []Skill) map[string]Skill {
	m := make(map[string]Skill, len(list))
	for _, s := range list {
		m[s.Name] = s
	}
	return m
}

func TestStandardDirsOrder(t *testing.T) {
	dirs := StandardDirs("/h", "/p")
	var got []string
	for _, d := range dirs {
		got = append(got, d.Path)
	}
	want := []string{"/p/.agents/skills", "/p/.claude/skills", "/p/.claude/commands", "/h/.agents/skills", "/h/.claude/skills", "/h/.claude/commands"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("dirs = %v, want %v", got, want)
	}
	if got := StandardDirs("", "/p"); len(got) != 3 {
		t.Errorf("no home: %d dirs, want only the project's 3", len(got))
	}
}

func TestClaudeLayoutPrecedenceAndDedup(t *testing.T) {
	l := NewLoader(StandardDirs("testdata/claude/home", "testdata/claude/project")...)
	list, problems := l.List()
	m := names(list)
	// .agents/skills beats project .claude/skills beats ~/.claude/skills.
	if m["review"].Description != "Review a diff (project .agents)" || m["review"].Source != SourceSkill {
		t.Errorf("review = %+v, want the project .agents one", m["review"])
	}
	if m["only-claude"].Source != SourceClaudeSkill || m["deploy"].Source != SourceClaudeSkill {
		t.Errorf("sources: only-claude=%q deploy=%q", m["only-claude"].Source, m["deploy"].Source)
	}
	if m["legacy"].Description != "Project legacy command" {
		t.Errorf("legacy = %+v, want the project command", m["legacy"])
	}
	dups := 0
	for _, p := range problems {
		if strings.Contains(p.Error(), "already uses the name") {
			dups++
		}
	}
	if dups != 3 { // review x2 (.claude project, ~/.claude), legacy x1
		t.Errorf("problems = %v, want 3 shadowed duplicates", problems)
	}
}

func TestClaudeFrontmatterVariants(t *testing.T) {
	list, _ := NewLoader(StandardDirs("testdata/claude/home", "")...).List()
	m := names(list)
	if got := m["deploy"].AllowedTools; got != "Bash, Read" {
		t.Errorf("a YAML list of allowed-tools = %q, want %q", got, "Bash, Read")
	}
	if m["deploy"].Extra["argument-hint"] != "[environment]" {
		t.Errorf("deploy extras = %v", m["deploy"].Extra)
	}
	if !m["deploy"].UserInvocable() || m["helper"].UserInvocable() {
		t.Errorf("user-invocable: deploy=%v helper=%v", m["deploy"].UserInvocable(), m["helper"].UserInvocable())
	}
	if m["nodesc"].Description != "Explain the build" {
		t.Errorf("a Claude skill without description uses its first line, got %q", m["nodesc"].Description)
	}
}

func TestClaudeSkillsAllowedToolsCommaList(t *testing.T) {
	s, err := ParseSkill("---\nname: a\ndescription: d\nallowed-tools: [Read, Grep]\n---\nx", "a")
	if err != nil || s.AllowedTools != "Read, Grep" {
		t.Errorf("flow list = %q, %v", s.AllowedTools, err)
	}
}

func TestAllowedToolsPatternsKeepTheirSpaces(t *testing.T) {
	s, err := ParseSkill("---\nname: a\ndescription: d\nallowed-tools: Bash(git add:*), Read\n---\nx", "a")
	if err != nil || s.AllowedTools != "Bash(git add:*), Read" {
		t.Errorf("allowed-tools = %q, %v", s.AllowedTools, err)
	}
}
