package agent

import (
	"strings"

	serverconfig "github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// The Codex, OpenCode, Amp and dsh applies, one each for the Web UI and the CLI
// (`agent apply`), the way ApplyMainClaudeCodeSettings is for Claude Code:
// what goes in comes from the rules and the request, the files are written by
// internal/config.

// ScenarioRuleModels returns the request_models of every active rule under
// the scenario, deduplicated and in declaration order.
func ScenarioRuleModels(cfg *serverconfig.Config, scenario typ.RuleScenario) []string {
	seen := map[string]struct{}{}
	var out []string
	for _, rule := range cfg.GetRequestConfigs() {
		if rule.GetScenario() != scenario || !rule.Active {
			continue
		}
		model := strings.TrimSpace(rule.RequestModel)
		if model == "" {
			continue
		}
		if _, dup := seen[model]; dup {
			continue
		}
		seen[model] = struct{}{}
		out = append(out, model)
	}
	return out
}

// ---- Codex ----

// CodexApply is one apply of the Codex config (~/.codex).
type CodexApply struct {
	// Prefs nil means the defaults.
	Prefs        *serverconfig.CodexPrefs
	WriteCatalog bool
	AuthMode     serverconfig.CodexAuthMode
	// ChatGPTTokens are the OAuth credentials written to auth.json: required
	// in ChatGPT mode, optional in hybrid mode (none leaves auth.json alone).
	ChatGPTTokens *serverconfig.CodexChatGPTTokens
	// RespectSystemProxy sets or removes `[features] respect_system_proxy` in
	// config.toml, in every auth mode; nil leaves it as it is.
	RespectSystemProxy *bool
}

// CodexApplyResult reports what a Codex apply wrote.
type CodexApplyResult struct {
	Config         serverconfig.ApplyResult
	Auth           serverconfig.ApplyResult
	CatalogWritten bool
	Models         []string
}

// CodexRuleInputs are the model list and per-model context windows the Codex
// rules give now, with prefs' per-rule compact percents filled in. prefs nil
// means the defaults; the returned prefs is a copy.
func CodexRuleInputs(cfg *serverconfig.Config, prefs *serverconfig.CodexPrefs) (models []string, contextWindows map[string]int, out *serverconfig.CodexPrefs) {
	if prefs == nil {
		out = serverconfig.DefaultCodexPrefs()
	} else {
		cp := *prefs
		out = &cp
	}
	out.ModelAutoCompactPercent = serverconfig.BuildCompactPercentsFromRules(cfg)
	return ScenarioRuleModels(cfg, typ.ScenarioCodex), serverconfig.BuildContextWindowsFromRules(cfg), out
}

// AppliedCodexApply is the apply that reproduces what ~/.codex holds now: its
// preferences, whether it writes the catalog, and hybrid auth when the
// gateway token sits in config.toml. A config tb has not applied gets the
// defaults (gateway auth, catalog written).
func AppliedCodexApply() (CodexApply, error) {
	prefs, writeCatalog, managed, err := serverconfig.ReadCodexConfig()
	if err != nil {
		return CodexApply{}, err
	}
	if !managed {
		return CodexApply{Prefs: serverconfig.DefaultCodexPrefs(), WriteCatalog: true, AuthMode: serverconfig.CodexAuthAPIKey}, nil
	}
	state, err := serverconfig.ReadCodexAppliedState()
	if err != nil {
		return CodexApply{}, err
	}
	mode := serverconfig.CodexAuthAPIKey
	if state.HybridAuth {
		mode = serverconfig.CodexAuthHybrid
	}
	return CodexApply{Prefs: prefs, WriteCatalog: writeCatalog, AuthMode: mode}, nil
}

// ApplyCodex writes the Codex config for baseURL (the gateway, without the
// scenario path). ChatGPT mode clears tb's gateway keys from config.toml and
// writes the OAuth tokens; hybrid keeps the gateway token in the provider
// stanza; gateway (apikey) mode puts it in auth.json.
func ApplyCodex(cfg *serverconfig.Config, baseURL string, req CodexApply) (*CodexApplyResult, error) {
	models, contextWindows, prefs := CodexRuleInputs(cfg, req.Prefs)
	codexBaseURL := strings.TrimRight(baseURL, "/") + "/tingly/codex"
	apiKey := cfg.GetModelToken()

	var (
		configResult *serverconfig.ApplyResult
		err          error
	)
	switch req.AuthMode {
	case serverconfig.CodexAuthChatGPT:
		configResult, err = serverconfig.ClearCodexGatewayConfig()
	case serverconfig.CodexAuthHybrid:
		configResult, err = serverconfig.ApplyCodexConfigWithContextWindows(codexBaseURL, models, prefs, req.WriteCatalog, contextWindows, apiKey)
	default:
		configResult, err = serverconfig.ApplyCodexConfigWithContextWindows(codexBaseURL, models, prefs, req.WriteCatalog, contextWindows, "")
	}
	if err != nil {
		return nil, err
	}
	if req.RespectSystemProxy != nil && configResult.Success {
		// A second, small edit of the same file. Back it up only when the
		// step above did not write it (ChatGPT mode with nothing to clear), so
		// `agent restore codex` still returns to the user's own file.
		wrote := configResult.Created || configResult.Updated
		proxyResult, err := serverconfig.ApplyCodexSystemProxy(*req.RespectSystemProxy, !wrote)
		if err != nil {
			return nil, err
		}
		switch {
		case !proxyResult.Success:
			configResult.Success = false
			configResult.Message = proxyResult.Message
		case !wrote && (proxyResult.Created || proxyResult.Updated):
			configResult = proxyResult
		}
	}
	authResult, err := serverconfig.ApplyCodexAuth(req.AuthMode, apiKey, req.ChatGPTTokens)
	if err != nil {
		return nil, err
	}
	return &CodexApplyResult{
		Config:         *configResult,
		Auth:           *authResult,
		CatalogWritten: req.WriteCatalog && len(models) > 0 && req.AuthMode != serverconfig.CodexAuthChatGPT,
		Models:         models,
	}, nil
}

// ---- OpenCode ----

// OpenCodeConfig is the opencode.json provider config for baseURL and the
// model entries in it.
func OpenCodeConfig(cfg *serverconfig.Config, baseURL string) (payload, models map[string]interface{}) {
	models = BuildOpenCodeModels(ScenarioRuleModels(cfg, typ.ScenarioOpenCode))
	return BuildOpenCodeConfig(strings.TrimRight(baseURL, "/")+"/tingly/opencode", cfg.GetModelToken(), models), models
}

// ApplyOpenCode merges tb's provider into ~/.config/opencode/opencode.json.
func ApplyOpenCode(cfg *serverconfig.Config, baseURL string) (*serverconfig.ApplyResult, error) {
	payload, _ := OpenCodeConfig(cfg, baseURL)
	return serverconfig.ApplyOpenCodeConfig(payload)
}

// ---- Amp ----

// AmpApplyResult reports what an Amp apply wrote.
type AmpApplyResult struct {
	Settings serverconfig.ApplyResult
	Secrets  serverconfig.ApplyResult
	// URL is the amp.url both files were keyed on.
	URL string
}

// ApplyAmp points Amp's backend (amp.url) at this gateway and copies the
// user's existing Amp API key (from `amp login`) into the secrets entry for
// that URL. The key is what the Amp CLI sends; Tingly Box forwards it to
// ampcode.com for account/thread calls. No Amp key on the machine means the
// apply refuses: without it the CLI cannot authenticate.
func ApplyAmp(cfg *serverconfig.Config, baseURL string) (*AmpApplyResult, error) {
	ampURL := strings.TrimRight(baseURL, "/")
	ampKey, err := serverconfig.ReadAmpApiKey()
	if err != nil {
		return nil, err
	}
	if ampKey == "" {
		return &AmpApplyResult{
			URL: ampURL,
			Secrets: serverconfig.ApplyResult{
				Message: "No Amp API key found in ~/.local/share/amp/secrets.json. Run `amp login` first, then apply again.",
			},
		}, nil
	}
	settings, err := serverconfig.ApplyAmpSettings(ampURL)
	if err != nil {
		return nil, err
	}
	secrets, err := serverconfig.ApplyAmpSecrets(ampURL, ampKey)
	if err != nil {
		return nil, err
	}
	return &AmpApplyResult{Settings: *settings, Secrets: *secrets, URL: ampURL}, nil
}

// ---- dsh ----

// DshApplyResult reports what a dsh apply wrote.
type DshApplyResult struct {
	Settings    serverconfig.ApplyResult
	Credentials serverconfig.ApplyResult
	Models      []string
}

// AppliedDshPrefs are the preferences $DSH_HOME/settings.yaml holds now, the
// defaults when tb has not applied it.
func AppliedDshPrefs() (*serverconfig.DshPrefs, error) {
	prefs, exists, err := serverconfig.ReadDshSettings()
	if err != nil {
		return nil, err
	}
	if !exists || prefs == nil {
		return serverconfig.DefaultDshPrefs(), nil
	}
	return prefs, nil
}

// ApplyDsh writes dsh's settings.yaml stanza and credentials for baseURL.
// prefs nil means the defaults.
func ApplyDsh(cfg *serverconfig.Config, baseURL string, prefs *serverconfig.DshPrefs) (*DshApplyResult, error) {
	if prefs == nil {
		prefs = serverconfig.DefaultDshPrefs()
	}
	models := ScenarioRuleModels(cfg, typ.ScenarioDsh)
	settings, err := serverconfig.ApplyDshSettings(strings.TrimRight(baseURL, "/")+"/tingly/dsh", models, prefs)
	if err != nil {
		return nil, err
	}
	creds, err := serverconfig.ApplyDshCredentials(cfg.GetModelToken())
	if err != nil {
		return nil, err
	}
	return &DshApplyResult{Settings: *settings, Credentials: *creds, Models: models}, nil
}
