package claude

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRealClaudeLoadsSkillsOfAddDirsOnly runs the installed `claude` to check
// what Projects relies on: Claude Code loads the .claude/skills of a directory
// passed with --add-dir, and not of one only listed in the settings'
// permissions.additionalDirectories (true on 2.1.337). Rerun it when Claude
// Code is upgraded:
//
//	TINGLY_REAL_CLAUDE=1 go test -run TestRealClaudeLoadsSkillsOfAddDirsOnly ./agentboot/claude/
//
// It is offline: the model URL is dead and retries are off, so the CLI exits
// after its first line (system/init), which lists the skills it loaded. HOME
// is a temporary directory and the auto-updater is off.
func TestRealClaudeLoadsSkillsOfAddDirsOnly(t *testing.T) {
	if os.Getenv("TINGLY_REAL_CLAUDE") == "" {
		t.Skip("set TINGLY_REAL_CLAUDE=1 to run the installed claude")
	}
	bin, err := exec.LookPath("claude")
	require.NoError(t, err)

	root := t.TempDir()
	skill := func(dir, name string) string {
		path := filepath.Join(dir, ".claude", "skills", name)
		require.NoError(t, os.MkdirAll(path, 0o755))
		body := fmt.Sprintf("---\nname: %s\ndescription: probe skill\n---\nSay %s.\n", name, name)
		require.NoError(t, os.WriteFile(filepath.Join(path, "SKILL.md"), []byte(body), 0o644))
		return dir
	}
	cwd := skill(filepath.Join(root, "cwd"), "probe-cwd")
	added := skill(filepath.Join(root, "added"), "probe-added")
	listed := skill(filepath.Join(root, "listed"), "probe-listed")
	home := filepath.Join(root, "home")
	require.NoError(t, os.MkdirAll(home, 0o755))
	settings := filepath.Join(root, "settings.json")
	doc, _ := json.Marshal(map[string]any{"permissions": map[string]any{"additionalDirectories": []string{listed}}})
	require.NoError(t, os.WriteFile(settings, doc, 0o644))

	args := append([]string{"-p", "hi", "--output-format", "stream-json", "--verbose", "--max-turns", "1"},
		BuildCommonArgs(Config{}, CommonOptions{AddDirs: []string{added}, SettingsPath: settings})...)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = cwd
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"), "HOME=" + home, "DISABLE_AUTOUPDATER=1",
		"ANTHROPIC_BASE_URL=http://127.0.0.1:9", "ANTHROPIC_API_KEY=dead", "CLAUDE_CODE_MAX_RETRIES=0",
	}
	cmd.Stdin = bytes.NewReader(nil)
	out, _ := cmd.Output() // exits non-zero: the model is unreachable

	first, _, _ := bytes.Cut(out, []byte("\n"))
	var init struct {
		Subtype string   `json:"subtype"`
		Version string   `json:"claude_code_version"`
		Skills  []string `json:"skills"`
	}
	require.NoError(t, json.Unmarshal(first, &init), "first line: %s", first)
	require.Equal(t, "init", init.Subtype)
	t.Logf("claude %s skills: %v", init.Version, init.Skills)
	assert.True(t, slices.Contains(init.Skills, "probe-cwd"), "the working directory's skills")
	assert.True(t, slices.Contains(init.Skills, "probe-added"), "an --add-dir directory's skills: Projects passes a project's other directories this way")
	if slices.Contains(init.Skills, "probe-listed") {
		t.Logf("claude %s now also loads skills of settings' additionalDirectories; --add-dir is no longer the only way", init.Version)
	}
}
