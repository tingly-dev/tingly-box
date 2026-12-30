package agent

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	serverconfig "github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// Moved from internal/tbclient when that package was removed.

func ccMainRule(uuid, requestModel string) typ.Rule {
	return typ.Rule{UUID: uuid, Scenario: typ.ScenarioClaudeCode, RequestModel: requestModel, Active: true}
}

func envListMap(list []string) map[string]string {
	kv := map[string]string{}
	for _, e := range list {
		if k, v, ok := strings.Cut(e, "="); ok {
			kv[k] = v
		}
	}
	return kv
}

func TestClaudeCodeDefaultModel(t *testing.T) {
	flagged := ccMainRule("builtin:claude_code:cc", "cc")
	flagged.Flags.Context1M = true
	suffixed := ccMainRule("builtin:claude_code:cc", "team/coder[1m]")
	suffixed.Flags.Context1M = true
	inactive := ccMainRule("built-in-cc", "should/not/use")
	inactive.Active = false

	for name, tc := range map[string]struct {
		rules []typ.Rule
		want  string
	}{
		"seeded default":           {nil, "cc"},
		"legacy unified rule":      {[]typ.Rule{ccMainRule("built-in-cc", "team/coder[1m]")}, "team/coder[1m]"},
		"modern wins over legacy":  {[]typ.Rule{ccMainRule("builtin:claude_code:cc", "modern/model"), ccMainRule("built-in-cc", "legacy/model")}, "modern/model"},
		"context1M adds suffix":    {[]typ.Rule{flagged}, "cc[1m]"},
		"context1M suffix once":    {[]typ.Rule{suffixed}, "team/coder[1m]"},
		"inactive rule ignored":    {[]typ.Rule{inactive}, "cc"},
		"split slots keep default": {[]typ.Rule{ccMainRule("builtin:claude_code:cc", "cc"), ccMainRule("builtin:claude_code:opus", "vendor/smart")}, "cc"},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, ClaudeCodeDefaultModel(&serverconfig.Config{Rules: tc.rules}))
		})
	}
}

// The default env and the settings file resolve the default tier through the
// same slots, so they must agree.
func TestClaudeCodeDefaultModel_MatchesSettingsFile(t *testing.T) {
	flagged := ccMainRule("builtin:claude_code:haiku", "vendor/fast")
	flagged.Flags.Context1M = true
	for name, cfg := range map[string]*serverconfig.Config{
		"unified default": {},
		"unified rule":    {Rules: []typ.Rule{ccMainRule("built-in-cc", "team/coder")}},
		"split slots":     {Rules: []typ.Rule{ccMainRule("builtin:claude_code:cc", "vendor/default"), flagged, ccMainRule("built-in-cc-opus", "vendor/smart")}},
	} {
		t.Run(name, func(t *testing.T) {
			env := GenerateRoutingEnv(cfg, "http://localhost:12580", "tok", "claude_code", false)
			// An unset ANTHROPIC_MODEL means the default is the sonnet slot.
			want := env["ANTHROPIC_MODEL"]
			if want == "" {
				want = env["ANTHROPIC_DEFAULT_SONNET_MODEL"]
			}
			assert.Equal(t, want, ClaudeCodeDefaultModel(cfg))
		})
	}
}

func TestClaudeCodeDefaultEnv_RoutesThroughGateway(t *testing.T) {
	useHome(t)
	cfg := &serverconfig.Config{ServerPort: 9000, Rules: []typ.Rule{ccMainRule("built-in-cc", "cc")}}
	list, err := ClaudeCodeDefaultEnv(cfg)
	require.NoError(t, err)

	kv := envListMap(list)
	assert.Equal(t, "http://localhost:9000/tingly/claude_code", kv["ANTHROPIC_BASE_URL"])
	// The sonnet slot follows the default, so ANTHROPIC_MODEL stays unset and
	// Claude Code's /model picker ticks "Default".
	assert.NotContains(t, kv, "ANTHROPIC_MODEL")
	assert.Equal(t, "cc", kv["ANTHROPIC_DEFAULT_SONNET_MODEL"])
	assert.Equal(t, "cc", kv["ANTHROPIC_DEFAULT_OPUS_MODEL"])
	assert.Contains(t, kv, "ANTHROPIC_AUTH_TOKEN")
}

// A server started with --host 0.0.0.0 resolves ServerHost to a LAN address,
// but a sandboxed Projects thread only reaches the host's loopback: the env
// must point at the listen address (LocalBaseURL), here localhost.
func TestClaudeCodeDefaultEnv_WildcardListenHostUsesLoopback(t *testing.T) {
	useHome(t)
	cfg := &serverconfig.Config{ServerHost: "192.168.1.20", ServerListenHost: "0.0.0.0", ServerPort: 23580}
	list, err := ClaudeCodeDefaultEnv(cfg)
	require.NoError(t, err)
	kv := envListMap(list)
	assert.Equal(t, "http://localhost:23580/tingly/claude_code", kv["ANTHROPIC_BASE_URL"])
	assert.Equal(t, "http://localhost:23580", kv["TINGLY_API_URL"])
}
