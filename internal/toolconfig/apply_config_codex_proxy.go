package toolconfig

import (
	"fmt"
	"os"
	"path/filepath"

	tomlpkg "github.com/pelletier/go-toml/v2"
)

// Codex's `[features] respect_system_proxy` flag (experimental, off by default
// in Codex). Without it Codex's WebSocket to OpenAI ignores both the macOS /
// Windows system proxy and HTTPS_PROXY. See .design/codex-system-proxy.md.
//
// tb owns only this one key of the `[features]` table: every other feature
// key the user wrote is left alone, and turning the switch off deletes just
// this key (and the table, when that leaves it empty).
const (
	codexFeaturesTable          = "features"
	codexRespectSystemProxyFlag = "respect_system_proxy"
)

// codexRespectsSystemProxy reports whether a parsed config.toml has
// `[features] respect_system_proxy = true`.
func codexRespectsSystemProxy(cfg map[string]interface{}) bool {
	features, _ := cfg[codexFeaturesTable].(map[string]interface{})
	on, _ := features[codexRespectSystemProxyFlag].(bool)
	return on
}

// setCodexRespectSystemProxy sets (on) or removes (off) the flag in a parsed
// config.toml and reports whether cfg changed.
func setCodexRespectSystemProxy(cfg map[string]interface{}, on bool) bool {
	features, isTable := cfg[codexFeaturesTable].(map[string]interface{})
	if on {
		if cur, ok := features[codexRespectSystemProxyFlag].(bool); ok && cur {
			return false
		}
		if !isTable {
			// Missing, or not a table (which Codex would reject anyway).
			features = map[string]interface{}{}
			cfg[codexFeaturesTable] = features
		}
		features[codexRespectSystemProxyFlag] = true
		return true
	}
	if _, ok := features[codexRespectSystemProxyFlag]; !ok {
		return false
	}
	delete(features, codexRespectSystemProxyFlag)
	if len(features) == 0 {
		delete(cfg, codexFeaturesTable)
	}
	return true
}

// readCodexConfigTOML parses ~/.codex/config.toml. A missing or unparseable
// file is not an error: ok is false and the caller falls back to its defaults.
func readCodexConfigTOML() (cfg map[string]interface{}, ok bool, err error) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return nil, false, fmt.Errorf("failed to get home directory: %w", err)
	}
	data, err := os.ReadFile(filepath.Join(homeDir, ".codex", "config.toml"))
	if err != nil {
		return nil, false, nil
	}
	cfg = map[string]interface{}{}
	if err := tomlpkg.Unmarshal(data, &cfg); err != nil {
		return nil, false, nil
	}
	return cfg, true, nil
}

// ReadCodexRespectSystemProxy reports whether ~/.codex/config.toml turns the
// flag on, whoever wrote it. A missing or unparseable file reads as off.
func ReadCodexRespectSystemProxy() (bool, error) {
	cfg, _, err := readCodexConfigTOML()
	if err != nil {
		return false, err
	}
	return codexRespectsSystemProxy(cfg), nil
}

// ApplyCodexSystemProxy sets or removes the flag in ~/.codex/config.toml,
// creating the file only when turning it on. A file that already matches is
// not rewritten. backup asks for a backup of the file before it is changed;
// callers that have just backed it up in the same apply pass false, so
// `agent restore codex` still goes back to the user's own file.
func ApplyCodexSystemProxy(on bool, backup bool) (*ApplyResult, error) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("failed to get home directory: %w", err)
	}
	if homeDir == "" {
		return nil, fmt.Errorf("home directory resolved to empty path")
	}
	configDir := filepath.Join(homeDir, ".codex")
	targetPath := filepath.Join(configDir, "config.toml")
	result := &ApplyResult{}

	cfg := map[string]interface{}{}
	data, readErr := os.ReadFile(targetPath)
	exists := readErr == nil
	if exists {
		if err := tomlpkg.Unmarshal(data, &cfg); err != nil {
			result.Message = fmt.Sprintf("Failed to parse existing TOML: %v", err)
			return result, nil
		}
	}

	if !setCodexRespectSystemProxy(cfg, on) {
		result.Success = true
		result.Message = fmt.Sprintf("%s already up to date", targetPath)
		return result, nil
	}

	if exists {
		if backup {
			backupPath, err := backupFile(targetPath)
			if err != nil {
				result.Message = fmt.Sprintf("Failed to create backup: %v", err)
				return result, nil
			}
			result.BackupPath = backupPath
		}
		result.Updated = true
	} else {
		if err := os.MkdirAll(configDir, 0755); err != nil {
			result.Message = fmt.Sprintf("Failed to create directory: %v", err)
			return result, nil
		}
		result.Created = true
	}

	out, err := tomlpkg.Marshal(cfg)
	if err != nil {
		result.Message = fmt.Sprintf("Failed to marshal TOML: %v", err)
		return result, nil
	}
	if err := os.WriteFile(targetPath, out, 0644); err != nil {
		result.Message = fmt.Sprintf("Failed to write file: %v", err)
		return result, nil
	}
	result.Success = true
	result.Message = fmt.Sprintf("Updated %s", targetPath)
	return result, nil
}
