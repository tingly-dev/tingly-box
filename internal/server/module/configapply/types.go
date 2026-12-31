package configapply

import (
	"github.com/tingly-dev/tingly-box/internal/agent"
)

// ApplyClaudeConfigRequest is the request body for ApplyClaudeConfig.
//
// `preferences` is the source of truth: each field's JSON tag is the
// Claude Code env var it controls, and ToEnv emits exactly the map
// written under "env" in ~/.claude/settings.json. `installStatusLine`
// is orthogonal — it just toggles the statusLine stanza in settings.json.
type ApplyClaudeConfigRequest struct {
	InstallStatusLine bool `json:"installStatusLine,omitempty"`
	// Preferences are required unless Reapply is set.
	Preferences *agent.ClaudeCodePrefs `json:"preferences,omitempty"`
	DefaultMode string                 `json:"defaultMode,omitempty"`
	// ShowThinkingSummaries controls the top-level showThinkingSummaries key in
	// settings.json. nil falls back to agent.DefaultClaudeCodeShowThinkingSummaries.
	ShowThinkingSummaries *bool `json:"showThinkingSummaries,omitempty"`
	// CoAuthoredBy controls both includeCoAuthoredBy and attribution in
	// settings.json. nil, or the value the file already has, leaves them as
	// written; a file that says nothing gets agent.DefaultClaudeCodeCoAuthoredBy
	// (off).
	CoAuthoredBy *bool `json:"coAuthoredBy,omitempty"`
	// Nil leaves the existing setting unchanged.
	SkipWebFetchPreflight *bool `json:"skipWebFetchPreflight,omitempty"`
	// Reapply re-applies what settings.json holds (the CLI's apply), with the
	// model slots and window the rules give now; every other field but
	// InstallStatusLine (true adds the status line) is ignored.
	Reapply bool `json:"reapply,omitempty"`
}

// PreviewClaudeConfigRequest asks for the Claude Code dialog's preview.
type PreviewClaudeConfigRequest struct {
	// Preferences are the dialog's values; nil means what settings.json holds
	// (tb's defaults for what a file tb has not applied leaves out).
	Preferences *agent.ClaudeCodePrefs `json:"preferences,omitempty"`
	// Defaults previews tb's defaults instead (the dialog's reset).
	Defaults bool `json:"defaults,omitempty"`
	// BaseURL is the address the manual config points at (the one the
	// browser reached tb at); empty means the server's listen address.
	BaseURL string `json:"baseUrl,omitempty"`
}

// ClaudeConfigPreviewResponse is the dialog's preview: the preferences an
// apply writes (the rules' model slots and window in them) and the env.
type ClaudeConfigPreviewResponse struct {
	Success     bool                  `json:"success"`
	Preferences agent.ClaudeCodePrefs `json:"preferences"`
	Env         map[string]string     `json:"env"`
}

const DefaultClaudeCodeDefaultMode = agent.DefaultClaudeCodeDefaultMode

// ApplyConfigResponse is the response for ApplyClaudeConfig
type ApplyConfigResponse struct {
	Success          bool              `json:"success"`
	SettingsResult   agent.ApplyResult `json:"settingsResult"`
	OnboardingResult agent.ApplyResult `json:"onboardingResult"`
	CreatedFiles     []string          `json:"createdFiles"`
	UpdatedFiles     []string          `json:"updatedFiles"`
	BackupPaths      []string          `json:"backupPaths"`
}

// ClaudeCodeEnvResponse returns the gateway-routing environment variables
// for the Claude Code CLI (ANTHROPIC_BASE_URL, model tiers, etc.).
type ClaudeCodeEnvResponse struct {
	Success bool     `json:"success"`
	Env     []string `json:"env,omitempty"`
	Error   string   `json:"error,omitempty"`
}

// ClaudeConfigResponse returns the typed values currently persisted in the
// user's main ~/.claude/settings.json so the frontend can restore Apply state.
type ClaudeConfigResponse struct {
	Success               bool                  `json:"success"`
	Exists                bool                  `json:"exists"`
	Preferences           agent.ClaudeCodePrefs `json:"preferences"`
	DefaultMode           string                `json:"defaultMode"`
	InstallStatusLine     bool                  `json:"installStatusLine"`
	ShowThinkingSummaries bool                  `json:"showThinkingSummaries"`
	CoAuthoredBy          bool                  `json:"coAuthoredBy"`
	SkipWebFetchPreflight *bool                 `json:"skipWebFetchPreflight,omitempty"`
}

// CodexConfigResponse returns the typed values currently persisted in the
// user's ~/.codex/config.toml so the frontend can restore Apply state on reopen.
// Routing/auth-owned fields (model, model_provider, the gateway token) are NOT
// returned — same safety stance as ClaudeConfigResponse. writeCatalog is inferred
// from the presence of model_catalog_json in config.toml.
type CodexConfigResponse struct {
	Success      bool             `json:"success"`
	Exists       bool             `json:"exists"`
	Preferences  agent.CodexPrefs `json:"preferences"`
	WriteCatalog bool             `json:"writeCatalog"`
	// RespectSystemProxy is `[features] respect_system_proxy` in config.toml,
	// whoever wrote it (see .design/codex-system-proxy.md).
	RespectSystemProxy bool `json:"respectSystemProxy"`
}

// ApplyOpenCodeConfigResponse is the response for ApplyOpenCodeConfigFromState
type ApplyOpenCodeConfigResponse struct {
	agent.ApplyResult
}

// OpenCodeConfigPreviewResponse is the response for GetOpenCodeConfigPreview
type OpenCodeConfigPreviewResponse struct {
	Success    bool   `json:"success"`
	ConfigJSON string `json:"configJson"`
	ScriptWin  string `json:"scriptWindows"`
	ScriptUnix string `json:"scriptUnix"`
	Message    string `json:"message,omitempty"`
}

// ApplyCodexConfigRequest is the request body for the Codex apply and preview
// endpoints. `preferences` is the typed, whitelisted set of Codex config.toml
// keys (see agent.CodexPrefs). nil means "use built-in defaults".
// `writeCatalog` controls whether ~/.codex/tingly-model-catalog.json is written
// and model_catalog_json is set in config.toml. nil defaults to true.
type ApplyCodexConfigRequest struct {
	Preferences  *agent.CodexPrefs `json:"preferences"`
	WriteCatalog *bool             `json:"writeCatalog"`

	// RespectSystemProxy sets (true) or removes (false) `[features]
	// respect_system_proxy` in config.toml, in every auth mode. nil leaves the
	// file's current value alone. Other [features] keys are never touched.
	RespectSystemProxy *bool `json:"respectSystemProxy,omitempty"`

	// AuthMode selects how ~/.codex/auth.json and the gateway credential are
	// wired:
	//   - "" / "apikey": gateway routing, key written to auth.json (OPENAI_API_KEY).
	//   - "chatgpt": no gateway; exports the OAuth tokens of OAuthProviderUUID
	//     to auth.json so codex CLI talks directly to OpenAI. tingly-box stops
	//     managing the tokens after apply — codex CLI owns refresh from then on.
	//   - "hybrid": gateway routing WITH the key kept in config.toml's provider
	//     stanza (experimental_bearer_token), leaving auth.json free to hold a
	//     native ChatGPT login so Codex App still sees the official account.
	AuthMode string `json:"authMode,omitempty"`

	// OAuthProviderUUID identifies the Codex OAuth provider whose tokens
	// should be exported to auth.json. Required when AuthMode == "chatgpt";
	// optional when "hybrid" (omit to leave any existing auth.json untouched).
	OAuthProviderUUID string `json:"oauthProviderUuid,omitempty"`
}

// ApplyCodexConfigResponse is the response for ApplyCodexConfigFromState.
type ApplyCodexConfigResponse struct {
	Success        bool              `json:"success"`
	ConfigResult   agent.ApplyResult `json:"configResult"`
	AuthResult     agent.ApplyResult `json:"authResult"`
	CatalogWritten bool              `json:"catalogWritten"`
	Models         []string          `json:"models"`
	Message        string            `json:"message,omitempty"`
}

// CodexConfigPreviewResponse is the response for GetCodexConfigPreview.
type CodexConfigPreviewResponse struct {
	Success     bool     `json:"success"`
	ConfigToml  string   `json:"configToml"`
	AuthJson    string   `json:"authJson"`
	CatalogJson string   `json:"catalogJson,omitempty"`
	Models      []string `json:"models"`
	Message     string   `json:"message,omitempty"`
}

// PreviewCodexConfigRequest is the body of the Codex preview: the apply body
// plus the address the manual config points at.
type PreviewCodexConfigRequest struct {
	ApplyCodexConfigRequest
	// BaseURL is where the user copies the manual config to: the address the
	// browser reached tb at. Empty means the server's listen address. Apply
	// never reads it (it writes this machine's files, see LocalBaseURL).
	BaseURL string `json:"baseUrl,omitempty"`
}

// ApplyDshConfigRequest is the request body for the DeepSeek Harness (dsh)
// apply and preview endpoints. `preferences` is the typed, whitelisted set of
// settings.yaml provider-stanza keys (see agent.DshPrefs). nil means "use
// built-in defaults".
type ApplyDshConfigRequest struct {
	Preferences *agent.DshPrefs `json:"preferences"`
}

// PreviewDshConfigRequest is the body of the dsh preview: the apply body plus
// the address the manual config points at (see PreviewCodexConfigRequest).
type PreviewDshConfigRequest struct {
	ApplyDshConfigRequest
	BaseURL string `json:"baseUrl,omitempty"`
}

// ApplyDshConfigResponse is the response for ApplyDshConfigFromState.
type ApplyDshConfigResponse struct {
	Success           bool              `json:"success"`
	SettingsResult    agent.ApplyResult `json:"settingsResult"`
	CredentialsResult agent.ApplyResult `json:"credentialsResult"`
	Models            []string          `json:"models"`
	Message           string            `json:"message,omitempty"`
}

// DshConfigResponse returns the typed values currently persisted in the
// user's $DSH_HOME/settings.yaml so the frontend can restore Apply state on
// reopen. Routing/auth-owned fields (models, baseURL, the gateway token) are
// NOT returned — same safety stance as CodexConfigResponse.
type DshConfigResponse struct {
	Success     bool           `json:"success"`
	Exists      bool           `json:"exists"`
	Preferences agent.DshPrefs `json:"preferences"`
}

// DshConfigPreviewResponse is the response for GetDshConfigPreview.
type DshConfigPreviewResponse struct {
	Success         bool     `json:"success"`
	SettingsYaml    string   `json:"settingsYaml"`
	CredentialsYaml string   `json:"credentialsYaml"`
	Models          []string `json:"models"`
	Message         string   `json:"message,omitempty"`
}

// ApplyWorkBuddyConfigResponse is the response for ApplyWorkBuddyConfigFromState.
type ApplyWorkBuddyConfigResponse struct {
	agent.WorkBuddyApplyResult
}

// WorkBuddyConfigPreviewResponse is the response for GetWorkBuddyConfigPreview.
// ConfigJSON is the models.json content Auto Config would merge in, API key masked.
type WorkBuddyConfigPreviewResponse struct {
	Success    bool     `json:"success"`
	ConfigJSON string   `json:"configJson"`
	Path       string   `json:"path,omitempty"`
	Models     []string `json:"models"`
	Message    string   `json:"message,omitempty"`
}

// RestoreConfigResponse is the response for the restore endpoints. It mirrors
// the agent.RestoreAgentResult so callers can drive UI from the same data
// the CLI prints.
type RestoreConfigResponse struct {
	Success           bool     `json:"success"`
	AgentType         string   `json:"agentType"`
	RestoredFiles     []string `json:"restoredFiles"`
	PreRestoreBackups []string `json:"preRestoreBackups"`
	Failures          []string `json:"failures,omitempty"`
	Message           string   `json:"message"`
}

// ConfigBackupsResponse is the response for ListConfigBackups: every backup of
// one restorable config file (claude_settings, claude_onboarding, opencode),
// newest first.
type ConfigBackupsResponse struct {
	Success    bool   `json:"success"`
	ConfigType string `json:"configType"`
	// TargetPath is the config file the backups restore to, in "~" form.
	TargetPath string                   `json:"targetPath"`
	Backups    []agent.ConfigBackupInfo `json:"backups"`
	Error      string                   `json:"error,omitempty"`
}

// RestoreBackupRequest is the body of POST /config/restore/:configType: the
// backup file to restore, as listed by GET /config/backups/:configType.
type RestoreBackupRequest struct {
	BackupPath string `json:"backupPath"`
}

// RestoreBackupResponse is the response for restoring a specific backup.
type RestoreBackupResponse struct {
	Success bool `json:"success"`
	// RestoredPath is the config file that was restored, in "~" form.
	RestoredPath string `json:"restoredPath"`
	// RestoredFrom is the backup file that was restored.
	RestoredFrom string `json:"restoredFrom,omitempty"`
	// BackupPath is the safety backup of the config that was live before the
	// restore; it is itself a backup that can be restored from.
	BackupPath string `json:"backupPath"`
	Message    string `json:"message"`
	Error      string `json:"error,omitempty"`
}

// DeleteConfigBackupResponse is the response for DeleteConfigBackup.
type DeleteConfigBackupResponse struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
	Error   string `json:"error,omitempty"`
}
