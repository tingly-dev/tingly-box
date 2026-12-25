package model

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
