package model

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
