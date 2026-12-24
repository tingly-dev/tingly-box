package toolconfig

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	serverconfig "github.com/tingly-dev/tingly-box/internal/config"
)

// MainClaudeCodeApply is one apply of the user's main Claude Code settings
// (~/.claude/settings.json and ~/.claude.json). The Web UI's Apply, the CLI's
// `agent apply claude-code` and the config status check all go through
// BuildMainClaudeCodeEnv / ApplyMainClaudeCodeSettings, so every surface
// writes, and compares against, the same thing.
type MainClaudeCodeApply struct {
	// Prefs are the user-tunable env values. Model slots in it are ignored:
	// they come from the rules (ApplyMainClaudeCodeRouting).
	Prefs ClaudeCodePrefs
	// DefaultMode is permissions.defaultMode; empty means the Tingly default.
	DefaultMode string
	// ShowThinkingSummaries nil means the Tingly default.
	ShowThinkingSummaries *bool
	// CoAuthoredBy nil, or the value the file already has, leaves the keys as
	// written (see coAuthoredByToWrite).
	CoAuthoredBy *bool
	// SkipWebFetchPreflight nil leaves the setting unchanged.
	SkipWebFetchPreflight *bool
	// InstallStatusLine installs tb's status line script and points
	// settings.json at it.
	InstallStatusLine bool
}

// MainClaudeCodeApplyResult reports what an apply wrote.
type MainClaudeCodeApplyResult struct {
	Settings   serverconfig.ApplyResult
	Onboarding serverconfig.ApplyResult
	// StatusLinePath is the installed script, empty when none was installed.
	StatusLinePath string
}

// BuildMainClaudeCodeEnv is the env an apply writes into the main settings
// file: the preferences, the model slots and 1M window the rules give now,
// and the connection to baseURL.
func BuildMainClaudeCodeEnv(cfg *serverconfig.Config, prefs ClaudeCodePrefs, baseURL string) (map[string]string, error) {
	env, err := prefs.ToEnv(baseURL, cfg.GetModelToken())
	if err != nil {
		return nil, err
	}
	ApplyMainClaudeCodeRouting(cfg, env)
	// The status line script reads it to reach this server.
	env["TINGLY_API_URL"] = baseURL
	return env, nil
}

// PreviewMainClaudeCode is what an apply of prefs writes for baseURL: the env
// (BuildMainClaudeCodeEnv) and the preferences in it, which carry the rules'
// model slots and window. The default slot is filled in from the sonnet slot
// when the file leaves it out, so the Web UI's dialog can show all six.
func PreviewMainClaudeCode(cfg *serverconfig.Config, prefs ClaudeCodePrefs, baseURL string) (ClaudeCodePrefs, map[string]string, error) {
	env, err := BuildMainClaudeCodeEnv(cfg, prefs, baseURL)
	if err != nil {
		return ClaudeCodePrefs{}, nil, err
	}
	out, err := ClaudeCodePrefsFromEnv(env)
	if err != nil {
		return ClaudeCodePrefs{}, nil, err
	}
	if out.AnthropicModel == "" {
		out.AnthropicModel = out.AnthropicDefaultSonnetModel
	}
	return out, env, nil
}

// AppliedMainClaudeCodeApply is the apply that reproduces what the main
// settings file holds now: its preferences, mode and switches, with the
// status line kept when one is configured. A file tb has not applied yet (none,
// or one that does not route through tb) gets tb's defaults for the
// preferences it does not set; in a file tb applied, a missing preference is
// one the user cleared and stays cleared. exists is false when there is no
// settings file.
func AppliedMainClaudeCodeApply() (req MainClaudeCodeApply, exists bool, err error) {
	snapshot, err := ReadMainClaudeCodeSettings()
	if err != nil {
		return MainClaudeCodeApply{}, false, err
	}
	return appliedMainClaudeCodeApplyFrom(snapshot)
}

// appliedMainClaudeCodeApplyFrom is AppliedMainClaudeCodeApply for a settings
// file already read.
func appliedMainClaudeCodeApplyFrom(snapshot ClaudeCodeSettingsSnapshot) (req MainClaudeCodeApply, exists bool, err error) {
	if !snapshot.Exists {
		return MainClaudeCodeApply{Prefs: DefaultClaudeCodePrefs()}, false, nil
	}
	env := snapshot.Env
	if !strings.HasSuffix(strings.TrimRight(env["ANTHROPIC_BASE_URL"], "/"), "/tingly/claude_code") {
		defaults, derr := DefaultClaudeCodePrefs().Values()
		if derr != nil {
			return MainClaudeCodeApply{}, true, derr
		}
		maps.Copy(defaults, env)
		env = defaults
	}
	prefs, err := ClaudeCodePrefsFromEnv(env)
	if err != nil {
		return MainClaudeCodeApply{}, true, err
	}
	mode, ok := NormalizeClaudeCodeDefaultMode(snapshot.DefaultMode)
	if !ok {
		mode = DefaultClaudeCodeDefaultMode
	}
	return MainClaudeCodeApply{
		Prefs:                 prefs,
		DefaultMode:           mode,
		ShowThinkingSummaries: snapshot.ShowThinkingSummaries,
		InstallStatusLine:     snapshot.StatusLine,
	}, true, nil
}

// mainClaudeCodeBaseEnv is the env every Claude Code launch starts from, the
// main settings as an apply leaves them: the user's own env keys (those an
// apply does not manage) and the preferences AppliedMainClaudeCodeApply
// reproduces (tb's defaults for a file tb has not applied; a value cleared in
// a file tb applied stays cleared). Routing and connection come on top. It
// also returns that apply, for its mode.
func mainClaudeCodeBaseEnv(snapshot ClaudeCodeSettingsSnapshot) (map[string]string, MainClaudeCodeApply, error) {
	applied, _, err := appliedMainClaudeCodeApplyFrom(snapshot)
	if err != nil {
		return nil, MainClaudeCodeApply{}, err
	}
	prefs, err := applied.Prefs.Values()
	if err != nil {
		return nil, MainClaudeCodeApply{}, err
	}
	env := map[string]string{}
	managed := ClaudeCodeManagedEnvKeys()
	for key, value := range upgradeLegacyCCEnv(snapshot.Env) {
		if !slices.Contains(managed, key) {
			env[key] = value
		}
	}
	maps.Copy(env, prefs)
	withAutoModeServerDefault(env)
	return env, applied, nil
}

// ApplyMainClaudeCodeSettings writes req into the main settings file (a
// managed-key merge: the user's other env keys and settings stay) and marks
// onboarding done in ~/.claude.json.
func ApplyMainClaudeCodeSettings(cfg *serverconfig.Config, baseURL string, req MainClaudeCodeApply) (*MainClaudeCodeApplyResult, error) {
	mode, ok := NormalizeClaudeCodeDefaultMode(req.DefaultMode)
	if !ok {
		return nil, fmt.Errorf("invalid defaultMode %q", req.DefaultMode)
	}
	env, err := BuildMainClaudeCodeEnv(cfg, req.Prefs, baseURL)
	if err != nil {
		return nil, fmt.Errorf("invalid preferences: %w", err)
	}

	opts := []serverconfig.ApplyOption{
		serverconfig.WithManagedEnvKeys(ClaudeCodeManagedEnvKeys()),
		serverconfig.WithDefaultMode(mode),
		serverconfig.WithShowThinkingSummaries(NormalizeClaudeCodeShowThinkingSummaries(req.ShowThinkingSummaries)),
	}
	if req.SkipWebFetchPreflight != nil {
		opts = append(opts, serverconfig.WithExtra("skipWebFetchPreflight", *req.SkipWebFetchPreflight))
	}
	if snapshot, readErr := ReadMainClaudeCodeSettings(); readErr == nil {
		if include, write := coAuthoredByToWrite(req.CoAuthoredBy, snapshot.CoAuthoredBy); write {
			opts = append(opts, serverconfig.WithCoAuthoredBy(include))
		}
	}

	result := &MainClaudeCodeApplyResult{}
	if req.InstallStatusLine {
		path, _, err := serverconfig.InstallStatusLineScript()
		if err != nil {
			return nil, fmt.Errorf("install status line script: %w", err)
		}
		result.StatusLinePath = path
		opts = append(opts, serverconfig.WithExtra("statusLine", map[string]any{"type": "command", "command": "~/.claude/tingly-statusline.sh"}))
	}

	settings, err := serverconfig.ApplyClaudeSettingsFromEnv(env, opts...)
	if err != nil {
		return nil, err
	}
	result.Settings = *settings
	if !settings.Success {
		return result, nil
	}
	onboarding, err := serverconfig.ApplyClaudeOnboarding(map[string]interface{}{"hasCompletedOnboarding": true})
	if err != nil {
		return nil, err
	}
	result.Onboarding = *onboarding
	return result, nil
}

// coAuthoredByToWrite decides whether an apply rewrites the Co-Authored-By
// keys. What the user's settings.json already says wins: a request that
// carries no choice (one-click apply, the 1M re-apply, the CLI), or one that
// matches the file, leaves includeCoAuthoredBy and attribution exactly as
// written, custom attribution text included. Only a real flip, or a file that
// says nothing (tb's default, off), writes them.
func coAuthoredByToWrite(requested, current *bool) (include bool, write bool) {
	if current == nil {
		return NormalizeClaudeCodeCoAuthoredBy(requested), true
	}
	if requested == nil || *requested == *current {
		return false, false
	}
	return *requested, true
}
