package agentskills

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCheckName(t *testing.T) {
	valid := []string{"review", "code-review", "a", "a2b", "pdf-processing", strings.Repeat("a", 64), "1password"}
	for _, name := range valid {
		assert.NoError(t, CheckName(name), name)
	}
	invalid := []string{"", "Review", "a_b", "-lead", "trail-", "double--hyphen", "with space", strings.Repeat("a", 65)}
	for _, name := range invalid {
		assert.Error(t, CheckName(name), name)
	}
}

func TestParseSkill(t *testing.T) {
	s, err := ParseSkill("---\nname: review\ndescription: Review the diff\nlicense: MIT\nallowed-tools: Read Bash\nmetadata:\n  author: me\n---\n\nReview $ARGUMENTS\n", "fallback")
	require.NoError(t, err)
	assert.Equal(t, "review", s.Name)
	assert.Equal(t, "Review the diff", s.Description)
	assert.Equal(t, "Review $ARGUMENTS", s.Prompt)
	assert.Equal(t, "MIT", s.License)
	assert.Equal(t, "Read Bash", s.AllowedTools)
	assert.Equal(t, map[string]string{"author": "me"}, s.Metadata)
	assert.True(t, s.Arguments)
}

func TestParseSkillUsesDirectoryNameAndToleratesMissingFrontmatter(t *testing.T) {
	s, err := ParseSkill("# Do the thing\n\nMore detail.\n", "do-thing")
	require.NoError(t, err)
	assert.Equal(t, "do-thing", s.Name)
	assert.Equal(t, "Do the thing", s.Description, "the first non-empty line is the description")
	assert.Equal(t, "# Do the thing\n\nMore detail.", s.Prompt)
	assert.False(t, s.Arguments)
}

func TestParseSkillRequiresDescription(t *testing.T) {
	_, err := ParseSkill("---\nname: review\n---\nbody", "review")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "description is required")
}

func TestParseSkillLooseFrontmatterForColonIdiom(t *testing.T) {
	s, err := ParseSkill("---\nname: review\ndescription: Use when: reviewing a diff\n---\nbody", "review")
	require.NoError(t, err, "the common `description: Use when: ...` idiom still reads")
	assert.Equal(t, "Use when: reviewing a diff", s.Description)
}

func TestParseCommandFile(t *testing.T) {
	s, err := ParseCommandFile("---\ndescription: \"Ship it\"\n---\n\nDo $ARGUMENTS\n", "deploy")
	require.NoError(t, err)
	assert.Equal(t, "deploy", s.Name)
	assert.Equal(t, "Ship it", s.Description)
	assert.Equal(t, "Do $ARGUMENTS", s.Prompt)
	assert.True(t, s.Arguments)

	s, err = ParseCommandFile("Just explain it.\nSecond line.\n", "explain")
	require.NoError(t, err)
	assert.Equal(t, "Just explain it.", s.Description)
	assert.Equal(t, "Just explain it.\nSecond line.", s.Prompt)
}

func TestMarkdownRoundTripKeepsOptionalFields(t *testing.T) {
	want := Skill{
		Name: "review", Description: "Review \"the\" diff", Prompt: "Do it.\n\n$ARGUMENTS",
		License: "MIT", Compatibility: "needs git", AllowedTools: "Read",
		Metadata: map[string]string{"version": "1.0"},
	}
	got, err := ParseSkill(want.Markdown(), "review")
	require.NoError(t, err)
	assert.Equal(t, want.Name, got.Name)
	assert.Equal(t, want.Description, got.Description)
	assert.Equal(t, want.Prompt, got.Prompt)
	assert.Equal(t, want.License, got.License)
	assert.Equal(t, want.Compatibility, got.Compatibility)
	assert.Equal(t, want.AllowedTools, got.AllowedTools)
	assert.Equal(t, want.Metadata, got.Metadata)
}

func writeSkill(t *testing.T, dir, name, content string) string {
	t.Helper()
	sub := filepath.Join(dir, name)
	require.NoError(t, os.MkdirAll(sub, 0o755))
	path := filepath.Join(sub, SkillFile)
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	return path
}

func TestLoaderPrecedenceAndDeduplication(t *testing.T) {
	neutral, claudeSkills, claudeCommands := t.TempDir(), t.TempDir(), t.TempDir()
	writeSkill(t, neutral, "review", "---\nname: review\ndescription: neutral review\n---\nneutral")
	writeSkill(t, claudeSkills, "review", "---\nname: review\ndescription: claude review\n---\nclaude")
	writeSkill(t, claudeSkills, "explain", "---\nname: explain\ndescription: claude explain\n---\nexplain")
	require.NoError(t, os.WriteFile(filepath.Join(claudeCommands, "legacy.md"), []byte("---\ndescription: old\n---\nold body"), 0o644))

	l := NewLoader(
		Dir{Path: neutral, Source: SourceSkill},
		Dir{Path: claudeSkills, Source: SourceClaudeSkill},
		Dir{Path: claudeCommands, Source: SourceClaudeCommand, Flat: true},
	)
	list, problems := l.List()
	require.Len(t, list, 3)
	assert.Equal(t, []string{"explain", "legacy", "review"}, []string{list[0].Name, list[1].Name, list[2].Name})

	byName := map[string]Skill{}
	for _, s := range list {
		byName[s.Name] = s
	}
	assert.Equal(t, SourceSkill, byName["review"].Source, "the neutral source wins")
	assert.Equal(t, "neutral review", byName["review"].Description)
	assert.Equal(t, SourceClaudeSkill, byName["explain"].Source)
	assert.Equal(t, SourceClaudeCommand, byName["legacy"].Source)

	// A duplicate lower in the order is reported, not silently used.
	require.NotEmpty(t, problems)
	assert.Contains(t, problems[len(problems)-1].Error(), "review")

	got, ok := l.Get("explain")
	require.True(t, ok)
	assert.Equal(t, SourceClaudeSkill, got.Source)
	_, ok = l.Get("missing")
	assert.False(t, ok)
}

func TestLoaderSkipsBadFilesAndWatchesEdits(t *testing.T) {
	dir := t.TempDir()
	writeSkill(t, dir, "good", "---\nname: good\ndescription: fine\n---\nbody")
	writeSkill(t, dir, "bad", "---\nname: bad\n---\nno description")

	l := NewLoader(Dir{Path: dir, Source: SourceSkill})
	list, problems := l.List()
	require.Len(t, list, 1)
	assert.Equal(t, "good", list[0].Name)
	require.Len(t, problems, 1)
	assert.Contains(t, problems[0].Error(), "description")

	// An edit on disk is seen by the next List without a new Loader.
	path := writeSkill(t, dir, "good", "---\nname: good\ndescription: fine\n---\nnew body with $ARGUMENTS")
	list, _ = l.List()
	require.Len(t, list, 1)
	assert.Equal(t, "new body with $ARGUMENTS", list[0].Prompt)
	assert.True(t, list[0].Arguments, "the cached parse is refreshed: %s", path)
}

func TestLoaderMissingDirectoryIsEmpty(t *testing.T) {
	l := NewLoader(Dir{Path: filepath.Join(t.TempDir(), "nope"), Source: SourceSkill})
	list, problems := l.List()
	assert.Empty(t, list)
	assert.Empty(t, problems)
}
