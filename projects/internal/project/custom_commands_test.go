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
	assert.Equal(t, CustomCommandInfo{Name: "plain", Description: "Small talk", Prompt: "Say hello.", Source: "global", Scope: "global"}, info[0])
	assert.Equal(t, CustomCommandInfo{Name: "review", Description: "Review the diff", Arguments: true, Prompt: "Review this: $ARGUMENTS", Source: "global", Scope: "global"}, info[1], "the list is sorted by name")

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
		{Name: "deploy", Description: "Ship it", Arguments: true, Prompt: "Do $ARGUMENTS", Source: "skill", Scope: "project"},
		{Name: "note", Description: "Write a note", Prompt: "Take a note.", Source: "skill", Scope: "project"},
		{Name: "review", Description: "project review", Prompt: "Review it.", Source: "skill", Scope: "project"},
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

func TestComposerListsRepoAndUserSkillsBelowTheProjectsOwn(t *testing.T) {
	f, svc := newServiceFixture(t, testHost{}, (&commandAgent{}).script, func(c *coordtest.Turn) error {
		c.Reply("ok")
		return nil
	})
	home := t.TempDir()
	svc.UserHome = home
	th := folderChat(t, f, svc, FolderThreadSpec{})
	write := func(root, scope, name, body string) {
		t.Helper()
		p := filepath.Join(root, scope, name, "SKILL.md")
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(body), 0o644))
	}
	write(th.Cwd, ".claude/skills", "repo-only", "---\nname: repo-only\ndescription: from the repo\n---\nRepo $ARGUMENTS")
	write(th.Cwd, ".claude/skills", "shared", "---\nname: shared\ndescription: repo shared\n---\nrepo")
	write(home, ".claude/skills", "shared", "---\nname: shared\ndescription: user shared\n---\nuser")
	write(home, ".claude/skills", "personal", "---\nname: personal\ndescription: from home\n---\nMine")
	write(home, ".claude/skills", "background", "---\nname: background\ndescription: model only\nuser-invocable: false\n---\nx")
	write(home, ".claude/skills", "compact", "---\nname: compact\ndescription: reserved\n---\nx")

	got := map[string]CustomCommandInfo{}
	for _, c := range svc.CommandsForThread(th) {
		got[c.Name] = c
	}
	assert.Equal(t, "repo", got["repo-only"].Scope)
	assert.Equal(t, "claude-skill", got["repo-only"].Source)
	assert.True(t, got["repo-only"].Arguments)
	assert.Equal(t, "user", got["personal"].Scope)
	assert.Equal(t, "repo shared", got["shared"].Description, "the repository beats the user's home")
	assert.NotContains(t, got, "background", "a skill that is not user-invocable is not offered")
	assert.NotContains(t, got, "compact", "a reserved name is ignored")

	// The project's own skill still beats both, and stays the editable scope.
	_, err := svc.SetProjectCommands(th, []CustomCommand{{Name: "shared", Description: "project shared", Prompt: "p"}})
	require.NoError(t, err)
	got = map[string]CustomCommandInfo{}
	for _, c := range svc.CommandsForThread(th) {
		got[c.Name] = c
	}
	assert.Equal(t, "project shared", got["shared"].Description)
	assert.Equal(t, "project", got["shared"].Scope)

	// A skill from the repo or home runs like any other.
	assert.Equal(t, cmdCustom, parseCommandWith("/personal now", commandNames(svc.CommandsForThread(th))).kind)
}

func TestProjectCanTurnOffRepoAndHomeSkills(t *testing.T) {
	f, svc := newServiceFixture(t, testHost{}, (&commandAgent{}).script, func(c *coordtest.Turn) error {
		c.Reply("ok")
		return nil
	})
	home := t.TempDir()
	svc.UserHome = home
	th := folderChat(t, f, svc, FolderThreadSpec{})
	write := func(root, name string) {
		t.Helper()
		p := filepath.Join(root, ".claude", "skills", name, "SKILL.md")
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte("---\nname: "+name+"\ndescription: d\n---\nbody"), 0o644))
	}
	write(th.Cwd, "from-repo")
	write(home, "from-home")
	names := func() map[string]bool {
		m := map[string]bool{}
		for _, c := range svc.CommandsForThread(th) {
			m[c.Name] = true
		}
		return m
	}
	require.True(t, names()["from-repo"] && names()["from-home"], "both are read by default")

	p, err := f.store.GetProject(th.ProjectID)
	require.NoError(t, err)
	p.SkillsRepoOff = true
	require.NoError(t, f.store.SaveProject(p))
	assert.False(t, names()["from-repo"], "the repository's skills are off")
	assert.True(t, names()["from-home"])

	p.SkillsRepoOff, p.SkillsHomeOff = false, true
	require.NoError(t, f.store.SaveProject(p))
	assert.True(t, names()["from-repo"])
	assert.False(t, names()["from-home"], "the home directory's skills are off")
	// The switch also stops a typed command: it is no longer one.
	assert.NotEqual(t, cmdCustom, parseCommandWith("/from-home", commandNames(svc.CommandsForThread(th))).kind)
}

func TestSkillSourcesListEachPlaceWithItsCountAndSwitch(t *testing.T) {
	f, svc := newServiceFixture(t, testHost{}, (&commandAgent{}).script, func(c *coordtest.Turn) error {
		c.Reply("ok")
		return nil
	})
	home := t.TempDir()
	svc.UserHome = home
	th := folderChat(t, f, svc, FolderThreadSpec{})
	p, err := f.store.GetProject(th.ProjectID)
	require.NoError(t, err)
	repo := t.TempDir()
	p.PrimaryRepoPath = repo
	p.SkillsHomeOff = true
	require.NoError(t, f.store.SaveProject(p))
	put := func(root, scope, name string) {
		t.Helper()
		path := filepath.Join(root, scope, name, "SKILL.md")
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte("---\nname: "+name+"\ndescription: d\n---\nbody"), 0o644))
	}
	put(repo, ".claude/skills", "one")
	put(repo, ".agents/skills", "two")
	put(home, ".claude/skills", "three")

	got := svc.SkillSources(p)
	by := map[string]SkillSource{}
	for _, s := range got {
		by[s.Scope+"|"+s.Path] = s
	}
	r := by["repo|"+filepath.Join(repo, ".claude", "skills")]
	assert.Equal(t, 1, r.Count)
	assert.True(t, r.Enabled)
	h := by["user|"+filepath.Join(home, ".claude", "skills")]
	assert.Equal(t, 1, h.Count, "a switched-off source still says what it holds")
	assert.False(t, h.Enabled)
	assert.Equal(t, 1, by["repo|"+filepath.Join(repo, ".agents", "skills")].Count)
	assert.Contains(t, by, "project|"+svc.Layout.SkillsDir(p.ID), "the project's own folder is listed")
}
