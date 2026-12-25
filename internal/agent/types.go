package agent

// CLI and TUI operations

// AgentType identifies an external tool supported by the CLI and TUI.
type AgentType string

const (
	// AgentTypeClaudeCode represents Claude Code agent
	AgentTypeClaudeCode AgentType = "claude-code"

	// AgentTypeOpenCode identifies the OpenCode client
	AgentTypeOpenCode AgentType = "opencode"

	// AgentTypeCodex represents the OpenAI Codex CLI
	AgentTypeCodex AgentType = "codex"

	// AgentTypeDsh represents the DeepSeek Harness CLI
	AgentTypeDsh AgentType = "dsh"
)

// String returns the string representation of AgentType
func (at AgentType) String() string {
	return string(at)
}

// IsValid checks if the AgentType is valid
func (at AgentType) IsValid() bool {
	_, ok := GetAgentInfo(at)
	return ok
}

// ApplyAgentRequest represents a request to apply agent configuration
type ApplyAgentRequest struct {
	// AgentType is the type of agent to configure (required)
	AgentType AgentType

	// Provider is the provider UUID to use (optional, prompts if empty)
	Provider string

	// Model is the model name to use (optional, prompts if empty)
	Model string

	// Unified specifies unified mode for claude-code (single config for all models)
	// Only applicable for AgentTypeClaudeCode
	Unified bool

	// Yes skips the confirmation prompt (CLI's -y/--yes)
	Yes bool

	// Preview shows what would be applied without actually applying
	Preview bool

	// InstallStatusLine installs the status line script for Claude Code
	// Only applicable for AgentTypeClaudeCode
	InstallStatusLine bool
}

// ApplyAgentResult represents the result of applying agent configuration
type ApplyAgentResult struct {
	// Success indicates whether the operation completed successfully
	Success bool

	// AgentType is the type of agent that was configured
	AgentType AgentType

	// ProviderName is the name of the provider that was selected
	ProviderName string

	// ProviderUUID is the UUID of the provider that was selected
	ProviderUUID string

	// Model is the model name that was selected
	Model string

	// ConfigFiles lists the files that were created or updated
	ConfigFiles []string

	// BackupPaths lists the paths to backup files created
	BackupPaths []string

	// RulesCreated indicates how many new routing rules were created
	RulesCreated int

	// RulesUpdated indicates how many existing routing rules were updated
	RulesUpdated int

	// Warnings collects non-fatal messages emitted during apply, e.g. when
	// no routing service is configured yet so rule sync is skipped.
	Warnings []string

	// Message contains a human-readable result message
	Message string
}

// RestoreAgentRequest represents a request to restore agent configuration
// from the most recent on-disk backup.
type RestoreAgentRequest struct {
	// AgentType is the type of agent to restore (required)
	AgentType AgentType

	// Yes skips the confirmation prompt (CLI's -y/--yes)
	Yes bool
}

// RestoreAgentResult represents the result of restoring agent configuration.
type RestoreAgentResult struct {
	// Success is true only when every relevant config file was restored
	// without error.
	Success bool

	// AgentType is the type of agent that was restored.
	AgentType AgentType

	// RestoredFiles lists "<original> <- <backup>" entries for files that
	// were successfully restored.
	RestoredFiles []string

	// PreRestoreBackups lists the safety snapshots taken of each live file
	// before the restore overwrote it.
	PreRestoreBackups []string

	// Failures lists per-file error messages, e.g. "no backup found".
	// Non-empty Failures with empty RestoredFiles means Success == false.
	Failures []string

	// Message is a human-readable summary suitable for CLI output.
	Message string
}

// Generated configuration files

// These types describe the parts of external configuration files generated
// by tingly-box. Writers merge them into maps to preserve unrelated fields.

// Claude Code

// ClaudeSettingsPayload contains the generated environment. Existing settings
// remain dynamic so the merge preserves keys and values owned by the user.
type ClaudeSettingsPayload struct {
	Env map[string]string `json:"env"`
}

type ClaudeCommand struct {
	Command string `json:"command"`
	Type    string `json:"type"`
}

// ClaudeHookEntry describes a single generated command for a matcher.
type ClaudeHookEntry struct {
	Hooks   [1]ClaudeCommand `json:"hooks"`
	Matcher string           `json:"matcher"`
}

type ClaudeOnboarding struct {
	HasCompletedOnboarding bool `json:"hasCompletedOnboarding"`
}

// Codex

type CodexProvider struct {
	BaseURL            string `toml:"base_url"`
	BearerToken        string `toml:"experimental_bearer_token,omitempty"`
	Name               string `toml:"name"`
	RequiresOpenAIAuth bool   `toml:"requires_openai_auth"`
	WireAPI            string `toml:"wire_api"`
}

type CodexProfile struct {
	Model            string `toml:"model"`
	Provider         string `toml:"model_provider"`
	ReasoningEffort  string `toml:"model_reasoning_effort,omitempty"`
	ReasoningSummary string `toml:"model_reasoning_summary,omitempty"`
	Verbosity        string `toml:"model_verbosity,omitempty"`
}

type CodexModelCatalog struct {
	Schema string              `json:"$schema"`
	Models []CodexCatalogModel `json:"models"`
}

type CodexReasoningLevel struct {
	Description string `json:"description"`
	Effort      string `json:"effort"`
}

type CodexTruncationPolicy struct {
	Limit int    `json:"limit"`
	Mode  string `json:"mode"`
}

type CodexCatalogModel struct {
	ApplyPatchToolType            string                `json:"apply_patch_tool_type"`
	AutoCompactTokenLimit         int                   `json:"auto_compact_token_limit"`
	BaseInstructions              string                `json:"base_instructions"`
	ContextWindow                 int                   `json:"context_window"`
	DefaultReasoningLevel         string                `json:"default_reasoning_level"`
	DefaultReasoningSummary       string                `json:"default_reasoning_summary"`
	Description                   string                `json:"description"`
	DisplayName                   string                `json:"display_name"`
	EffectiveContextWindowPercent int                   `json:"effective_context_window_percent"`
	ExperimentalSupportedTools    []string              `json:"experimental_supported_tools"`
	InputModalities               []string              `json:"input_modalities"`
	MaxContextWindow              int                   `json:"max_context_window"`
	Priority                      int                   `json:"priority"`
	ShellType                     string                `json:"shell_type"`
	Slug                          string                `json:"slug"`
	SupportVerbosity              bool                  `json:"support_verbosity"`
	SupportedInAPI                bool                  `json:"supported_in_api"`
	SupportedReasoningLevels      []CodexReasoningLevel `json:"supported_reasoning_levels"`
	SupportsParallelToolCalls     bool                  `json:"supports_parallel_tool_calls"`
	SupportsReasoningSummaries    bool                  `json:"supports_reasoning_summaries"`
	TruncationPolicy              CodexTruncationPolicy `json:"truncation_policy"`
	Visibility                    string                `json:"visibility"`
}

// CodexChatGPTTokens carries the OAuth credentials needed to materialize a
// native ChatGPT-login `auth.json`.
type CodexChatGPTTokens struct {
	AccessToken  string `json:"access_token"`
	AccountID    string `json:"account_id,omitempty"`
	IDToken      string `json:"id_token,omitempty"`
	RefreshToken string `json:"refresh_token"`
}

type CodexAuthFile struct {
	APIKey      *string             `json:"OPENAI_API_KEY,omitempty"`
	AuthMode    string              `json:"auth_mode,omitempty"`
	LastRefresh string              `json:"last_refresh,omitempty"`
	Tokens      *CodexChatGPTTokens `json:"tokens,omitempty"`
}

// OpenCode

// OpenCodeConfigPayload describes only the generated part of opencode.json.
type OpenCodeConfigPayload struct {
	Schema   string                            `json:"$schema"`
	Provider map[string]OpenCodeProviderConfig `json:"provider"`
}

type OpenCodeProviderConfig struct {
	Models  map[string]OpenCodeModel `json:"models"`
	Name    string                   `json:"name"`
	NPM     string                   `json:"npm"`
	Options OpenCodeOptions          `json:"options"`
}

type OpenCodeOptions struct {
	APIKey  string `json:"apiKey"`
	BaseURL string `json:"baseURL"`
}

type OpenCodeModel struct {
	Attachment bool                `json:"attachment,omitempty"`
	Modalities *OpenCodeModalities `json:"modalities,omitempty"`
	Name       string              `json:"name"`
}

type OpenCodeModalities struct {
	Input  []string `json:"input"`
	Output []string `json:"output"`
}

// DeepSeek Harness

type DshModel struct {
	ID string `yaml:"id"`
}

type DshProvider struct {
	API          string     `yaml:"api"`
	APIKeyEnv    string     `yaml:"apiKeyEnv"`
	BaseURL      string     `yaml:"baseURL"`
	DefaultInput []string   `yaml:"defaultInput,omitempty"`
	Models       []DshModel `yaml:"models"`
}

// WorkBuddy

type WorkBuddyModelEntry struct {
	APIKey            string `json:"apiKey"`
	ID                string `json:"id"`
	Name              string `json:"name"`
	SupportsImages    bool   `json:"supportsImages"`
	SupportsReasoning bool   `json:"supportsReasoning"`
	SupportsToolCall  bool   `json:"supportsToolCall"`
	URL               string `json:"url"`
	Vendor            string `json:"vendor"`
}
