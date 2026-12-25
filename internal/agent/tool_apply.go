package agent

import (
	"strings"

	agentmodel "github.com/tingly-dev/tingly-box/internal/agent/model"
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
	Prefs        *CodexPrefs
	WriteCatalog bool
	AuthMode     CodexAuthMode
	// ChatGPTTokens are the OAuth credentials written to auth.json: required
	// in ChatGPT mode, optional in hybrid mode (none leaves auth.json alone).
	ChatGPTTokens *agentmodel.CodexChatGPTTokens
	// RespectSystemProxy sets or removes `[features] respect_system_proxy` in
	// config.toml, in every auth mode; nil leaves it as it is.
	RespectSystemProxy *bool
}

// CodexApplyResult reports what a Codex apply wrote.
type CodexApplyResult struct {
	Config         ApplyResult
	Auth           ApplyResult
	CatalogWritten bool
	Models         []string
}

// CodexRuleInputs are the model list and per-model context windows the Codex
// rules give now, with prefs' per-rule compact percents and thinking levels
// filled in. prefs nil means the defaults; the returned prefs is a copy.
func CodexRuleInputs(cfg *serverconfig.Config, prefs *CodexPrefs) (models []string, contextWindows map[string]int, out *CodexPrefs) {
	if prefs == nil {
		out = DefaultCodexPrefs()
	} else {
		cp := *prefs
		out = &cp
	}
	out.ModelAutoCompactPercent = BuildCompactPercentsFromRules(cfg)
	out.ModelThinkingLevels = BuildThinkingLevelsFromRules(cfg)
	return ScenarioRuleModels(cfg, typ.ScenarioCodex), BuildContextWindowsFromRules(cfg), out
}

// AppliedCodexApply is the apply that reproduces what ~/.codex holds now: its
// preferences, whether it writes the catalog, and hybrid auth when the
// gateway token sits in config.toml. A config tb has not applied gets the
// defaults (gateway auth, catalog written).
func AppliedCodexApply() (CodexApply, error) {
	prefs, writeCatalog, managed, err := ReadCodexConfig()
	if err != nil {
		return CodexApply{}, err
	}
	if !managed {
		return CodexApply{Prefs: DefaultCodexPrefs(), WriteCatalog: true, AuthMode: CodexAuthAPIKey}, nil
	}
	state, err := ReadCodexAppliedState()
	if err != nil {
		return CodexApply{}, err
	}
	mode := CodexAuthAPIKey
	if state.HybridAuth {
		mode = CodexAuthHybrid
	}
	return CodexApply{Prefs: prefs, WriteCatalog: writeCatalog, AuthMode: mode}, nil
}

// ApplyCodex writes the Codex config for baseURL (the gateway, without the
// scenario path). ChatGPT mode clears tb's gateway keys from config.toml and
// writes the OAuth tokens; hybrid keeps the gateway token in the provider
// stanza; gateway (apikey) mode puts it in auth.json.
func ApplyCodex(cfg *serverconfig.Config, baseURL string, req CodexApply) (*CodexApplyResult, error) {
	models, contextWindows, prefs := CodexRuleInputs(cfg, req.Prefs)
	codexBaseURL := codexEndpoint(baseURL)
	apiKey := cfg.GetModelToken()

	var (
		configResult *ApplyResult
		err          error
	)
	switch req.AuthMode {
	case CodexAuthChatGPT:
		configResult, err = ClearCodexGatewayConfig()
	case CodexAuthHybrid:
		configResult, err = ApplyCodexConfigWithContextWindows(codexBaseURL, models, prefs, req.WriteCatalog, contextWindows, apiKey)
	default:
		configResult, err = ApplyCodexConfigWithContextWindows(codexBaseURL, models, prefs, req.WriteCatalog, contextWindows, "")
	}
	if err != nil {
		return nil, err
	}
	if req.RespectSystemProxy != nil && configResult.Success {
		// A second, small edit of the same file. Back it up only when the
		// step above did not write it (ChatGPT mode with nothing to clear), so
		// `agent restore codex` still returns to the user's own file.
		wrote := configResult.Created || configResult.Updated
		proxyResult, err := ApplyCodexSystemProxy(*req.RespectSystemProxy, !wrote)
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
	authResult, err := ApplyCodexAuth(req.AuthMode, apiKey, req.ChatGPTTokens)
	if err != nil {
		return nil, err
	}
	return &CodexApplyResult{
		Config:         *configResult,
		Auth:           *authResult,
		CatalogWritten: req.WriteCatalog && len(models) > 0 && req.AuthMode != CodexAuthChatGPT,
		Models:         models,
	}, nil
}

// ---- OpenCode ----

// OpenCodeConfig is the opencode.json provider config for baseURL and the
// model entries in it.
func OpenCodeConfig(cfg *serverconfig.Config, baseURL string) (payload agentmodel.OpenCodeConfigPayload, models map[string]agentmodel.OpenCodeModel) {
	models = BuildOpenCodeModels(ScenarioRuleModels(cfg, typ.ScenarioOpenCode))
	return BuildOpenCodeConfig(openCodeEndpoint(baseURL), cfg.GetModelToken(), models), models
}

// ApplyOpenCode merges tb's provider into ~/.config/opencode/opencode.json.
func ApplyOpenCode(cfg *serverconfig.Config, baseURL string) (*ApplyResult, error) {
	payload, _ := OpenCodeConfig(cfg, baseURL)
	return ApplyOpenCodeConfig(payload)
}

// ---- dsh ----

// DshApplyResult reports what a dsh apply wrote.
type DshApplyResult struct {
	Settings    ApplyResult
	Credentials ApplyResult
	Models      []string
}

// AppliedDshPrefs are the preferences $DSH_HOME/settings.yaml holds now, the
// defaults when tb has not applied it.
func AppliedDshPrefs() (*DshPrefs, error) {
	prefs, exists, err := ReadDshSettings()
	if err != nil {
		return nil, err
	}
	if !exists || prefs == nil {
		return DefaultDshPrefs(), nil
	}
	return prefs, nil
}

// ApplyDsh writes dsh's settings.yaml stanza and credentials for baseURL.
// prefs nil means the defaults.
func ApplyDsh(cfg *serverconfig.Config, baseURL string, prefs *DshPrefs) (*DshApplyResult, error) {
	if prefs == nil {
		prefs = DefaultDshPrefs()
	}
	models := ScenarioRuleModels(cfg, typ.ScenarioDsh)
	settings, err := ApplyDshSettings(dshEndpoint(baseURL), models, prefs)
	if err != nil {
		return nil, err
	}
	creds, err := ApplyDshCredentials(cfg.GetModelToken())
	if err != nil {
		return nil, err
	}
	return &DshApplyResult{Settings: *settings, Credentials: *creds, Models: models}, nil
}

func openCodeEndpoint(baseURL string) string {
	return strings.TrimRight(baseURL, "/") + "/tingly/opencode"
}

func codexEndpoint(baseURL string) string { return strings.TrimRight(baseURL, "/") + "/tingly/codex" }

func dshEndpoint(baseURL string) string { return strings.TrimRight(baseURL, "/") + "/tingly/dsh" }
