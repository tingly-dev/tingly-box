package server

// Config apply harness: drives the apply endpoints end to end the way the
// Web UI does (real router, auth, rule and slot APIs, the same JSON bodies)
// against a server built in-process, with HOME pointed at a temp dir, then
// reads back the files written there. Every case also checks the invariant
// the Agent page relies on: right after an apply, the status endpoint says
// "applied".
//
// Add a case to configApplyCases: a name and a func driving an *applyHarness.
// script/ci/checks/harness-config-apply.sh runs this file on its own.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/internal/agent"
	"github.com/tingly-dev/tingly-box/internal/config"
	projectsmodule "github.com/tingly-dev/tingly-box/internal/server/module/projects"
)

const (
	ruleCC     = "builtin:claude_code:cc"
	ruleSonnet = "builtin:claude_code:sonnet"
	ruleHaiku  = "builtin:claude_code:haiku"
)

type applyHarness struct {
	t      *testing.T
	home   string
	cfg    *config.Config
	server *httptest.Server
	token  string
}

type harnessOptions struct {
	listenHost string // --host
	port       int    // --port
	// serverHost is what Start stores as ServerHost: --host resolved, so
	// 0.0.0.0 becomes a LAN address.
	serverHost string
}

func newApplyHarness(t *testing.T, opts harnessOptions) *applyHarness {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	cfg, err := config.NewConfig(config.WithConfigDir(filepath.Join(home, ".tingly-box")))
	require.NoError(t, err)
	t.Cleanup(func() { _ = cfg.CloseStores() })
	if opts.port != 0 {
		require.NoError(t, cfg.SetServerPort(opts.port))
	}
	if opts.serverHost != "" {
		require.NoError(t, cfg.SetServerHost(opts.serverHost))
	}

	gateway := NewServer(cfg, WithHost(opts.listenHost), WithOpenBrowser(false))
	t.Cleanup(gateway.Cancel()) // stops the limits sweeper, which reads clock.Now
	t.Cleanup(gateway.CloseVirtualModelServer)
	t.Cleanup(gateway.CloseMCPRuntime)
	srv := httptest.NewServer(gateway.GetRouter())
	t.Cleanup(srv.Close)
	return &applyHarness{t: t, home: home, cfg: cfg, server: srv, token: cfg.GetUserToken()}
}

// request sends one control-plane call. browserHost, when set, is the Host
// header the browser used (a forwarded port or a proxy in front of tb).
func (h *applyHarness) request(method, path string, body any, browserHost string) (int, []byte) {
	h.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		require.NoError(h.t, err)
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, h.server.URL+path, reader)
	require.NoError(h.t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+h.token)
	if browserHost != "" {
		req.Host = browserHost
		req.Header.Set("Origin", "https://"+browserHost)
		req.Header.Set("X-Forwarded-Proto", "https")
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(h.t, err)
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	require.NoError(h.t, err)
	return resp.StatusCode, out
}

func (h *applyHarness) mustOK(method, path string, body any, browserHost string) map[string]any {
	h.t.Helper()
	code, out := h.request(method, path, body, browserHost)
	require.Equal(h.t, http.StatusOK, code, "%s %s: %s", method, path, out)
	var resp map[string]any
	require.NoError(h.t, json.Unmarshal(out, &resp), string(out))
	require.Equal(h.t, true, resp["success"], "%s %s: %s", method, path, out)
	return resp
}

// editRule changes a rule through the rule API, as the rule card does.
func (h *applyHarness) editRule(uuid string, edit func(rule map[string]any)) {
	h.t.Helper()
	got := h.mustOK(http.MethodGet, "/api/v1/rule/"+uuid, nil, "")
	rule, ok := got["data"].(map[string]any)
	require.True(h.t, ok, "rule %s: %v", uuid, got)
	edit(rule)
	h.mustOK(http.MethodPost, "/api/v1/rule/"+uuid, rule, "")
}

func (h *applyHarness) renameRule(uuid, model string) {
	h.editRule(uuid, func(rule map[string]any) { rule["request_model"] = model })
}

func (h *applyHarness) setContext1M(uuid string, on bool) {
	h.editRule(uuid, func(rule map[string]any) {
		flags, _ := rule["flags"].(map[string]any)
		if flags == nil {
			flags = map[string]any{}
		}
		flags["context_1m"] = on
		rule["flags"] = flags
	})
}

func (h *applyHarness) splitSlot(slot string) {
	h.mustOK(http.MethodPut, "/api/v1/scenario/claude_code/claude-code/slots/"+slot, map[string]any{"enabled": true}, "")
}

func (h *applyHarness) writeSettings(content string) {
	h.t.Helper()
	path := filepath.Join(h.home, ".claude", "settings.json")
	require.NoError(h.t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(h.t, os.WriteFile(path, []byte(content), 0o644))
}

// files reads the given files under HOME; a missing file reads as "".
func (h *applyHarness) files(paths ...string) map[string]string {
	h.t.Helper()
	out := map[string]string{}
	for _, p := range paths {
		raw, err := os.ReadFile(filepath.Join(h.home, p))
		if err != nil && !os.IsNotExist(err) {
			require.NoError(h.t, err)
		}
		out[p] = string(raw)
	}
	return out
}

// cliApply runs `tingly-box agent apply <agent>` the way the CLI does.
func (h *applyHarness) cliApply(agentType agent.AgentType) {
	h.t.Helper()
	_, err := agent.NewAgentApply(h.cfg, h.cfg.LocalBaseURL()).ApplyAgent(&agent.ApplyAgentRequest{AgentType: agentType})
	require.NoError(h.t, err)
}

var (
	codexFiles = []string{".codex/config.toml", ".codex/tingly-model-catalog.json", ".codex/auth.json"}
	dshFiles   = []string{".dsh/settings.yaml", ".dsh/.credentials.yaml"}
	ampFiles   = []string{".config/amp/settings.json", ".local/share/amp/secrets.json"}
)

func (h *applyHarness) settings() map[string]any {
	h.t.Helper()
	raw, err := os.ReadFile(filepath.Join(h.home, ".claude", "settings.json"))
	require.NoError(h.t, err)
	var out map[string]any
	require.NoError(h.t, json.Unmarshal(raw, &out))
	return out
}

func (h *applyHarness) env() map[string]string {
	h.t.Helper()
	out := map[string]string{}
	env, _ := h.settings()["env"].(map[string]any)
	for k, v := range env {
		out[k] = fmt.Sprint(v)
	}
	return out
}

// appliedPrefs reads GET /config/claude, what the dialog restores on open.
func (h *applyHarness) appliedPrefs() map[string]any {
	resp := h.mustOK(http.MethodGet, "/api/v1/config/claude", nil, "")
	prefs, _ := resp["preferences"].(map[string]any)
	return prefs
}

// applyClaude posts the body the Claude Code dialog / one-click apply sends.
func (h *applyHarness) applyClaude(body map[string]any, browserHost string) {
	h.t.Helper()
	h.mustOK(http.MethodPost, "/api/v1/config/apply/claude", body, browserHost)
}

type claudePreview struct {
	Preferences map[string]any `json:"preferences"`
	Env         map[string]any `json:"env"`
}

func stringMap(in map[string]any) map[string]string {
	out := map[string]string{}
	for k, v := range in {
		out[k] = fmt.Sprint(v)
	}
	return out
}

func (p claudePreview) prefs() map[string]string { return stringMap(p.Preferences) }
func (p claudePreview) env() map[string]string   { return stringMap(p.Env) }

// previewClaude posts what the Claude Code dialog sends to preview.
func (h *applyHarness) previewClaude(body map[string]any) claudePreview {
	h.t.Helper()
	resp := h.mustOK(http.MethodPost, "/api/v1/config/claude/preview", body, "")
	raw, err := json.Marshal(resp)
	require.NoError(h.t, err)
	var out claudePreview
	require.NoError(h.t, json.Unmarshal(raw, &out))
	return out
}

func (h *applyHarness) assertStatusApplied() {
	h.t.Helper()
	resp := h.mustOK(http.MethodGet, "/api/v1/config/claude/status", nil, "")
	assert.Equal(h.t, "applied", resp["state"], "status right after apply: %v", resp["differences"])
}

// frontendPrefs is what derivePrefsFromRules (ClaudeCodeQuickConfig.tsx)
// sends for one model on every slot.
func frontendPrefs(model string, context1M bool) map[string]any {
	if context1M {
		model += "[1m]"
	}
	window := "200000"
	if context1M {
		window = "1000000"
	}
	return map[string]any{
		"ANTHROPIC_MODEL":                          model,
		"ANTHROPIC_DEFAULT_HAIKU_MODEL":            model,
		"ANTHROPIC_DEFAULT_SONNET_MODEL":           model,
		"ANTHROPIC_DEFAULT_OPUS_MODEL":             model,
		"ANTHROPIC_DEFAULT_FABLE_MODEL":            model,
		"CLAUDE_CODE_SUBAGENT_MODEL":               model,
		"API_TIMEOUT_MS":                           "3000000",
		"CLAUDE_CODE_MAX_OUTPUT_TOKENS":            "32000",
		"CLAUDE_CODE_AUTO_COMPACT_WINDOW":          window,
		"CLAUDE_AUTOCOMPACT_PCT_OVERRIDE":          "80",
		"DISABLE_TELEMETRY":                        "1",
		"DISABLE_ERROR_REPORTING":                  "1",
		"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC": "1",
		"CLAUDE_CODE_AUTO_MODE_SERVER":             "0",
	}
}

func applyBody(prefs map[string]any) map[string]any {
	return map[string]any{
		"preferences":           prefs,
		"installStatusLine":     false,
		"defaultMode":           "auto",
		"showThinkingSummaries": true,
	}
}

// slotModels returns the six model slots as written (ANTHROPIC_MODEL may be
// left out when it follows the sonnet slot; it then reads as that slot).
func slotModels(env map[string]string) map[string]string {
	out := map[string]string{}
	for _, key := range []string{"ANTHROPIC_DEFAULT_HAIKU_MODEL", "ANTHROPIC_DEFAULT_SONNET_MODEL", "ANTHROPIC_DEFAULT_OPUS_MODEL", "ANTHROPIC_DEFAULT_FABLE_MODEL", "CLAUDE_CODE_SUBAGENT_MODEL"} {
		out[key] = env[key]
	}
	out["ANTHROPIC_MODEL"] = env["ANTHROPIC_MODEL"]
	if out["ANTHROPIC_MODEL"] == "" {
		out["ANTHROPIC_MODEL"] = env["ANTHROPIC_DEFAULT_SONNET_MODEL"]
	}
	return out
}

func allSlots(model string) map[string]string {
	return map[string]string{
		"ANTHROPIC_MODEL":                model,
		"ANTHROPIC_DEFAULT_HAIKU_MODEL":  model,
		"ANTHROPIC_DEFAULT_SONNET_MODEL": model,
		"ANTHROPIC_DEFAULT_OPUS_MODEL":   model,
		"ANTHROPIC_DEFAULT_FABLE_MODEL":  model,
		"CLAUDE_CODE_SUBAGENT_MODEL":     model,
	}
}

var configApplyCases = []struct {
	name string
	opts harnessOptions
	run  func(t *testing.T, h *applyHarness)
}{
	{
		name: "fresh apply writes the listen address, token and default models",
		opts: harnessOptions{port: 23111},
		run: func(t *testing.T, h *applyHarness) {
			h.applyClaude(applyBody(frontendPrefs("cc", false)), "")
			env := h.env()
			assert.Equal(t, "http://localhost:23111/tingly/claude_code", env["ANTHROPIC_BASE_URL"])
			assert.Equal(t, "http://localhost:23111", env["TINGLY_API_URL"])
			assert.Equal(t, h.cfg.GetModelToken(), env["ANTHROPIC_AUTH_TOKEN"])
			assert.Equal(t, allSlots("cc"), slotModels(env))
			assert.Equal(t, "200000", env["CLAUDE_CODE_AUTO_COMPACT_WINDOW"])
			assert.Contains(t, env["NO_PROXY"], "localhost")
			h.assertStatusApplied()
		},
	},
	{
		name: "UI reached through a forwarded port: base URL is the server's own",
		opts: harnessOptions{port: 23112},
		run: func(t *testing.T, h *applyHarness) {
			h.applyClaude(applyBody(frontendPrefs("cc", false)), "devbox.example.com:8443")
			env := h.env()
			assert.Equal(t, "http://localhost:23112/tingly/claude_code", env["ANTHROPIC_BASE_URL"])
			assert.Equal(t, "http://localhost:23112", env["TINGLY_API_URL"])
			h.assertStatusApplied()
		},
	},
	{
		name: "UI reached by another host name without a port",
		opts: harnessOptions{port: 23113},
		run: func(t *testing.T, h *applyHarness) {
			h.applyClaude(applyBody(frontendPrefs("cc", false)), "tb.internal")
			assert.Equal(t, "http://localhost:23113/tingly/claude_code", h.env()["ANTHROPIC_BASE_URL"])
		},
	},
	{
		name: "server listening on a specific address uses that address",
		opts: harnessOptions{listenHost: "127.0.0.1", port: 23114},
		run: func(t *testing.T, h *applyHarness) {
			h.applyClaude(applyBody(frontendPrefs("cc", false)), "localhost:5173")
			assert.Equal(t, "http://127.0.0.1:23114/tingly/claude_code", h.env()["ANTHROPIC_BASE_URL"])
		},
	},
	{
		name: "server listening on all interfaces is reached at localhost",
		opts: harnessOptions{listenHost: "0.0.0.0", port: 23115},
		run: func(t *testing.T, h *applyHarness) {
			h.applyClaude(applyBody(frontendPrefs("cc", false)), "192.168.1.20:23115")
			assert.Equal(t, "http://localhost:23115/tingly/claude_code", h.env()["ANTHROPIC_BASE_URL"])
		},
	},
	{
		name: "renamed default rule: apply writes the new name even from a stale page",
		run: func(t *testing.T, h *applyHarness) {
			h.renameRule(ruleCC, "team-route")
			// The page still holds the rules it loaded before the rename.
			h.applyClaude(applyBody(frontendPrefs("cc", false)), "")
			assert.Equal(t, allSlots("team-route"), slotModels(h.env()))
			h.assertStatusApplied()
		},
	},
	{
		name: "renamed split slot survives the 1M re-apply",
		run: func(t *testing.T, h *applyHarness) {
			h.splitSlot("haiku")
			h.renameRule(ruleHaiku, "fast-route")
			h.setContext1M(ruleCC, true)
			// applyContext1M derives prefs without the split slots: every slot
			// gets the default rule's model.
			h.applyClaude(applyBody(frontendPrefs("cc", true)), "")
			env := h.env()
			assert.Equal(t, "fast-route", env["ANTHROPIC_DEFAULT_HAIKU_MODEL"])
			assert.Equal(t, "cc[1m]", env["ANTHROPIC_DEFAULT_OPUS_MODEL"])
			h.assertStatusApplied()
		},
	},
	{
		name: "1M on: model suffix and the 1M compact window",
		run: func(t *testing.T, h *applyHarness) {
			h.setContext1M(ruleCC, true)
			// Reopened dialog: applied prefs (200000 window) win over the
			// regenerated ones, so the window is sent unchanged.
			prefs := frontendPrefs("cc", true)
			prefs["CLAUDE_CODE_AUTO_COMPACT_WINDOW"] = "200000"
			h.applyClaude(applyBody(prefs), "")
			env := h.env()
			assert.Equal(t, allSlots("cc[1m]"), slotModels(env))
			assert.Equal(t, "1000000", env["CLAUDE_CODE_AUTO_COMPACT_WINDOW"])
			h.assertStatusApplied()
		},
	},
	{
		name: "1M off: suffix dropped even when the page still sends it",
		run: func(t *testing.T, h *applyHarness) {
			h.setContext1M(ruleCC, true)
			h.applyClaude(applyBody(frontendPrefs("cc", true)), "")
			h.setContext1M(ruleCC, false)
			// The 1M-off toggle overlays flags.context1m=false but the rule
			// still carries context_1m=true on the page: [1m] is sent again.
			h.applyClaude(applyBody(frontendPrefs("cc", true)), "")
			env := h.env()
			assert.Equal(t, allSlots("cc"), slotModels(env))
			assert.Equal(t, "200000", env["CLAUDE_CODE_AUTO_COMPACT_WINDOW"])
			h.assertStatusApplied()
		},
	},
	{
		name: "1M on a split slot only",
		run: func(t *testing.T, h *applyHarness) {
			h.splitSlot("sonnet")
			h.setContext1M(ruleSonnet, true)
			h.applyClaude(applyBody(frontendPrefs("cc", false)), "")
			env := h.env()
			assert.Equal(t, "sonnet[1m]", env["ANTHROPIC_DEFAULT_SONNET_MODEL"])
			assert.Equal(t, "cc", env["ANTHROPIC_MODEL"])
			assert.Equal(t, "cc", env["ANTHROPIC_DEFAULT_HAIKU_MODEL"])
			assert.Equal(t, "1000000", env["CLAUDE_CODE_AUTO_COMPACT_WINDOW"])
			h.assertStatusApplied()
		},
	},
	{
		name: "a custom compact window is kept across 1M on and off",
		run: func(t *testing.T, h *applyHarness) {
			h.setContext1M(ruleCC, true)
			prefs := frontendPrefs("cc", true)
			prefs["CLAUDE_CODE_AUTO_COMPACT_WINDOW"] = "700000"
			h.applyClaude(applyBody(prefs), "")
			assert.Equal(t, "700000", h.env()["CLAUDE_CODE_AUTO_COMPACT_WINDOW"])
			h.setContext1M(ruleCC, false)
			h.applyClaude(applyBody(prefs), "")
			assert.Equal(t, "700000", h.env()["CLAUDE_CODE_AUTO_COMPACT_WINDOW"])
		},
	},
	{
		name: "status: a 1M window left after 1M was turned off is outdated",
		run: func(t *testing.T, h *applyHarness) {
			h.applyClaude(applyBody(frontendPrefs("cc", false)), "")
			settings := h.settings()
			settings["env"].(map[string]any)["CLAUDE_CODE_AUTO_COMPACT_WINDOW"] = "1000000"
			raw, err := json.Marshal(settings)
			require.NoError(t, err)
			h.writeSettings(string(raw))
			resp := h.mustOK(http.MethodGet, "/api/v1/config/claude/status", nil, "")
			assert.Equal(t, "outdated", resp["state"])
			assert.Contains(t, fmt.Sprint(resp["differences"]), "CLAUDE_CODE_AUTO_COMPACT_WINDOW")
			h.applyClaude(applyBody(h.appliedPrefs()), "")
			assert.Equal(t, "200000", h.env()["CLAUDE_CODE_AUTO_COMPACT_WINDOW"])
			h.assertStatusApplied()
		},
	},
	{
		name: "re-apply keeps the user's own env keys and other settings (#3036)",
		run: func(t *testing.T, h *applyHarness) {
			h.writeSettings(`{
				"env": {"MY_TOOL_TOKEN": "keep-me", "CLAUDE_CODE_MAX_OUTPUT_TOKENS": "64000", "ANTHROPIC_BASE_URL": "http://old:1/tingly/claude_code"},
				"model": "opus[1m]",
				"permissions": {"allow": ["Bash(ls:*)"], "defaultMode": "plan"},
				"hooks": {"Stop": [{"hooks": [{"type": "command", "command": "notify.sh"}]}]},
				"statusLine": {"type": "command", "command": "mine.sh"},
				"enabledPlugins": {"x@y": true}
			}`)
			prefs := frontendPrefs("cc", false)
			prefs["CLAUDE_CODE_MAX_OUTPUT_TOKENS"] = "64000"
			h.applyClaude(applyBody(prefs), "")
			settings := h.settings()
			env := h.env()
			assert.Equal(t, "keep-me", env["MY_TOOL_TOKEN"])
			assert.Equal(t, "64000", env["CLAUDE_CODE_MAX_OUTPUT_TOKENS"])
			assert.Equal(t, "opus[1m]", settings["model"])
			assert.Equal(t, map[string]any{"type": "command", "command": "mine.sh"}, settings["statusLine"])
			assert.Contains(t, settings, "hooks")
			assert.Contains(t, settings, "enabledPlugins")
			perms, _ := settings["permissions"].(map[string]any)
			assert.Equal(t, []any{"Bash(ls:*)"}, perms["allow"])
			assert.Equal(t, "auto", perms["defaultMode"])
			h.assertStatusApplied()
		},
	},
	{
		name: "clearing a preference removes it, unknown keys stay",
		run: func(t *testing.T, h *applyHarness) {
			h.writeSettings(`{"env": {"MY_TOOL_TOKEN": "keep-me", "MAX_THINKING_TOKENS": "8000"}}`)
			h.applyClaude(applyBody(frontendPrefs("cc", false)), "")
			env := h.env()
			assert.NotContains(t, env, "MAX_THINKING_TOKENS")
			assert.Equal(t, "keep-me", env["MY_TOOL_TOKEN"])
		},
	},
	{
		name: "the user's NO_PROXY entries come back from the dialog, loopback is added once",
		run: func(t *testing.T, h *applyHarness) {
			h.writeSettings(`{"env": {"NO_PROXY": "corp.local,localhost"}}`)
			prefs := frontendPrefs("cc", false)
			prefs["NO_PROXY"] = h.appliedPrefs()["NO_PROXY"]
			h.applyClaude(applyBody(prefs), "")
			assert.Equal(t, "corp.local,localhost,127.0.0.1,::1", h.env()["NO_PROXY"])
		},
	},
	{
		name: "applied preferences round-trip through GET /config/claude",
		run: func(t *testing.T, h *applyHarness) {
			prefs := frontendPrefs("cc", false)
			prefs["API_TIMEOUT_MS"] = "600000"
			h.applyClaude(applyBody(prefs), "")
			assert.Equal(t, "600000", h.appliedPrefs()["API_TIMEOUT_MS"])
		},
	},
	{
		name: "a profile's settings file uses the listen address too",
		opts: harnessOptions{port: 23116},
		run: func(t *testing.T, h *applyHarness) {
			resp := h.mustOK(http.MethodPost, "/api/v1/scenario/claude_code/profiles", map[string]any{"name": "work"}, "devbox.example.com:8443")
			meta, _ := resp["data"].(map[string]any)
			path, err := agent.CCProfileSettingsPath(fmt.Sprint(meta["id"]), "work")
			require.NoError(t, err)
			raw, err := os.ReadFile(path)
			require.NoError(t, err)
			var settings struct{ Env map[string]string }
			require.NoError(t, json.Unmarshal(raw, &settings))
			assert.True(t, strings.HasPrefix(settings.Env["ANTHROPIC_BASE_URL"], "http://localhost:23116/tingly/claude_code:"), settings.Env["ANTHROPIC_BASE_URL"])
		},
	},
	{
		name: "codex apply through a forwarded port uses the listen address",
		opts: harnessOptions{port: 23117},
		run: func(t *testing.T, h *applyHarness) {
			h.mustOK(http.MethodPost, "/api/v1/config/apply/codex", map[string]any{"preferences": map[string]any{}, "writeCatalog": true, "authMode": "apikey"}, "devbox.example.com:8443")
			raw, err := os.ReadFile(filepath.Join(h.home, ".codex", "config.toml"))
			require.NoError(t, err)
			var doc struct {
				ModelProviders map[string]struct {
					BaseURL string `toml:"base_url"`
				} `toml:"model_providers"`
			}
			require.NoError(t, toml.Unmarshal(raw, &doc))
			assert.Equal(t, "http://localhost:23117/tingly/codex", doc.ModelProviders["tingly-box"].BaseURL)
		},
	},
	{
		name: "the Claude Code env for Projects threads uses the listen address, not the LAN address",
		opts: harnessOptions{listenHost: "0.0.0.0", serverHost: "192.168.1.20", port: 23119},
		run: func(t *testing.T, h *applyHarness) {
			resp := h.mustOK(http.MethodGet, "/api/v1/config/claude/env", nil, "devbox.example.com:8443")
			lines, _ := resp["env"].([]any)
			env := map[string]string{}
			for _, line := range lines {
				k, v, _ := strings.Cut(fmt.Sprint(line), "=")
				env[k] = v
			}
			assert.Equal(t, "http://localhost:23119/tingly/claude_code", env["ANTHROPIC_BASE_URL"])
		},
	},
	{
		name: "opencode apply through a forwarded port uses the listen address",
		opts: harnessOptions{port: 23118},
		run: func(t *testing.T, h *applyHarness) {
			h.mustOK(http.MethodPost, "/api/v1/config/apply/opencode", nil, "devbox.example.com:8443")
			raw, err := os.ReadFile(filepath.Join(h.home, ".config", "opencode", "opencode.json"))
			require.NoError(t, err)
			var doc struct {
				Provider map[string]struct {
					Options struct {
						BaseURL string `json:"baseURL"`
					} `json:"options"`
				} `json:"provider"`
			}
			require.NoError(t, json.Unmarshal(raw, &doc))
			assert.Equal(t, "http://localhost:23118/tingly/opencode", doc.Provider["tingly-box"].Options.BaseURL)
		},
	},
	{
		name: "manual Codex config uses the address the browser sends; apply stays on the listen address",
		opts: harnessOptions{port: 23120},
		run: func(t *testing.T, h *applyHarness) {
			body := map[string]any{"preferences": map[string]any{}, "writeCatalog": true, "authMode": "apikey", "baseUrl": "https://tb.example.com:8443/"}
			resp := h.mustOK(http.MethodPost, "/api/v1/config/preview/codex", body, "tb.example.com:8443")
			assert.Contains(t, fmt.Sprint(resp["configToml"]), "base_url = 'https://tb.example.com:8443/tingly/codex'")

			h.mustOK(http.MethodPost, "/api/v1/config/apply/codex", body, "tb.example.com:8443")
			raw, err := os.ReadFile(filepath.Join(h.home, ".codex", "config.toml"))
			require.NoError(t, err)
			assert.Contains(t, string(raw), "base_url = 'http://localhost:23120/tingly/codex'")
		},
	},
	{
		name: "manual Codex config without an address falls back to the listen address",
		opts: harnessOptions{port: 23121},
		run: func(t *testing.T, h *applyHarness) {
			resp := h.mustOK(http.MethodPost, "/api/v1/config/preview/codex", map[string]any{"preferences": map[string]any{}}, "")
			assert.Contains(t, fmt.Sprint(resp["configToml"]), "base_url = 'http://localhost:23121/tingly/codex'")
		},
	},
	{
		name: "manual configs reject an address that is not a plain http(s) URL, and a malformed body",
		run: func(t *testing.T, h *applyHarness) {
			for _, bad := range []string{"javascript:alert(1)", "https://a'$(touch x)'b", "https://tb.example.com/a b", "ftp://tb.example.com"} {
				code, out := h.request(http.MethodPost, "/api/v1/config/preview/codex", map[string]any{"baseUrl": bad}, "")
				assert.Equal(t, http.StatusBadRequest, code, "%s: %s", bad, out)
			}
			code, out := h.request(http.MethodPost, "/api/v1/config/preview/dsh", map[string]any{"baseUrl": 8443}, "")
			assert.Equal(t, http.StatusBadRequest, code, "malformed body: %s", out)
			code, out = h.request(http.MethodPost, "/api/v1/config/preview/codex", map[string]any{"baseUrl": "http://[::1]:23580/tb"}, "")
			assert.Equal(t, http.StatusOK, code, string(out))
		},
	},
	{
		name: "manual dsh config uses the address the browser sends",
		run: func(t *testing.T, h *applyHarness) {
			resp := h.mustOK(http.MethodPost, "/api/v1/config/preview/dsh", map[string]any{"preferences": map[string]any{}, "baseUrl": "https://tb.example.com:8443"}, "tb.example.com:8443")
			assert.Contains(t, fmt.Sprint(resp["settingsYaml"]), "https://tb.example.com:8443/tingly/dsh")
		},
	},
	{
		name: "manual OpenCode config and scripts use the address the browser sends",
		run: func(t *testing.T, h *applyHarness) {
			resp := h.mustOK(http.MethodGet, "/api/v1/config/preview/opencode?baseUrl="+url.QueryEscape("https://tb.example.com:8443"), nil, "tb.example.com:8443")
			for _, key := range []string{"configJson", "scriptWindows", "scriptUnix"} {
				assert.Contains(t, fmt.Sprint(resp[key]), "https://tb.example.com:8443/tingly/opencode", key)
			}
		},
	},
	{
		name: "CLI agent apply writes exactly what the Web UI apply wrote",
		opts: harnessOptions{port: 23122},
		run: func(t *testing.T, h *applyHarness) {
			h.splitSlot("haiku")
			h.renameRule(ruleHaiku, "fast-route")
			h.setContext1M(ruleCC, true)
			prefs := frontendPrefs("cc", true)
			prefs["CLAUDE_CODE_MAX_OUTPUT_TOKENS"] = "64000"
			prefs["DISABLE_TELEMETRY"] = ""
			body := applyBody(prefs)
			body["defaultMode"] = "plan"
			h.applyClaude(body, "")
			webSettings := h.settings()

			_, err := agent.NewAgentApply(h.cfg, h.cfg.LocalBaseURL()).ApplyAgent(&agent.ApplyAgentRequest{AgentType: agent.AgentTypeClaudeCode})
			require.NoError(t, err)
			assert.Equal(t, webSettings, h.settings())
			h.assertStatusApplied()
		},
	},
	{
		name: "CLI agent apply codex writes exactly what the Web UI apply wrote",
		run: func(t *testing.T, h *applyHarness) {
			h.mustOK(http.MethodPost, "/api/v1/rule", map[string]any{
				"scenario": "codex", "request_model": "team-codex", "active": true,
				"flags": map[string]any{"context_1m": true},
			}, "")
			h.mustOK(http.MethodPost, "/api/v1/config/apply/codex", map[string]any{
				"preferences":  map[string]any{"model_reasoning_effort": "high", "model_verbosity": "low"},
				"writeCatalog": true,
				"authMode":     "apikey",
			}, "")
			web := h.files(codexFiles...)
			require.Contains(t, web[".codex/tingly-model-catalog.json"], "team-codex")

			h.cliApply(agent.AgentTypeCodex)
			assert.Equal(t, web, h.files(codexFiles...))
		},
	},
	{
		name: "CLI agent apply codex keeps the hybrid auth mode the Web UI applied",
		run: func(t *testing.T, h *applyHarness) {
			h.mustOK(http.MethodPost, "/api/v1/config/apply/codex", map[string]any{"preferences": map[string]any{}, "authMode": "hybrid"}, "")
			web := h.files(codexFiles...)
			assert.Contains(t, web[".codex/config.toml"], "experimental_bearer_token")

			h.cliApply(agent.AgentTypeCodex)
			assert.Equal(t, web, h.files(codexFiles...))
		},
	},
	{
		name: "CLI agent apply dsh writes exactly what the Web UI apply wrote",
		run: func(t *testing.T, h *applyHarness) {
			h.mustOK(http.MethodPost, "/api/v1/config/apply/dsh", map[string]any{"preferences": map[string]any{"protocol": "anthropic-messages"}}, "")
			web := h.files(dshFiles...)
			require.NotEmpty(t, web[".dsh/settings.yaml"])

			h.cliApply(agent.AgentTypeDsh)
			assert.Equal(t, web, h.files(dshFiles...))
		},
	},
	{
		name: "CLI agent apply opencode writes exactly what the Web UI apply wrote",
		run: func(t *testing.T, h *applyHarness) {
			h.mustOK(http.MethodPost, "/api/v1/config/apply/opencode", nil, "")
			web := h.files(".config/opencode/opencode.json")
			require.NotEmpty(t, web[".config/opencode/opencode.json"])

			h.cliApply(agent.AgentTypeOpenCode)
			assert.Equal(t, web, h.files(".config/opencode/opencode.json"))
		},
	},
	{
		name: "CLI agent apply amp writes exactly what the Web UI apply wrote",
		opts: harnessOptions{port: 23118},
		run: func(t *testing.T, h *applyHarness) {
			secretsPath := filepath.Join(h.home, ".local", "share", "amp", "secrets.json")
			require.NoError(t, os.MkdirAll(filepath.Dir(secretsPath), 0700))
			require.NoError(t, os.WriteFile(secretsPath, []byte(`{"apiKey@https://ampcode.com/":"sgamp_harness"}`), 0600))

			h.mustOK(http.MethodPost, "/api/v1/config/apply/amp", nil, "")
			web := h.files(ampFiles...)
			require.Contains(t, web[".config/amp/settings.json"], "http://localhost:23118")
			require.Contains(t, web[".local/share/amp/secrets.json"], "apiKey@http://localhost:23118")
			require.Contains(t, web[".local/share/amp/secrets.json"], "sgamp_harness")
			status := h.mustOK(http.MethodGet, "/api/v1/config/amp/status", nil, "")
			require.Equal(t, "applied", status["state"], status["differences"])

			h.cliApply(agent.AgentTypeAmp)
			assert.Equal(t, web, h.files(ampFiles...), "re-applying must be a no-op")
		},
	},
	{
		name: "dialog preview: preferences and env are what Apply then writes",
		opts: harnessOptions{port: 23118},
		run: func(t *testing.T, h *applyHarness) {
			prefs := frontendPrefs("cc", false)
			prefs["CLAUDE_CODE_MAX_OUTPUT_TOKENS"] = "64000"
			h.applyClaude(applyBody(prefs), "")
			h.renameRule(ruleCC, "team-route")
			h.setContext1M(ruleCC, true)

			// The dialog opens on what the file holds, with the rules' slots
			// and window; Apply sends those preferences back.
			preview := h.previewClaude(map[string]any{})
			got := preview.prefs()
			assert.Equal(t, "64000", got["CLAUDE_CODE_MAX_OUTPUT_TOKENS"])
			assert.Equal(t, "team-route[1m]", got["ANTHROPIC_DEFAULT_SONNET_MODEL"])
			assert.Equal(t, "team-route[1m]", got["ANTHROPIC_MODEL"], "the dialog shows the default slot even when the file leaves it out")
			assert.Equal(t, "1000000", got["CLAUDE_CODE_AUTO_COMPACT_WINDOW"])
			assert.Equal(t, "http://localhost:23118/tingly/claude_code", preview.env()["ANTHROPIC_BASE_URL"])

			h.applyClaude(applyBody(preview.Preferences), "")
			assert.Equal(t, preview.env(), h.env())
			h.assertStatusApplied()
		},
	},
	{
		name: "dialog preview: the manual tab's env points at the page's address",
		opts: harnessOptions{port: 23119},
		run: func(t *testing.T, h *applyHarness) {
			preview := h.previewClaude(map[string]any{"baseUrl": "https://tb.example.com:8443"})
			assert.Equal(t, "https://tb.example.com:8443/tingly/claude_code", preview.env()["ANTHROPIC_BASE_URL"])
			assert.Equal(t, h.cfg.GetModelToken(), preview.env()["ANTHROPIC_AUTH_TOKEN"])
			code, _ := h.request(http.MethodPost, "/api/v1/config/claude/preview", map[string]any{"baseUrl": "javascript:alert(1)"}, "")
			assert.Equal(t, http.StatusBadRequest, code)
		},
	},
	{
		name: "dialog preview: edited preferences go through the rules as Apply would",
		run: func(t *testing.T, h *applyHarness) {
			h.setContext1M(ruleCC, true)
			prefs := frontendPrefs("stale-name", false)
			prefs["API_TIMEOUT_MS"] = "600000"
			preview := h.previewClaude(map[string]any{"preferences": prefs})
			env := preview.env()
			assert.Equal(t, "600000", env["API_TIMEOUT_MS"])
			assert.Equal(t, allSlots("cc[1m]"), slotModels(env), "slots come from the rules, not the page")
			assert.Equal(t, "1000000", env["CLAUDE_CODE_AUTO_COMPACT_WINDOW"])
		},
	},
	{
		name: "dialog reset: tb's defaults with the rules' slots",
		run: func(t *testing.T, h *applyHarness) {
			prefs := frontendPrefs("cc", false)
			prefs["CLAUDE_CODE_MAX_OUTPUT_TOKENS"] = "64000"
			h.applyClaude(applyBody(prefs), "")
			h.renameRule(ruleCC, "team-route")
			got := h.previewClaude(map[string]any{"defaults": true}).prefs()
			assert.Equal(t, "32000", got["CLAUDE_CODE_MAX_OUTPUT_TOKENS"])
			assert.Equal(t, "team-route", got["ANTHROPIC_DEFAULT_HAIKU_MODEL"])
		},
	},
	{
		name: "one-click re-apply keeps the applied values and follows the rules, like the CLI",
		run: func(t *testing.T, h *applyHarness) {
			prefs := frontendPrefs("cc", false)
			prefs["CLAUDE_CODE_MAX_OUTPUT_TOKENS"] = "64000"
			body := applyBody(prefs)
			body["defaultMode"] = "plan"
			h.applyClaude(body, "")
			h.renameRule(ruleCC, "team-route")

			h.mustOK(http.MethodPost, "/api/v1/config/apply/claude", map[string]any{"reapply": true}, "")
			env := h.env()
			assert.Equal(t, "64000", env["CLAUDE_CODE_MAX_OUTPUT_TOKENS"])
			assert.Equal(t, allSlots("team-route"), slotModels(env))
			assert.Equal(t, "plan", h.settings()["defaultMode"])
			h.assertStatusApplied()

			web := h.files(".claude/settings.json")
			h.cliApply(agent.AgentTypeClaudeCode)
			assert.Equal(t, web, h.files(".claude/settings.json"))
		},
	},
	{
		name: "one-click re-apply with nothing applied writes tb's defaults",
		opts: harnessOptions{port: 23120},
		run: func(t *testing.T, h *applyHarness) {
			h.renameRule(ruleCC, "team-route")
			h.mustOK(http.MethodPost, "/api/v1/config/apply/claude", map[string]any{"reapply": true}, "")
			env := h.env()
			assert.Equal(t, "http://localhost:23120/tingly/claude_code", env["ANTHROPIC_BASE_URL"])
			assert.Equal(t, "32000", env["CLAUDE_CODE_MAX_OUTPUT_TOKENS"])
			assert.Equal(t, allSlots("team-route"), slotModels(env))
			h.assertStatusApplied()
		},
	},
	{
		name: "one-click re-apply can add the status line",
		run: func(t *testing.T, h *applyHarness) {
			h.applyClaude(applyBody(frontendPrefs("cc", false)), "")
			h.mustOK(http.MethodPost, "/api/v1/config/apply/claude", map[string]any{"reapply": true, "installStatusLine": true}, "")
			assert.NotNil(t, h.settings()["statusLine"])
		},
	},
	{
		name: "launches without a profile (Projects, remote, @cc, profile default) get exactly what Apply wrote",
		run: func(t *testing.T, h *applyHarness) {
			h.writeSettings(`{"env": {"MY_TOOL_TOKEN": "keep-me"}}`)
			prefs := frontendPrefs("cc", false)
			prefs["API_TIMEOUT_MS"] = "600000"
			delete(prefs, "DISABLE_TELEMETRY")
			h.applyClaude(applyBody(prefs), "")
			h.renameRule(ruleCC, "team-route")
			h.mustOK(http.MethodPost, "/api/v1/config/apply/claude", map[string]any{"reapply": true}, "")
			file := h.env()
			require.NotContains(t, file, "DISABLE_TELEMETRY")

			resp := h.mustOK(http.MethodGet, "/api/v1/config/claude/env", nil, "")
			ccEnv := map[string]string{}
			for _, kv := range resp["env"].([]any) {
				k, v, _ := strings.Cut(fmt.Sprint(kv), "=")
				ccEnv[k] = v
			}
			assert.Equal(t, file, ccEnv, "@cc / tbclient env")

			list, _, err := projectsmodule.NewHost(h.cfg).LaunchEnv(t.Context(), "")
			require.NoError(t, err)
			thread := map[string]string{}
			for _, kv := range list {
				k, v, _ := strings.Cut(kv, "=")
				thread[k] = v
			}
			assert.Equal(t, file, thread, "a Projects / remote thread without a profile")
		},
	},
	{
		name: "a profile starts from what Apply wrote, routes by its own rules, and overrides what it sets",
		run: func(t *testing.T, h *applyHarness) {
			prefs := frontendPrefs("cc", false)
			prefs["API_TIMEOUT_MS"] = "600000"
			delete(prefs, "DISABLE_TELEMETRY")
			h.applyClaude(applyBody(prefs), "")
			resp := h.mustOK(http.MethodPost, "/api/v1/scenario/claude_code/profiles", map[string]any{"name": "work"}, "")
			meta, _ := resp["data"].(map[string]any)
			id := fmt.Sprint(meta["id"])
			h.mustOK(http.MethodPut, "/api/v1/scenario/claude_code/profiles/"+id+"/claude-config", map[string]any{
				"preferences":  map[string]any{"CLAUDE_CODE_MAX_OUTPUT_TOKENS": "128000"},
				"overrideKeys": []string{"CLAUDE_CODE_MAX_OUTPUT_TOKENS"},
			}, "")

			_, path, err := projectsmodule.NewHost(h.cfg).LaunchEnv(t.Context(), id)
			require.NoError(t, err)
			raw, err := os.ReadFile(path)
			require.NoError(t, err)
			var settings struct{ Env map[string]string }
			require.NoError(t, json.Unmarshal(raw, &settings))
			file := h.env()
			assert.Equal(t, "600000", settings.Env["API_TIMEOUT_MS"], "inherited from Apply")
			assert.NotContains(t, settings.Env, "DISABLE_TELEMETRY", "cleared in Apply, cleared here")
			assert.Equal(t, file["CLAUDE_AUTOCOMPACT_PCT_OVERRIDE"], settings.Env["CLAUDE_AUTOCOMPACT_PCT_OVERRIDE"])
			assert.Equal(t, "128000", settings.Env["CLAUDE_CODE_MAX_OUTPUT_TOKENS"], "the profile's override")
			assert.True(t, strings.HasSuffix(settings.Env["ANTHROPIC_BASE_URL"], "/tingly/claude_code:"+id), settings.Env["ANTHROPIC_BASE_URL"])
		},
	},
}

func TestConfigApplyHarness(t *testing.T) {
	for _, tc := range configApplyCases {
		t.Run(tc.name, func(t *testing.T) {
			tc.run(t, newApplyHarness(t, tc.opts))
		})
	}
}
