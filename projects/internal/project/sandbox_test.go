package project

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/agentboot"
	"github.com/tingly-dev/agentboot/claude/session"
	"github.com/tingly-dev/agentboot/engine/enginetest"
	"github.com/tingly-dev/tingly-box/projects/internal/project/gitcli"
	"github.com/tingly-dev/tingly-box/sandbox"
)

func TestToolchainDirsKeepToolsNotHomes(t *testing.T) {
	home := "/home/u"
	got := toolchainDirs(home, strings.Join([]string{
		"/usr/bin",
		"/home/u/.nvm/versions/node/v22/bin",
		"/home/u/.local/bin",
		"/home/u/.cargo/bin",
		"/home/u/bin",
		"/home/u/go/bin",
		"/home/u/.nvm/versions/node/v22/bin",
	}, ":"))
	assert.Equal(t, []string{
		"/home/u/.nvm/versions/node/v22", // npm lives in ../lib
		"/home/u/.local/bin",             // not ~/.local (keyrings, state)
		"/home/u/.cargo/bin",             // not ~/.cargo (credentials.toml)
		"/home/u/bin",                    // not home itself
		"/home/u/go",
	}, got)
}

// optsSandbox is the sandbox a launch asks for in its LaunchExtra, or nil.
func optsSandbox(t *testing.T, opts agentboot.ExecutionOptions) *threadSandbox {
	t.Helper()
	s, err := launchSandbox(opts.LaunchExtra)
	require.NoError(t, err)
	return s
}

func mountOf(s *threadSandbox, path string) (sandbox.Mount, bool) {
	for _, m := range s.Policy.Storage.Mounts {
		if m.Path == path {
			return m, true
		}
	}
	return sandbox.Mount{}, false
}

func TestSandboxedThreadGetsItsWorkAndNothingElseWritable(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("bwrap is only shipped on Linux")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	f := newFixture(t, func(turn *enginetest.Turn) error { turn.Say("done", 1, 1); return nil })
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Title: "Fix login", Task: "fix"})
	require.NoError(t, err)
	f.report(t)

	_, opts, err := f.threads.turnLaunch(context.Background(), th.ID, th, f.project, false)
	require.NoError(t, err)
	assert.Nil(t, optsSandbox(t, opts), "a project runs threads on the host unless it says otherwise")

	f.project.ThreadSandbox = "bwrap"
	require.NoError(t, f.store.SaveProject(f.project))
	_, opts, err = f.threads.turnLaunch(context.Background(), th.ID, th, f.project, false)
	require.NoError(t, err)
	s := optsSandbox(t, opts)
	require.NotNil(t, s)
	assert.Equal(t, "bwrap", s.Runtime, "the runtime is named, never known")
	assert.Equal(t, ThreadPolicyLevels("bwrap"), s.Policy.Levels(), "the levels the settings show are the ones launched")
	assert.Equal(t, home, s.Policy.Storage.Home)

	m, ok := mountOf(s, th.Cwd)
	require.True(t, ok, "the thread's directory")
	assert.True(t, m.Writable)
	common := filepath.Join(f.project.Repos[0].Path, ".git")
	m, ok = mountOf(s, common)
	require.True(t, ok, "the repository's git directory, for commits")
	assert.True(t, m.Writable)
	for _, guarded := range []string{"config", "hooks"} {
		m, ok = mountOf(s, filepath.Join(common, guarded))
		require.True(t, ok, guarded)
		assert.False(t, m.Writable, "the host runs git there too: %s must not be the thread's to write", guarded)
	}
	m, ok = mountOf(s, f.threads.layout.LibraryDir(f.project.ID))
	require.True(t, ok)
	assert.True(t, m.Writable)
	m, ok = mountOf(s, opts.SettingsPath)
	require.True(t, ok)
	assert.False(t, m.Writable, "a thread must not rewrite its own permission rules")
	transcripts := filepath.Join(home, ".claude", "projects", session.ProjectDirName(th.Cwd))
	m, ok = mountOf(s, transcripts)
	require.True(t, ok, "its own transcripts, where the host reads them")
	assert.True(t, m.Writable)
	assert.DirExists(t, transcripts)
	_, ok = mountOf(s, filepath.Join(home, ".claude"))
	assert.False(t, ok, "not every session's transcripts")
	_, ok = mountOf(s, filepath.Join(home, ".claude", "settings.json"))
	assert.False(t, ok, "the user's settings may carry keys")

	for _, mt := range s.Policy.Storage.Mounts {
		if mt.Writable {
			assert.NotEqual(t, home, mt.Path, "home is never writable as a whole")
		}
	}
	gc := envValue(opts.Env, "GIT_CONFIG_GLOBAL")
	require.NotEmpty(t, gc, "commits need a name, not the host's whole git config")
	m, ok = mountOf(s, gc)
	require.True(t, ok)
	assert.False(t, m.Writable)
	keep := s.Policy.Credentials.Env
	assert.Contains(t, keep, "TMPDIR", "what the launch sets is kept")
	assert.Contains(t, keep, "GIT_CONFIG_GLOBAL")
	// The launch env is a sandboxed thread's only carrier for the resolved
	// agent config: its names (including the CLAUDE_CODE_* settings env) must
	// survive the env filter.
	assert.Contains(t, keep, "CLAUDE_CODE_*", "the CLAUDE_CODE_* settings env survives the filter")
	assert.Contains(t, keep, "ANTHROPIC_BASE_URL")
	assert.NotContains(t, keep, "GH_TOKEN")
	assert.NotContains(t, keep, "SSH_AUTH_SOCK")
}

func TestASandboxNotInTheBuildFailsTheTurn(t *testing.T) {
	f := newFixture(t, func(turn *enginetest.Turn) error { turn.Say("done", 1, 1); return nil })
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Title: "Fix login", Task: "fix"})
	require.NoError(t, err)
	f.report(t)
	f.project.ThreadSandbox = "firecracker"
	_, _, err = f.threads.turnLaunch(context.Background(), th.ID, th, f.project, false)
	require.Error(t, err, "never run on the host instead")
	assert.False(t, ValidSandbox("firecracker"))
	assert.True(t, ValidSandbox(""))
	assert.Equal(t, runtime.GOOS == "linux", ValidSandbox("bwrap"))
	assert.True(t, ValidSandbox(sandbox.HostName))
}

func TestHostGitDoesNotRunAThreadsFsmonitor(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	repo := newRepo(t)
	marker := filepath.Join(t.TempDir(), "ran")
	_, err := gitcli.Run(context.Background(), repo, "config", "core.fsmonitor", "touch "+marker+"; false")
	require.NoError(t, err)
	_, _ = gitcli.Run(context.Background(), repo, "status", "--porcelain")
	_, err = os.Stat(marker)
	assert.True(t, os.IsNotExist(err), "the host ran a command a sandboxed thread could have planted")
}

func TestHostEndpointsAreThePortsTheLaunchTalksTo(t *testing.T) {
	mcp := filepath.Join(t.TempDir(), "mcp.json")
	require.NoError(t, os.WriteFile(mcp, []byte(`{"mcpServers":{"tingly-projects":{"type":"http","url":"http://localhost:9100/mcp/t1"},"web":{"url":"https://example.com/mcp"}}}`), 0o600))
	opts := &agentboot.ExecutionOptions{
		Env:                      []string{"ANTHROPIC_BASE_URL=http://127.0.0.1:12580/tingly/claude_code", "PATH=/usr/bin", "OTHER=http://10.0.0.5:8080"},
		MCPConfigPath:            mcp,
		AdditionalMCPConfigPaths: []string{`{"mcpServers":{"x":{"url":"http://[::1]:7000/"}}}`},
	}
	assert.Equal(t, []sandbox.Endpoint{{Port: 7000}, {Port: 9100}, {Port: 12580}}, hostEndpoints(opts),
		"the host's loopback ports in the environment and MCP configuration, nothing else")
	assert.Equal(t, sandbox.NetworkInternet, threadPolicy("/h", nil, nil, hostEndpoints(opts), sandbox.Resources{Level: sandbox.ResourcesUnlimited}).Network.Level)
}

// guestSystem is a runtime with a system of its own, like a Linux guest on a Mac.
type guestSystem struct{}

func (guestSystem) Info() sandbox.Info {
	return sandbox.Info{Name: "guestsystem", Isolation: sandbox.IsolationVM, System: "linux", Supports: map[sandbox.Axis][]sandbox.Level{}}
}
func (guestSystem) Check(context.Context) error { return nil }
func (guestSystem) Start(context.Context, sandbox.Cmd, sandbox.Policy) (sandbox.Proc, error) {
	return nil, sandbox.ErrUnavailable
}

func init() { sandbox.Register(guestSystem{}) }

func TestARuntimeWithItsOwnSystemRunsTheToolsOfItsImage(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", filepath.Join(home, ".local", "bin")+":/usr/bin")
	f := newFixture(t, func(turn *enginetest.Turn) error { turn.Say("done", 1, 1); return nil })
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Title: "Fix login", Task: "fix"})
	require.NoError(t, err)
	f.report(t)

	f.project.ThreadSandbox = "guestsystem"
	require.NoError(t, f.store.SaveProject(f.project))
	_, opts, err := f.threads.turnLaunch(context.Background(), th.ID, th, f.project, false)
	require.NoError(t, err)
	require.NotNil(t, optsSandbox(t, opts))
	assert.Equal(t, imagePath, envValue(opts.Env, "PATH"), "the image's tools, not the host's")
	_, ok := mountOf(optsSandbox(t, opts), filepath.Join(home, ".local", "bin"))
	assert.False(t, ok, "the host's executables do not run in the guest")
	_, ok = mountOf(optsSandbox(t, opts), th.Cwd)
	assert.True(t, ok, "the thread's work is still its own")
}
