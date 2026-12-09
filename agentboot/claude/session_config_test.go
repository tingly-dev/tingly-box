package claude

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/agentboot"
)

func render(t *testing.T, c agentboot.SessionConfig) map[string]any {
	t.Helper()
	b, err := (&Agent{}).RenderSessionConfig(c)
	require.NoError(t, err)
	var doc map[string]any
	require.NoError(t, json.Unmarshal(b, &doc))
	return doc
}

func TestRenderSessionConfig_KeepsTheBaseAndAddsInOrder(t *testing.T) {
	base := filepath.Join(t.TempDir(), "base.json")
	require.NoError(t, os.WriteFile(base, []byte(`{"env":{"A":"1"},"permissions":{"allow":["Bash(ls)"]},"autoMode":{"environment":["mine"]}}`), 0o644))
	doc := render(t, agentboot.SessionConfig{
		Base:        base,
		MemoryDir:   "/mem",
		Directories: []string{"/lib", "/mem", "/lib"},
		Shared:      []agentboot.SharedDir{{Path: "/lib", About: "about", Writes: "writes"}},
		Readable:    []string{"/proj/"},
		Allow:       []string{"Bash(git push origin x)"},
		Ask:         []string{"Bash(gh pr merge)"},
		Isolated:    true,
		HostTools:   []string{"tingly-projects"},
		Granted:     []agentboot.Grant{{Rule: "Bash(make:*)"}, {Command: "npm test && npm run lint"}},
	})
	perms := doc["permissions"].(map[string]any)
	assert.Equal(t, map[string]any{"A": "1"}, doc["env"], "the base stays")
	assert.Equal(t, "/mem", doc["autoMemoryDirectory"])
	assert.Equal(t, "refuse", doc["crossSessionInbound"])
	assert.Equal(t, []any{"/lib", "/mem"}, perms["additionalDirectories"])
	assert.Equal(t, []any{
		"Bash(ls)", "Read(//lib/**)", "Edit(//lib/**)", "Read(//proj/**)", "Bash(git push origin x)",
		"mcp__tingly-projects", "Bash(make:*)", "Bash(npm test && npm run lint)", "Bash(npm test)", "Bash(npm run lint)",
	}, perms["allow"])
	assert.Equal(t, []any{"Bash(gh pr merge)", "SendMessage"}, perms["ask"])
	assert.Equal(t, []any{"ListAgents"}, perms["deny"])
	auto := doc["autoMode"].(map[string]any)
	assert.Equal(t, []any{"mine", "about"}, auto["environment"])
	assert.Equal(t, []any{"$defaults", "writes"}, auto["allow"])
}

func TestRenderSessionConfig_ABaseItCannotReadIsAnError(t *testing.T) {
	_, err := (&Agent{}).RenderSessionConfig(agentboot.SessionConfig{Base: filepath.Join(t.TempDir(), "missing.json")})
	assert.Error(t, err)
}
