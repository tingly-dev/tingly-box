package agent

const openCodeSchema = "https://opencode.ai/config.json"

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

// openCodeModelEntry builds a single OpenCode provider model entry.
//
// OpenCode only shows the image-attachment affordance and forwards image
// content for a custom (non-catalog) provider model when the model entry
// explicitly declares attachment/modalities support — otherwise it defaults
// both to false/text-only (see sst/opencode's provider.ts: capabilities are
// derived from `model.attachment ?? false` and
// `model.modalities?.input?.includes("image") ?? false`). tingly-box has no
// per-model vision-capability data of its own yet, so — mirroring the same
// conservative-but-permissive stance ApplyCodexConfig's RenderCodexModelCatalog
// already takes for Codex (input_modalities always ["text", "image"]) — every
// model tingly-box writes into opencode.json is declared attachment-capable.
func openCodeModelEntry(name string) OpenCodeModel {
	return OpenCodeModel{Name: name, Attachment: true, Modalities: &OpenCodeModalities{
		Input: []string{"text", "image"}, Output: []string{"text"},
	}}
}

// BuildOpenCodeModels builds the OpenCode provider "models" map from a list
// of request-model names, declaring each as attachment/vision-capable (see
// openCodeModelEntry). An empty list falls back to the single default model
// "tingly-opencode" so a fresh setup with no routing rules yet still gets a
// usable config.
func BuildOpenCodeModels(names []string) map[string]OpenCodeModel {
	if len(names) == 0 {
		return map[string]OpenCodeModel{
			"tingly-opencode": openCodeModelEntry("tingly-opencode"),
		}
	}
	models := make(map[string]OpenCodeModel, len(names))
	for _, name := range names {
		models[name] = openCodeModelEntry(name)
	}
	return models
}

// BuildOpenCodeConfig generates the gateway provider for preview and apply.
func BuildOpenCodeConfig(configBaseURL, apiKey string, models map[string]OpenCodeModel) OpenCodeConfigPayload {
	if len(models) == 0 {
		models = BuildOpenCodeModels(nil)
	}
	provider := OpenCodeProviderConfig{
		Name:    "tingly-box",
		NPM:     "@ai-sdk/anthropic",
		Options: OpenCodeOptions{BaseURL: configBaseURL, APIKey: apiKey},
		Models:  models,
	}
	return OpenCodeConfigPayload{
		Schema:   openCodeSchema,
		Provider: map[string]OpenCodeProviderConfig{"tingly-box": provider},
	}
}
