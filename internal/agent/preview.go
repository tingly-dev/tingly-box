package agent

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// Manual previews use the validated browser URL. Apply uses the local gateway.
type OpenCodePreview struct{ ConfigJSON, ScriptWin, ScriptUnix string }

func PreviewOpenCode(cfg *config.Config, baseURL string) (OpenCodePreview, error) {
	data, err := json.MarshalIndent(OpenCodeConfig(cfg, baseURL), "", "  ")
	if err != nil {
		return OpenCodePreview{}, fmt.Errorf("Failed to generate config JSON: %w", err)
	}
	configJSON := string(data)
	return OpenCodePreview{
		ConfigJSON: configJSON,
		ScriptWin:  generateOpenCodeScript(configJSON, "windows"),
		ScriptUnix: generateOpenCodeScript(configJSON, "unix"),
	}, nil
}

// Both setup scripts embed the same generated settings shown in the preview.
func generateOpenCodeScript(configJSON, platform string) string {
	nodeCode := fmt.Sprintf(`const fs = require("fs");
const path = require("path");
const os = require("os");

const homeDir = os.homedir();
const configDir = path.join(homeDir, ".config", "opencode");
const configPath = path.join(configDir, "opencode.json");

// Create config directory if it doesn't exist
if (!fs.existsSync(configDir)) {
    fs.mkdirSync(configDir, { recursive: true });
}

const generated = %s;

let existingConfig = {};
if (fs.existsSync(configPath)) {
    const content = fs.readFileSync(configPath, "utf-8");
    existingConfig = JSON.parse(content);
}

// Merge providers
const newConfig = {
    ...existingConfig,
    "$schema": existingConfig["$schema"] || generated["$schema"],
    "provider": {
        ...(existingConfig.provider || {}),
        ...generated.provider
    }
};

fs.writeFileSync(configPath, JSON.stringify(newConfig, null, 2));
console.log("OpenCode config written to", configPath);`, configJSON)

	if platform == "windows" {
		// A literal here-string keeps PowerShell from expanding $schema or user values.
		return "# PowerShell - Run in PowerShell\nnode -e @'\n" + nodeCode + "\n'@"
	}
	// Unix - escape single quotes
	escapedCode := strings.ReplaceAll(nodeCode, "'", "'\\''")
	return "# Bash - Run in terminal\nnode -e '" + escapedCode + "'"
}

type CodexPreview struct {
	ConfigTOML, AuthJSON, CatalogJSON string
	Models                            []string
}

func PreviewCodex(cfg *config.Config, baseURL string, req CodexApply) (CodexPreview, error) {
	models, windows, prefs := CodexRuleInputs(cfg, req.Prefs)
	apiKey := cfg.GetModelToken()
	bearer := ""
	if req.AuthMode == CodexAuthHybrid {
		bearer = apiKey
	}
	data, err := RenderCodexConfigTOML(codexEndpoint(baseURL), models, prefs, req.WriteCatalog, bearer, req.RespectSystemProxy != nil && *req.RespectSystemProxy)
	if err != nil {
		return CodexPreview{}, fmt.Errorf("Failed to render config: %w", err)
	}
	preview := CodexPreview{ConfigTOML: string(data), Models: models}
	// Hybrid preserves the native login and embeds the gateway token in TOML.
	if req.AuthMode != CodexAuthHybrid {
		auth, err := json.MarshalIndent(CodexAuthFile{APIKey: &apiKey}, "", "  ")
		if err != nil {
			return CodexPreview{}, fmt.Errorf("Failed to render auth: %w", err)
		}
		preview.AuthJSON = string(auth)
	}
	if req.WriteCatalog && len(models) > 0 {
		if catalog, err := RenderCodexModelCatalogWithPrefs(models, windows, prefs); err == nil {
			preview.CatalogJSON = string(catalog)
		}
	}
	return preview, nil
}

type DshPreview struct {
	SettingsYAML, CredentialsYAML string
	Models                        []string
}

func PreviewDsh(cfg *config.Config, baseURL string, prefs *DshPrefs) (DshPreview, error) {
	if prefs == nil {
		prefs = DefaultDshPrefs()
	}
	models := ScenarioRuleModels(cfg, typ.ScenarioDsh)
	settings, err := RenderDshSettingsYAML(dshEndpoint(baseURL), models, prefs)
	if err != nil {
		return DshPreview{}, fmt.Errorf("Failed to render settings: %w", err)
	}
	creds, err := RenderDshCredentialsYAML(cfg.GetModelToken())
	if err != nil {
		return DshPreview{}, fmt.Errorf("Failed to render credentials: %w", err)
	}
	return DshPreview{SettingsYAML: string(settings), CredentialsYAML: string(creds), Models: models}, nil
}
