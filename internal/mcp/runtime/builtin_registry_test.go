package runtime

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	mcptools "github.com/tingly-dev/tingly-box/internal/mcp/tools"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

func TestRegisterBuiltinTools_OptionalSearchKey(t *testing.T) {
	for _, tc := range []struct {
		name       string
		processKey string
		configured string
		want       string
	}{
		{"no key", "", "", ""},
		{"legacy missing reference", "", "${SERPER_API_KEY}", ""},
		{"legacy dollar reference", "", "$SERPER_API_KEY", ""},
		{"inherited key", "system-test-key", "", "${SERPER_API_KEY}"},
		{"configured key", "system-test-key", "source-test-key", "source-test-key"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("SERPER_API_KEY", tc.processKey)
			if tc.processKey == "" {
				require.NoError(t, os.Unsetenv("SERPER_API_KEY"))
			}
			env := map[string]string{}
			if tc.configured != "" {
				env["SERPER_API_KEY"] = tc.configured
			}
			cfg := &typ.MCPRuntimeConfig{Sources: []typ.MCPSourceConfig{{
				ID: mcptools.BuiltinWebtoolsSourceID, Enabled: typ.BoolPtr(true),
				Tools: []string{mcptools.BuiltinWebFetchToolName}, Env: env,
			}}}
			require.NoError(t, RegisterBuiltinTools(func() *typ.MCPRuntimeConfig { return cfg }, func(_ string, value interface{}) error {
				cfg = value.(*typ.MCPRuntimeConfig)
				return nil
			}))
			require.Equal(t, tc.want, cfg.Sources[0].Env["SERPER_API_KEY"])
			require.Empty(t, ValidateEnabledMCPSourceEnvRefs(cfg.Sources), "fetch must remain configurable without a search key")
		})
	}
}

func TestRegisterBuiltinTools_RestartPreservesAccessPolicies(t *testing.T) {
	t.Setenv("SERPER_API_KEY", "")
	profiles := []typ.MCPProfile{{ID: "reader", Tools: []typ.MCPProfileTool{{Name: NormalizeToolName("webtools", "fetch")}}}}
	cfg := &typ.MCPRuntimeConfig{Profiles: profiles, Sources: []typ.MCPSourceConfig{
		{
			ID: mcptools.BuiltinWebtoolsSourceID, Name: "Public reader", Enabled: typ.BoolPtr(false),
			Usage: &typ.MCPToolUsage{Client: false, Gateway: true},
			ToolPolicies: map[string]typ.MCPToolPolicy{mcptools.BuiltinWebFetchToolName: {
				Enabled: typ.BoolPtr(false), Usage: &typ.MCPToolUsage{Client: true, Gateway: false},
			}},
		},
		{
			ID: mcptools.BuiltinAdvisorSourceID, Name: "Private reviewer", Enabled: typ.BoolPtr(true),
			Origin: "builtin", Transport: mcptools.TransportInProcess,
			Usage: &typ.MCPToolUsage{Client: false, Gateway: false},
			ToolPolicies: map[string]typ.MCPToolPolicy{mcptools.BuiltinAdvisorToolName: {
				Enabled: typ.BoolPtr(false), Usage: &typ.MCPToolUsage{Client: false, Gateway: true},
			}},
		},
	}}
	webUsage, webPolicies := *cfg.Sources[0].Usage, cfg.Sources[0].ToolPolicies
	advisorUsage, advisorPolicies := *cfg.Sources[1].Usage, cfg.Sources[1].ToolPolicies
	for range 3 {
		require.NoError(t, RegisterBuiltinTools(func() *typ.MCPRuntimeConfig { return cfg }, func(_ string, value interface{}) error {
			cfg = value.(*typ.MCPRuntimeConfig)
			return nil
		}))
		require.False(t, *cfg.Sources[0].Enabled)
		require.Equal(t, "Public reader", cfg.Sources[0].Name)
		require.Equal(t, webUsage, *cfg.Sources[0].Usage)
		require.Equal(t, webPolicies, cfg.Sources[0].ToolPolicies)
		require.True(t, *cfg.Sources[1].Enabled)
		require.Equal(t, "Private reviewer", cfg.Sources[1].Name)
		require.Equal(t, advisorUsage, *cfg.Sources[1].Usage)
		require.Equal(t, advisorPolicies, cfg.Sources[1].ToolPolicies)
		require.Equal(t, profiles, cfg.Profiles)
	}
}

func TestRegisterBuiltinTools_RegistersWebtoolsSources(t *testing.T) {
	var saved *typ.MCPRuntimeConfig
	err := RegisterBuiltinTools(
		func() *typ.MCPRuntimeConfig { return &typ.MCPRuntimeConfig{} },
		func(_ string, config interface{}) error {
			cfg, ok := config.(*typ.MCPRuntimeConfig)
			require.True(t, ok)
			saved = cfg
			return nil
		},
	)
	require.NoError(t, err)
	require.NotNil(t, saved)
	// The two web-tool sources, the GitHub (gh) source and the in-process Images and Advisor sources
	// are seeded.
	require.Len(t, saved.Sources, 5)

	var webtools, serverWebtools *typ.MCPSourceConfig
	for i := range saved.Sources {
		switch saved.Sources[i].ID {
		case mcptools.BuiltinWebtoolsSourceID:
			webtools = &saved.Sources[i]
		case mcptools.ServerWebtoolsSourceID:
			serverWebtools = &saved.Sources[i]
		}
	}
	require.NotNil(t, webtools)
	require.NotNil(t, serverWebtools)
}

// A record left by the retired gateway Advisor (no transport, enabled, with
// its old settings block) must become a valid, switched-off in-process source
// on the next boot, however the config got that way (#3262).
func TestRegisterBuiltinTools_ReplacesLegacyAdvisorRecord(t *testing.T) {
	cfg := &typ.MCPRuntimeConfig{Sources: []typ.MCPSourceConfig{{
		ID: mcptools.BuiltinAdvisorSourceID, Name: "Built-in Adviser", Enabled: typ.BoolPtr(true),
		Visibility: typ.ToolVisibilityServer, Tools: []string{"advisor"},
		ToolPolicies: map[string]typ.MCPToolPolicy{"advisor": {Enabled: typ.BoolPtr(true)}},
	}}}
	require.NoError(t, RegisterBuiltinTools(func() *typ.MCPRuntimeConfig { return cfg }, func(_ string, value interface{}) error {
		cfg = value.(*typ.MCPRuntimeConfig)
		return nil
	}))
	var advisor *typ.MCPSourceConfig
	for i := range cfg.Sources {
		if cfg.Sources[i].ID == mcptools.BuiltinAdvisorSourceID {
			require.Nil(t, advisor, "exactly one advisor source")
			advisor = &cfg.Sources[i]
		}
	}
	require.NotNil(t, advisor)
	require.Equal(t, mcptools.TransportInProcess, advisor.Transport)
	require.Equal(t, "builtin", advisor.Origin)
	require.Equal(t, typ.ToolVisibilityClient, advisor.Visibility)
	require.False(t, typ.IsMCPSourceEnabled(*advisor), "the old switch meant something else; start off")
	require.Empty(t, advisor.ToolPolicies)
	require.Equal(t, mcptools.BuiltinAdvisorSourceName, advisor.Name)
}

func registerOnce(t *testing.T, cfg *typ.MCPRuntimeConfig) *typ.MCPRuntimeConfig {
	t.Helper()
	var saved *typ.MCPRuntimeConfig
	require.NoError(t, RegisterBuiltinTools(
		func() *typ.MCPRuntimeConfig { return cfg },
		func(_ string, config interface{}) error { saved = config.(*typ.MCPRuntimeConfig); return nil },
	))
	return saved
}

func findSource(cfg *typ.MCPRuntimeConfig, id string) *typ.MCPSourceConfig {
	for i := range cfg.Sources {
		if cfg.Sources[i].ID == id {
			return &cfg.Sources[i]
		}
	}
	return nil
}

// The built-in GitHub source runs `<this binary> mcp-github` over stdio, wears
// the github preset (so the fixed subset and the repository scopes apply to it
// as to the hosted server), and is off until the user turns it on.
func TestRegisterBuiltinTools_GitHubSourceIsOffByDefaultAndPreset(t *testing.T) {
	src := findSource(registerOnce(t, &typ.MCPRuntimeConfig{}), mcptools.BuiltinGitHubSourceID)
	require.NotNil(t, src)
	require.Equal(t, "stdio", src.Transport)
	require.Equal(t, []string{"mcp-github"}, src.Args)
	require.NotEmpty(t, src.Command)
	require.Equal(t, mcptools.GitHubPreset, src.Preset)
	require.Equal(t, "builtin", src.Origin)
	require.NotNil(t, src.Enabled)
	require.False(t, *src.Enabled)
}

// Whatever the user set on the source survives a restart, Env (GH_TOKEN,
// GH_HOST) included; only the wiring is rewritten.
func TestRegisterBuiltinTools_GitHubSourceKeepsUserChoices(t *testing.T) {
	on := true
	cfg := &typ.MCPRuntimeConfig{Sources: []typ.MCPSourceConfig{{
		ID: mcptools.BuiltinGitHubSourceID, Name: "My GitHub", Transport: "stdio",
		Command: "/old/path/tingly-box", Args: []string{"mcp-github"},
		Enabled: &on, Visibility: typ.ToolVisibilityServer,
		Env:          map[string]string{"GH_TOKEN": "t", "GH_HOST": "ghe.example.com"},
		Tools:        []string{"get_me"},
		ToolPolicies: map[string]typ.MCPToolPolicy{"get_me": {Enabled: typ.BoolPtr(false)}},
	}}}
	src := findSource(registerOnce(t, cfg), mcptools.BuiltinGitHubSourceID)
	require.NotNil(t, src)
	require.Equal(t, map[string]string{"GH_TOKEN": "t", "GH_HOST": "ghe.example.com"}, src.Env)
	require.True(t, *src.Enabled)
	require.Equal(t, typ.ToolVisibilityServer, src.Visibility)
	require.Equal(t, "My GitHub", src.Name)
	require.Equal(t, []string{"get_me"}, src.Tools)
	require.Contains(t, src.ToolPolicies, "get_me")
	require.NotEqual(t, "/old/path/tingly-box", src.Command, "the wiring follows the running binary")
	require.Equal(t, mcptools.GitHubPreset, src.Preset)
}
