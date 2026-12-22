package claude

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/agentboot"
)

// TestConfigDefaults tests default config creation
func TestConfigDefaults(t *testing.T) {
	config := DefaultConfig()

	assert.Equal(t, 100, config.StreamBufferSize)
	assert.Equal(t, PermissionModeDefault, config.PermissionMode)
	assert.Empty(t, config.Model)
}

func TestBuildCommonArgsLetsSettingsOwnPermissionMode(t *testing.T) {
	args := BuildCommonArgs(Config{}, CommonOptions{
		SettingsPath: "/tmp/profile/settings.json",
	})

	assert.Contains(t, args, "--settings")
	assert.NotContains(t, args, "--permission-mode")
}

// A bounded run names the tools that exist in it and leaves the user's own
// rules, hooks and MCP servers out.
func TestDriverBuildArgsBoundsTools(t *testing.T) {
	d := NewDriver(DefaultConfig())
	args, err := d.buildArgs(agentboot.OutputFormatStreamJSON, "hi", agentboot.ExecutionOptions{
		Tools: []string{"Read", "Edit"}, SafeMode: true, SettingSources: new(string),
	}, DefaultConfig(), false)
	require.NoError(t, err)
	at := slices.Index(args, "--tools")
	require.GreaterOrEqual(t, at, 0, args)
	assert.Equal(t, "Read,Edit", args[at+1])
	assert.Contains(t, args, "--safe-mode")
	assert.Contains(t, args, "--setting-sources=")

	args, err = d.buildArgs(agentboot.OutputFormatStreamJSON, "hi", agentboot.ExecutionOptions{}, DefaultConfig(), false)
	require.NoError(t, err)
	assert.NotContains(t, args, "--tools")
	assert.NotContains(t, args, "--safe-mode")
	assert.NotContains(t, strings.Join(args, " "), "--setting-sources")
}

// TestCompareVersions tests version comparison
func TestCompareVersions(t *testing.T) {
	tests := []struct {
		name     string
		v1       string
		v2       string
		expected int
	}{
		{"Equal versions", "1.0.0", "1.0.0", 0},
		{"v1 greater", "1.2.0", "1.0.0", 1},
		{"v2 greater", "1.0.0", "1.2.0", -1},
		{"Different major", "2.0.0", "1.9.9", 1},
		{"Minor version only", "1.5", "1.4", 1},
		{"Patch version only", "1.0.5", "1.0.4", 1},
		{"v1 unknown", "unknown", "1.0.0", -1},
		{"v2 unknown", "1.0.0", "unknown", 1},
		{"Both unknown", "unknown", "unknown", 0},
		{"Different lengths", "1.0", "1.0.0", 0},
		{"Different lengths v1 greater", "1.0.1", "1.0", 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := compareVersions(tt.v1, tt.v2)
			assert.Equal(t, tt.expected, result)
		})
	}
}

// TestParseVersion tests version parsing
func TestParseVersion(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{"Standard version", "Claude CLI v1.0.0", "1.0.0"},
		{"No prefix", "1.2.3", "1.2.3"},
		{"With extra text", "Claude Code CLI version 2.0.0-beta", "2.0.0-beta"},
		{"Multi-word", "Claude CLI 1.5.0\nSome other text", "1.5.0"},
		{"Just version number", "3.0.0", "3.0.0"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := parseVersion(tt.input)
			assert.Equal(t, tt.expected, result)
		})
	}
}

// TestCLIDiscovery tests CLI discovery
func TestCLIDiscovery(t *testing.T) {
	discovery := NewCLIDiscovery()

	// Test 1: Invalidate cache
	t.Run("InvalidateCache", func(t *testing.T) {
		// This should not panic
		discovery.InvalidateCache()
	})

	// Test 2: Get clean env
	t.Run("GetCleanEnv", func(t *testing.T) {
		env, err := discovery.GetCleanEnv(context.Background())
		assert.NoError(t, err)
		assert.NotEmpty(t, env)

		// Check that PATH exists
		foundPath := false
		for _, e := range env {
			if strings.HasPrefix(e, "PATH=") {
				foundPath = true
				// Check that local node_modules is not in PATH
				assert.NotContains(t, e, "node_modules")
			}
		}
		assert.True(t, foundPath, "PATH should be in environment")
	})
}

// TestMergeEnv tests environment variable merging
func TestMergeEnv(t *testing.T) {
	base := []string{
		"PATH=/usr/bin:/bin",
		"HOME=/root",
		"EXISTING=value",
	}

	custom := []string{
		"NEW_VAR=new_value",
		"EXISTING=overridden",
	}

	result := MergeEnv(base, custom)

	// Check that all variables are present
	resultMap := make(map[string]string)
	for _, e := range result {
		parts := strings.SplitN(e, "=", 2)
		if len(parts) == 2 {
			resultMap[parts[0]] = parts[1]
		}
	}

	assert.Equal(t, "/usr/bin:/bin", resultMap["PATH"])
	assert.Equal(t, "/root", resultMap["HOME"])
	assert.Equal(t, "new_value", resultMap["NEW_VAR"])
	assert.Equal(t, "overridden", resultMap["EXISTING"])
}

// TestFormatEnv tests environment variable formatting
func TestFormatEnv(t *testing.T) {
	result := FormatEnv("TEST_KEY", "test_value")
	assert.Equal(t, "TEST_KEY=test_value", result)
}

// TestDriverBuildArgs tests Driver.buildArgs with various options
func TestDriverBuildArgs(t *testing.T) {
	tests := []struct {
		name           string
		config         Config
		opts           agentboot.ExecutionOptions
		expectedSubstr []string
	}{
		{
			name:   "Model selection",
			config: Config{Model: "claude-sonnet-4-6"},
			opts: agentboot.ExecutionOptions{
				OutputFormat: agentboot.OutputFormatStreamJSON,
			},
			expectedSubstr: []string{"--model", "claude-sonnet-4-6"},
		},
		{
			name:   "Continue conversation",
			config: Config{ContinueConversation: true},
			opts: agentboot.ExecutionOptions{
				OutputFormat: agentboot.OutputFormatStreamJSON,
			},
			expectedSubstr: []string{"--continue"},
		},
		{
			name:   "Custom system prompt",
			config: Config{CustomSystemPrompt: "Custom prompt"},
			opts: agentboot.ExecutionOptions{
				OutputFormat: agentboot.OutputFormatStreamJSON,
			},
			expectedSubstr: []string{"--system-prompt", "Custom prompt"},
		},
		{
			name:   "Allowed tools",
			config: Config{AllowedTools: []string{"bash", "editor"}},
			opts: agentboot.ExecutionOptions{
				OutputFormat: agentboot.OutputFormatStreamJSON,
			},
			expectedSubstr: []string{"--allowedTools", "bash,editor"},
		},
		{
			name:   "Resume session",
			config: Config{},
			opts: agentboot.ExecutionOptions{
				OutputFormat: agentboot.OutputFormatStreamJSON,
				SessionID:    "session-123",
				Resume:       true,
			},
			expectedSubstr: []string{"--resume", "session-123"},
		},
		{
			name:   "Permission mode auto",
			config: Config{PermissionMode: PermissionModeAuto},
			opts: agentboot.ExecutionOptions{
				OutputFormat: agentboot.OutputFormatStreamJSON,
			},
			expectedSubstr: []string{"--permission-mode", "auto"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			driver := NewDriver(tt.config)
			format := tt.opts.OutputFormat
			if format == "" {
				format = agentboot.OutputFormatStreamJSON
			}
			args, err := driver.buildArgs(format, "test prompt", tt.opts, tt.config, false)
			require.NoError(t, err)
			argsStr := strings.Join(args, " ")
			for _, substr := range tt.expectedSubstr {
				assert.Contains(t, argsStr, substr)
			}
		})
	}
}

// An output style ends the system prompt the session runs with: after a
// replaced one (--system-prompt), else after what is appended to Claude
// Code's own. Claude Code's native outputStyle setting is not used: it
// reaches the model as a reminder message, and its built-in texts are
// written for coding sessions (projects/.design/output-style.md).
func TestOutputStyleEndsTheSystemPrompt(t *testing.T) {
	argAfter := func(args []string, flag string) (string, bool) {
		i := slices.Index(args, flag)
		if i < 0 || i+1 >= len(args) {
			return "", false
		}
		return args[i+1], true
	}
	build := func(opts agentboot.ExecutionOptions) []string {
		args, err := NewDriver(Config{}).buildArgs(agentboot.OutputFormatStreamJSON, "hi", opts, Config{}, false)
		require.NoError(t, err)
		return args
	}

	args := build(agentboot.ExecutionOptions{CustomSystemPrompt: "You coordinate.", OutputStyle: "Be brief."})
	got, _ := argAfter(args, "--system-prompt")
	assert.Equal(t, "You coordinate.\n\nBe brief.", got)
	assert.NotContains(t, args, "--append-system-prompt")

	args = build(agentboot.ExecutionOptions{AppendSystemPrompt: "You are a thread.", OutputStyle: "Be brief."})
	got, _ = argAfter(args, "--append-system-prompt")
	assert.Equal(t, "You are a thread.\n\nBe brief.", got)
	assert.NotContains(t, args, "--system-prompt")

	args = build(agentboot.ExecutionOptions{OutputStyle: "Be brief."})
	got, _ = argAfter(args, "--append-system-prompt")
	assert.Equal(t, "Be brief.", got)

	args = build(agentboot.ExecutionOptions{AppendSystemPrompt: "You are a thread."})
	got, _ = argAfter(args, "--append-system-prompt")
	assert.Equal(t, "You are a thread.", got, "no style adds nothing")
}

// TestDriverBuildMCPArgs tests MCP argument building via BuildCommonArgs
func TestDriverBuildMCPArgs(t *testing.T) {
	config := Config{
		MCPServers: map[string]interface{}{
			"filesystem": map[string]interface{}{
				"command": "npx",
			},
			"brave-search": map[string]interface{}{
				"apiKey": "test-key",
			},
		},
	}

	args := BuildCommonArgs(config, CommonOptions{})
	argsStr := strings.Join(args, " ")
	assert.Contains(t, argsStr, "--mcp-config")
	assert.Contains(t, argsStr, "filesystem")
	assert.Contains(t, argsStr, "brave-search")
}

func TestMCPConfigPathsAreAddedAlongsideConfiguredServers(t *testing.T) {
	args := BuildCommonArgs(Config{MCPServers: map[string]interface{}{"existing": map[string]interface{}{"command": "example"}}}, CommonOptions{
		MCPConfigPath:            "/private/projects-mcp.json",
		AdditionalMCPConfigPaths: []string{"/private/profile-mcp.json"},
		SettingsPath:             "/private/settings.json",
	})
	index := slices.Index(args, "--mcp-config")
	require.GreaterOrEqual(t, index, 0)
	require.GreaterOrEqual(t, len(args), index+6)
	assert.Contains(t, args[index+1], "existing")
	assert.Equal(t, []string{"/private/projects-mcp.json", "/private/profile-mcp.json", "--settings", "/private/settings.json"}, args[index+2:index+6])
}

func TestAddDirsBecomeOneAddDirFlagEach(t *testing.T) {
	driver := &Driver{}
	built, err := driver.buildArgs(agentboot.OutputFormatText, "hi", agentboot.ExecutionOptions{AddDirs: []string{"/repo/b", "/repo/c"}}, Config{}, false)
	require.NoError(t, err)
	i := slices.Index(built, "--add-dir")
	require.GreaterOrEqual(t, i, 0, "Claude Code loads skills of extra directories only from --add-dir")
	require.GreaterOrEqual(t, len(built), i+4)
	assert.Equal(t, []string{"--add-dir", "/repo/b", "--add-dir", "/repo/c"}, built[i:i+4])
	assert.NotContains(t, BuildCommonArgs(Config{}, CommonOptions{}), "--add-dir")
}

func TestBuildCommonArgsEffort(t *testing.T) {
	driver := &Driver{}
	built, err := driver.buildArgs(agentboot.OutputFormatText, "hi", agentboot.ExecutionOptions{Effort: "high"}, Config{}, false)
	require.NoError(t, err)
	assert.Contains(t, built, "--effort")
	assert.Contains(t, built, "high")
	assert.NotContains(t, BuildCommonArgs(Config{}, CommonOptions{}), "--effort")
	args := BuildCommonArgs(Config{}, CommonOptions{Effort: "high"})
	assert.Contains(t, args, "--effort")
	for i, v := range args {
		if v == "--effort" {
			require.Less(t, i+1, len(args))
			assert.Equal(t, "high", args[i+1])
		}
	}
}

// TestForkStartsANewSessionFromAnother: a fork resumes its source with
// --fork-session under its own pinned id, cut at ForkAt when given; Resume
// does not apply, and a later launch without ForkFrom resumes the fork.
func TestForkStartsANewSessionFromAnother(t *testing.T) {
	build := func(opts agentboot.ExecutionOptions) []string {
		args, err := NewDriver(Config{}).buildArgs(agentboot.OutputFormatStreamJSON, "hi", opts, Config{}, false)
		require.NoError(t, err)
		return args
	}
	window := func(args []string, flag string, n int) []string {
		i := slices.Index(args, flag)
		require.GreaterOrEqual(t, i, 0, "no %s in %q", flag, args)
		require.LessOrEqual(t, i+n, len(args))
		return args[i : i+n]
	}

	args := build(agentboot.ExecutionOptions{SessionID: "new", ForkFrom: "src", ForkAt: "msg-7", Resume: true})
	assert.Equal(t, []string{"--resume", "src"}, window(args, "--resume", 2))
	assert.Equal(t, []string{"--resume-session-at", "msg-7"}, window(args, "--resume-session-at", 2))
	assert.Equal(t, []string{"--fork-session", "--session-id", "new"}, window(args, "--fork-session", 3))
	assert.Equal(t, 1, countOf(args, "--resume"), "only the source is resumed")

	args = build(agentboot.ExecutionOptions{SessionID: "new", ForkFrom: "src"})
	assert.NotContains(t, args, "--resume-session-at")
	assert.Equal(t, []string{"--fork-session", "--session-id", "new"}, window(args, "--fork-session", 3))

	args = build(agentboot.ExecutionOptions{SessionID: "new", Resume: true})
	assert.Equal(t, []string{"--resume", "new"}, window(args, "--resume", 2))
	assert.NotContains(t, args, "--fork-session")
	assert.NotContains(t, args, "--session-id")
}

func countOf(args []string, s string) int {
	n := 0
	for _, a := range args {
		if a == s {
			n++
		}
	}
	return n
}
