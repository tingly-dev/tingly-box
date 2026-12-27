package agent

import "maps"

// ClaudeSettingsPayload describes the environment section of settings.json.
type ClaudeSettingsPayload struct {
	Env map[string]string `json:"env"`
}

// MergeEnv returns a new environment. A nil managedKeys replaces the entire
// environment. Otherwise, only the listed keys are cleared before applying Env.
// Existing values can include non-string JSON, which is preserved as-is.
func (p ClaudeSettingsPayload) MergeEnv(existing map[string]any, managedKeys []string) map[string]any {
	env := make(map[string]any, len(p.Env))
	if managedKeys != nil {
		maps.Copy(env, existing)
		for _, key := range managedKeys {
			delete(env, key)
		}
	}
	for key, value := range p.Env {
		env[key] = value
	}
	return env
}

// CodexChatGPTTokens is the tokens object in a Codex ChatGPT auth.json.
type CodexChatGPTTokens struct {
	AccessToken  string `json:"access_token"`
	AccountID    string `json:"account_id,omitempty"`
	IDToken      string `json:"id_token,omitempty"`
	RefreshToken string `json:"refresh_token"`
}

// OpenCodeConfigSchema is the default JSON schema for opencode.json.
const OpenCodeConfigSchema = "https://opencode.ai/config.json"

// OpenCodeConfigPayload describes the provider section of opencode.json.
type OpenCodeConfigPayload struct {
	Schema   string                            `json:"$schema,omitempty"`
	Provider map[string]OpenCodeProviderConfig `json:"provider"`
}

// OpenCodeProviderConfig describes a provider backed by an AI SDK package.
type OpenCodeProviderConfig struct {
	Models  map[string]OpenCodeModel `json:"models,omitempty"`
	Name    string                   `json:"name"`
	NPM     string                   `json:"npm"`
	Options *OpenCodeProviderOptions `json:"options,omitempty"`
}

// OpenCodeProviderOptions configures an API endpoint and its credentials.
type OpenCodeProviderOptions struct {
	APIKey  string `json:"apiKey"`
	BaseURL string `json:"baseURL"`
}

// OpenCodeModel describes a model and its optional attachment capabilities.
type OpenCodeModel struct {
	Attachment bool                `json:"attachment,omitempty"`
	Modalities *OpenCodeModalities `json:"modalities,omitempty"`
	Name       string              `json:"name"`
}

// OpenCodeModalities lists the media types a model accepts and produces.
type OpenCodeModalities struct {
	Input  []string `json:"input"`
	Output []string `json:"output"`
}

// MergeInto replaces the named providers in an opencode.json document,
// preserving other providers, unknown fields and any existing schema.
// It updates dst in place and allocates a document if dst is nil.
func (p OpenCodeConfigPayload) MergeInto(dst map[string]any) map[string]any {
	if dst == nil {
		dst = make(map[string]any)
	}
	if _, ok := dst["$schema"]; !ok {
		schema := p.Schema
		if schema == "" {
			schema = OpenCodeConfigSchema
		}
		dst["$schema"] = schema
	}
	if typed, ok := dst["provider"].(map[string]OpenCodeProviderConfig); ok {
		if typed == nil {
			typed = make(map[string]OpenCodeProviderConfig)
		}
		maps.Copy(typed, p.Provider)
		dst["provider"] = typed
		return dst
	}
	providers, _ := dst["provider"].(map[string]any)
	if providers == nil {
		providers = make(map[string]any)
	}
	for name, provider := range p.Provider {
		providers[name] = provider
	}
	dst["provider"] = providers
	return dst
}
