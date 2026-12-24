package toolconfig

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	yamlpkg "gopkg.in/yaml.v3"

	"github.com/tingly-dev/tingly-box/internal/config"
)

// Client config status: does a tool's config file on this machine match what
// its Auto Config would write now? Only the gateway-owned values are
// compared — whether the file routes through this gateway, and the model
// list derived from the rules. User preferences and the base URL's host
// are ignored. See
// .design/agent-page-redesign.md §3.2.
const (
	ClientConfigNotApplied = "not_applied"
	ClientConfigApplied    = "applied"
	ClientConfigOutdated   = "outdated"
)

// ClientConfigDiff is one gateway-owned value that differs from what would be
// written now.
type ClientConfigDiff struct {
	Key      string `json:"key"`
	Applied  string `json:"applied"`
	Expected string `json:"expected"`
}

func joinModels(models []string) string {
	sorted := slices.Clone(models)
	slices.Sort(sorted)
	return strings.Join(sorted, ", ")
}

func stateFor(diffs []ClientConfigDiff) string {
	if len(diffs) > 0 {
		return ClientConfigOutdated
	}
	return ClientConfigApplied
}

func routesTo(baseURL, endpoint string) bool {
	return strings.HasSuffix(strings.TrimRight(baseURL, "/"), endpoint)
}

// ---- Codex ----

// CodexAppliedState is what the status check needs from ~/.codex.
type CodexAppliedState struct {
	Managed        bool           // model_provider / provider stanza is tingly-box
	BaseURL        string         // [model_providers.tingly-box].base_url
	Model          string         // top-level model
	CatalogModels  []string       // slugs in the tingly model catalog, nil if none
	ContextWindows map[string]int // catalog context_window per slug
	HybridAuth     bool           // the gateway token sits in the provider stanza (hybrid auth)
}

// CompareCodexConfig compares the applied Codex state with the models and
// context windows (1M overrides) the current rules would produce.
func CompareCodexConfig(applied CodexAppliedState, models []string, contextWindows map[string]int) (string, []ClientConfigDiff) {
	if !applied.Managed || !routesTo(applied.BaseURL, "/tingly/codex") {
		return ClientConfigNotApplied, nil
	}
	var diffs []ClientConfigDiff
	// `model` is only the default pick. Codex rewrites it when the user
	// chooses another model with /model, so any model the gateway serves is as
	// good as the first one; only one it no longer serves is a difference.
	if len(models) > 0 && !slices.Contains(models, applied.Model) {
		diffs = append(diffs, ClientConfigDiff{Key: "model", Applied: applied.Model, Expected: models[0]})
	}
	// With no models an apply writes no catalog, so there is nothing to compare.
	if applied.CatalogModels != nil && len(models) > 0 {
		if joinModels(applied.CatalogModels) != joinModels(models) {
			diffs = append(diffs, ClientConfigDiff{Key: "models", Applied: joinModels(applied.CatalogModels), Expected: joinModels(models)})
		}
		for _, m := range models {
			have, ok := applied.ContextWindows[m]
			if !ok {
				continue // already reported as a missing model
			}
			want := codexDefaultContextWindow
			if cw, ok := contextWindows[m]; ok {
				want = cw
			}
			if have != want {
				diffs = append(diffs, ClientConfigDiff{Key: "context_window[" + m + "]", Applied: fmt.Sprint(have), Expected: fmt.Sprint(want)})
			}
		}
	}
	return stateFor(diffs), diffs
}

// ReadCodexAppliedState reads ~/.codex/config.toml and, when it points at
// one, the tingly model catalog. A missing or unparseable file is simply
// "not managed".
func ReadCodexAppliedState() (CodexAppliedState, error) {
	cfg, ok, err := readCodexConfigTOML()
	if err != nil || !ok {
		return CodexAppliedState{}, err
	}
	state := CodexAppliedState{Managed: isTinglyManagedCodexConfig(cfg)}
	state.Model, _ = cfg["model"].(string)
	if providers, ok := cfg["model_providers"].(map[string]interface{}); ok {
		if stanza, ok := providers[codexGatewayProviderName].(map[string]interface{}); ok {
			state.BaseURL, _ = stanza["base_url"].(string)
			token, _ := stanza["experimental_bearer_token"].(string)
			state.HybridAuth = token != ""
		}
	}
	if catalogPath, ok := cfg["model_catalog_json"].(string); ok && catalogPath != "" {
		if raw, err := os.ReadFile(catalogPath); err == nil {
			var catalog struct {
				Models []struct {
					Slug          string `json:"slug"`
					ContextWindow int    `json:"context_window"`
				} `json:"models"`
			}
			if json.Unmarshal(raw, &catalog) == nil {
				state.CatalogModels = []string{}
				state.ContextWindows = map[string]int{}
				for _, m := range catalog.Models {
					state.CatalogModels = append(state.CatalogModels, m.Slug)
					state.ContextWindows[m.Slug] = m.ContextWindow
				}
			}
		}
	}
	return state, nil
}

// ---- DeepSeek Harness (dsh) ----

// DshAppliedState is what the status check needs from $DSH_HOME/settings.yaml.
type DshAppliedState struct {
	Managed bool // has the llm-pi-ai.providers.tingly-box stanza
	BaseURL string
	Models  []string
}

// CompareDshConfig compares the applied dsh provider stanza with the models
// the current rules would produce.
func CompareDshConfig(applied DshAppliedState, models []string) (string, []ClientConfigDiff) {
	if !applied.Managed || !routesTo(applied.BaseURL, "/tingly/dsh") {
		return ClientConfigNotApplied, nil
	}
	var diffs []ClientConfigDiff
	if joinModels(applied.Models) != joinModels(models) {
		diffs = append(diffs, ClientConfigDiff{Key: "models", Applied: joinModels(applied.Models), Expected: joinModels(models)})
	}
	return stateFor(diffs), diffs
}

// ReadDshAppliedState reads the tingly-box provider stanza from
// $DSH_HOME/settings.yaml.
func ReadDshAppliedState() (DshAppliedState, error) {
	dshHome, err := dshHomeDir()
	if err != nil {
		return DshAppliedState{}, err
	}
	data, err := os.ReadFile(filepath.Join(dshHome, "settings.yaml"))
	if err != nil {
		return DshAppliedState{}, nil
	}
	cfg := map[string]interface{}{}
	if err := yamlpkg.Unmarshal(data, &cfg); err != nil {
		return DshAppliedState{}, nil
	}
	stanza, ok := dshProviderStanza(cfg)
	if !ok {
		return DshAppliedState{}, nil
	}
	state := DshAppliedState{Managed: true, Models: []string{}}
	state.BaseURL, _ = stanza["baseURL"].(string)
	if entries, ok := stanza["models"].([]interface{}); ok {
		for _, e := range entries {
			if m, ok := e.(map[string]interface{}); ok {
				if id, ok := m["id"].(string); ok {
					state.Models = append(state.Models, id)
				}
			}
		}
	}
	return state, nil
}

// Claude status checks the gateway endpoint independently of host aliases.
var claudeRoutedKeys = []string{
	"ANTHROPIC_AUTH_TOKEN",
	"ANTHROPIC_MODEL",
	"ANTHROPIC_DEFAULT_HAIKU_MODEL",
	"ANTHROPIC_DEFAULT_SONNET_MODEL",
	"ANTHROPIC_DEFAULT_OPUS_MODEL",
	"ANTHROPIC_DEFAULT_FABLE_MODEL",
	"CLAUDE_CODE_SUBAGENT_MODEL",
	"CLAUDE_CODE_AUTO_COMPACT_WINDOW",
}

const claudeCodeEndpointSuffix = "/tingly/claude_code"

// maskSecret keeps a token recognisable without echoing it back.
func maskSecret(s string) string {
	if len(s) <= 12 {
		if s == "" {
			return ""
		}
		return "••••"
	}
	return s[:8] + "…" + s[len(s)-4:]
}

// compareClaudeCodeEnv decides the status from the env found in
// settings.json (exists=false when there is no file) and the env the
// gateway would write now.
func compareClaudeCodeEnv(exists bool, applied, expected map[string]string) (string, []ClientConfigDiff) {
	diffs := []ClientConfigDiff{}
	if !exists || !routesTo(applied["ANTHROPIC_BASE_URL"], claudeCodeEndpointSuffix) {
		return ClientConfigNotApplied, diffs
	}
	for _, key := range claudeRoutedKeys {
		a, e := applied[key], expected[key]
		if a == e {
			continue
		}
		if key == "ANTHROPIC_AUTH_TOKEN" {
			a, e = maskSecret(a), maskSecret(e)
		}
		diffs = append(diffs, ClientConfigDiff{Key: key, Applied: a, Expected: e})
	}
	sort.Slice(diffs, func(i, j int) bool { return diffs[i].Key < diffs[j].Key })
	return stateFor(diffs), diffs
}

// ClaudeConfigStatus compares the current file with a reapply using its preferences.
func ClaudeConfigStatus(cfg *config.Config) (string, []ClientConfigDiff, error) {
	snapshot, err := ReadMainClaudeCodeSettings()
	if err != nil {
		return "", nil, err
	}
	// Expected is exactly what an apply would write now: the same builder,
	// fed the preferences the file holds.
	prefs, err := ClaudeCodePrefsFromEnv(snapshot.Env)
	if err == nil && !snapshot.Exists {
		prefs = DefaultClaudeCodePrefs()
	}
	var expected map[string]string
	if err == nil {
		expected, err = BuildMainClaudeCodeEnv(cfg, prefs, cfg.LocalBaseURL())
	}
	if err != nil {
		return "", nil, err
	}
	state, diffs := compareClaudeCodeEnv(snapshot.Exists, snapshot.Env, expected)
	return state, diffs, nil
}
