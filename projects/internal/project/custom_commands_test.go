package project

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/coordtest"
)

// commandHost supplies config.json (global) commands as a read-only fallback;
// a project's own .claude/commands files override them.
type commandHost struct {
	testHost
	cmds []CustomCommand
}

func (h *commandHost) CustomCommands(context.Context) ([]CustomCommand, error) { return h.cmds, nil }

func TestParseCommandRecognisesCustomNames(t *testing.T) {
	customs := map[string]bool{"review": true, "explain": true, "2fa": true}
	for text, want := range map[string]command{
		"/review":                 {kind: cmdCustom, name: "review"},
		"/review the diff":        {kind: cmdCustom, name: "review", args: "the diff"},
		"/Review":                 {kind: cmdCustom, name: "review"},
		"  /explain  x  ":         {kind: cmdCustom, name: "explain", args: "x"},
		"/2fa now":                {kind: cmdCustom, name: "2fa", args: "now"},
		"/reviewfoo":              {},
		"please /review the diff": {},
		"/compact":                {kind: cmdCompact, name: "compact"},
	} {
		assert.Equal(t, want, parseCommandWith(text, customs), "%q", text)
	}
	// Without the registry the same text is ordinary.
	assert.Equal(t, command{}, parseCommand("/review the diff"))
}

func TestValidateCustomCommandsDropsReservedAndBadEntries(t *testing.T) {
	got := ValidateCustomCommands([]CustomCommand{
		{Name: "review", Description: "Review", Prompt: "Review $ARGUMENTS"},
		{Name: "compact", Description: "shadow", Prompt: "x"},      // built-in
		{Name: "model", Description: "shadow", Prompt: "x"},        // Claude Code name
		{Name: "REVIEW", Description: "dup", Prompt: "x"},          // duplicate (case-insensitive)
		{Name: "no-desc", Prompt: "x"},                             // no description
		{Name: "no-prompt", Description: "d", Prompt: "  "},        // no prompt
		{Name: "Bad Name", Description: "d", Prompt: "x"},          // bad name
		{Name: "explain", Description: "Explain", Prompt: "do it"}, // no placeholder
	})
	require.Len(t, got, 2)
	assert.Equal(t, "review", got[0].Name)
	assert.True(t, got[0].Arguments, "a $ARGUMENTS prompt takes arguments")
	assert.Equal(t, "explain", got[1].Name)
	assert.False(t, got[1].Arguments)
}

func TestExpandCustomCommand(t *testing.T) {
	withArgs := CustomCommand{Prompt: "Review: $ARGUMENTS\n", Arguments: true}
	assert.Equal(t, "Review: the diff", expandCustomCommand(withArgs, "  the diff "))
	assert.Equal(t, "Review:", expandCustomCommand(withArgs, ""), "an empty argument leaves the placeholder empty")

	noArgs := CustomCommand{Prompt: "Review the working tree."}
	assert.Equal(t, "Review the working tree.", expandCustomCommand(noArgs, ""))
	assert.Equal(t, "Review the working tree.\n\nextra context", expandCustomCommand(noArgs, "extra context"))
}

func TestServiceSendsExpandedCustomCommandAndListsIt(t *testing.T) {
	ca := &commandAgent{}
	cmds := []CustomCommand{
		{Name: "review", Description: "Review the diff", Prompt: "Review this: $ARGUMENTS"},
		{Name: "plain", Description: "Small talk", Prompt: "Say hello."},
	}
	f, svc := newServiceFixture(t, &commandHost{cmds: cmds}, ca.script, func(c *coordtest.Turn) error {
		c.Reply("ok")
		return nil
	})
	th := folderChat(t, f, svc, FolderThreadSpec{})

	info := svc.CommandsForThread(th)
	require.Len(t, info, 2)
	assert.Equal(t, CustomCommandInfo{Name: "plain", Description: "Small talk", Prompt: "Say hello.", Source: "global"}, info[0])
	assert.Equal(t, CustomCommandInfo{Name: "review", Description: "Review the diff", Arguments: true, Prompt: "Review this: $ARGUMENTS", Source: "global"}, info[1], "the list is sorted by name")

	_, err := svc.Send(context.Background(), th.ID, "/review the diff", nil, Source{})
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		sent := ca.sent()
		return len(sent) > 0 && sent[len(sent)-1] == "Review this: the diff"
	}, 5*time.Second, 5*time.Millisecond, "the prompt is sent with the arguments folded in")

	_, err = svc.Send(context.Background(), th.ID, "/plain", nil, Source{})
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		sent := ca.sent()
		return len(sent) > 0 && sent[len(sent)-1] == "Say hello."
	}, 5*time.Second, 5*time.Millisecond)
}

func TestServiceSavesProjectCommandsAsFiles(t *testing.T) {
	host := &commandHost{cmds: []CustomCommand{{Name: "review", Description: "global review", Prompt: "global review"}}}
	f, svc := newServiceFixture(t, host, (&commandAgent{}).script, func(c *coordtest.Turn) error {
		c.Reply("ok")
		return nil
	})
	th := folderChat(t, f, svc, FolderThreadSpec{})

	got, err := svc.SetProjectCommands(th, []CustomCommand{
		{Name: "Deploy", Description: "  Ship it  ", Prompt: "Do $ARGUMENTS"},
		{Name: "note", Description: "Write a note", Prompt: "Take a note."},
		{Name: "review", Description: "project review", Prompt: "Review it."},
	})
	require.NoError(t, err)
	assert.Equal(t, []CustomCommandInfo{
		{Name: "deploy", Description: "Ship it", Arguments: true, Prompt: "Do $ARGUMENTS", Source: "skill"},
		{Name: "note", Description: "Write a note", Prompt: "Take a note.", Source: "skill"},
		{Name: "review", Description: "project review", Prompt: "Review it.", Source: "skill"},
	}, got, "the project's skills override the global command and are marked skill")

	// The skills are .agents/skills/<name>/SKILL.md in the project's dir.
	path := filepath.Join(svc.Layout.SkillsDir(th.ProjectID), "deploy", "SKILL.md")
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(raw), "description: Ship it")
	assert.Contains(t, string(raw), "Do $ARGUMENTS")
	assert.Equal(t, cmdCustom, parseCommandWith("/deploy now", commandNames(got)).kind,
		"a saved skill is usable without a restart")
	_, err = svc.Send(context.Background(), th.ID, "/note hello", nil, Source{})
	require.NoError(t, err)

	// Saving a smaller set removes the skills it no longer names.
	_, err = svc.SetProjectCommands(th, []CustomCommand{{Name: "note", Description: "Write a note", Prompt: "Take a note."}})
	require.NoError(t, err)
	_, err = os.Stat(filepath.Join(svc.Layout.SkillsDir(th.ProjectID), "deploy"))
	assert.True(t, os.IsNotExist(err), "the deploy skill directory is removed")
}

func TestLegacyClaudeCommandIsReadButASkillOverridesIt(t *testing.T) {
	f, svc := newServiceFixture(t, testHost{}, (&commandAgent{}).script, func(c *coordtest.Turn) error {
		c.Reply("ok")
		return nil
	})
	th := folderChat(t, f, svc, FolderThreadSpec{})

	// A command in the legacy .claude/commands layout keeps working.
	legacy := filepath.Join(svc.Layout.CommandsDir(th.ProjectID), "review.md")
	require.NoError(t, os.MkdirAll(filepath.Dir(legacy), 0o755))
	require.NoError(t, os.WriteFile(legacy, []byte("---\ndescription: legacy review\n---\nlegacy $ARGUMENTS"), 0o644))
	info := svc.CommandsForThread(th)
	require.Len(t, info, 1)
	assert.Equal(t, "claude-command", info[0].Source)

	// A canonical skill with the same name wins, and the legacy one is not lost.
	_, err := svc.SetProjectCommands(th, []CustomCommand{{Name: "review", Description: "canonical", Prompt: "canonical"}})
	require.NoError(t, err)
	info = svc.CommandsForThread(th)
	require.Len(t, info, 1)
	assert.Equal(t, "skill", info[0].Source)
	assert.Equal(t, "canonical", info[0].Description)
	_, err = os.Stat(legacy)
	assert.NoError(t, err, "the legacy file is read-compatible and never deleted")
}

func TestSetProjectCommandsRejectsReservedNames(t *testing.T) {
	f, svc := newServiceFixture(t, testHost{}, (&commandAgent{}).script, func(c *coordtest.Turn) error {
		c.Reply("ok")
		return nil
	})
	th := folderChat(t, f, svc, FolderThreadSpec{})

	_, err := svc.SetProjectCommands(th, []CustomCommand{{Name: "compact", Description: "d", Prompt: "p"}})
	var invalid *CommandInvalidError
	require.ErrorAs(t, err, &invalid)
	assert.Contains(t, invalid.Error(), "reserved")
	_, err = os.Stat(filepath.Join(svc.Layout.SkillsDir(th.ProjectID), "compact"))
	assert.True(t, os.IsNotExist(err), "a refused save writes nothing")
}

// commandNames is the parser's view of a command list.
func commandNames(info []CustomCommandInfo) map[string]bool {
	out := make(map[string]bool, len(info))
	for _, c := range info {
		out[c.Name] = true
	}
	return out
}
