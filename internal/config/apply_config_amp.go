package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Amp's `amp.url` backend override: point the Amp CLI at this gateway.
//
// The Amp CLI sends its backend calls to amp.url: model requests under
// /api/provider/{anthropic,openai}/... and account/thread calls under
// /api/*. The credential it sends is the user's Amp API key (sgamp_...),
// stored as apiKey@<amp.url> in the secrets file — not a Tingly Box token.
// This mirrors the protocol implemented by third-party Amp proxies
// (ampcode-connector, CLIProxyAPI); see .design/amp.md.
//
// Files:
//   - ~/.config/amp/settings.json — {"amp.url": "<gateway>"}
//   - ~/.local/share/amp/secrets.json — {"apiKey@<gateway>": "<Amp API key>"}
//
// Apply copies the Amp API key already on the machine (the one `amp login`
// stored for https://ampcode.com) to the local URL; it never writes a Tingly
// Box token there.

const ampSettingsFileName = "settings.json"
const ampSettingsJSONCName = "settings.jsonc"

// ampURLKey is the settings key that points Amp's backend at the gateway.
const ampURLKey = "amp.url"

// ampCanonicalURL is Amp's own backend; its secrets entry is the user's API
// key from `amp login`, which Apply reuses for the local override.
const ampCanonicalURL = "https://ampcode.com"

// ampConfigDir resolves Amp's user config directory. The official docs name
// ~/.config/amp on macOS, Linux and Windows.
func ampConfigDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("failed to get home directory: %w", err)
	}
	if home == "" {
		return "", fmt.Errorf("home directory resolved to empty path")
	}
	return filepath.Join(home, ".config", "amp"), nil
}

// ampDataDir resolves the directory holding Amp's secrets file. The secrets
// path is not part of Amp's settings docs; this uses ~/.local/share on every
// OS — the path third-party proxies and the home-based settings file use.
func ampDataDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("failed to get home directory: %w", err)
	}
	if home == "" {
		return "", fmt.Errorf("home directory resolved to empty path")
	}
	return filepath.Join(home, ".local", "share", "amp"), nil
}

// AmpSettingsPath returns the settings file tb reads and writes.
func AmpSettingsPath() (string, error) {
	dir, err := ampConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, ampSettingsFileName), nil
}

// AmpSecretsPath returns the secrets file tb reads and writes.
func AmpSecretsPath() (string, error) {
	dir, err := ampDataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "secrets.json"), nil
}

// ampSecretsKey is the secrets-file key for a backend URL.
func ampSecretsKey(ampURL string) string {
	return "apiKey@" + ampURL
}

// ampSettingsTarget returns the file an apply should merge into and whether it
// is a JSONC file tb cannot safely rewrite.
func ampSettingsTarget() (path string, jsonc bool, err error) {
	dir, err := ampConfigDir()
	if err != nil {
		return "", false, err
	}
	jsonPath := filepath.Join(dir, ampSettingsFileName)
	if _, statErr := os.Stat(jsonPath); statErr == nil {
		return jsonPath, false, nil
	}
	jsoncPath := filepath.Join(dir, ampSettingsJSONCName)
	if _, statErr := os.Stat(jsoncPath); statErr == nil {
		return jsoncPath, true, nil
	}
	return jsonPath, false, nil
}

// AmpSettings is what the user settings file currently holds that tb owns.
type AmpSettings struct {
	Exists bool
	URL    string
}

// ReadAmpSettings reads the user settings file. A missing, unparseable or
// JSONC-only file reads as not configured.
func ReadAmpSettings() (AmpSettings, error) {
	path, jsonc, err := ampSettingsTarget()
	if err != nil {
		return AmpSettings{}, err
	}
	if jsonc {
		return AmpSettings{}, nil
	}
	data, readErr := os.ReadFile(path)
	if readErr != nil {
		return AmpSettings{}, nil
	}
	doc := map[string]interface{}{}
	if err := json.Unmarshal(data, &doc); err != nil {
		return AmpSettings{}, nil
	}
	url, _ := doc[ampURLKey].(string)
	return AmpSettings{Exists: true, URL: strings.TrimSpace(url)}, nil
}

// readAmpSecretsDoc reads the secrets file, returning an empty map when it is
// missing or unparseable.
func readAmpSecretsDoc() (map[string]interface{}, error) {
	path, err := AmpSecretsPath()
	if err != nil {
		return nil, err
	}
	data, readErr := os.ReadFile(path)
	if readErr != nil {
		return map[string]interface{}{}, nil
	}
	doc := map[string]interface{}{}
	if err := json.Unmarshal(data, &doc); err != nil {
		return map[string]interface{}{}, nil
	}
	return doc, nil
}

// ReadAmpApiKey returns the Amp API key already on this machine: the entry
// `amp login` stored for https://ampcode.com. An empty string means Amp has
// not been logged in. Only that entry is read — other apiKey@<url> entries may
// be the copy Apply wrote for a gateway, and scanning for any sgamp_ value
// would make the result depend on map order and feed the copy back.
func ReadAmpApiKey() (string, error) {
	doc, err := readAmpSecretsDoc()
	if err != nil {
		return "", err
	}
	for _, key := range []string{ampSecretsKey(ampCanonicalURL + "/"), ampSecretsKey(ampCanonicalURL)} {
		if v, ok := doc[key].(string); ok && v != "" {
			return v, nil
		}
	}
	return "", nil
}

// AmpClientKey returns the credential Amp stores for the given backend URL.
func AmpClientKey(ampURL string) (string, error) {
	doc, err := readAmpSecretsDoc()
	if err != nil {
		return "", err
	}
	v, _ := doc[ampSecretsKey(ampURL)].(string)
	return v, nil
}

// mergeAmpSettings sets amp.url in doc, preserving every other key.
func mergeAmpSettings(doc map[string]interface{}, baseURL string) {
	doc[ampURLKey] = baseURL
}

// RenderAmpSettingsJSON returns the settings document an apply to a fresh
// file would write.
func RenderAmpSettingsJSON(baseURL string) ([]byte, error) {
	doc := map[string]interface{}{}
	mergeAmpSettings(doc, baseURL)
	return json.MarshalIndent(doc, "", "  ")
}

// RenderAmpSecretsJSON returns the secrets document an apply to a fresh file
// would write. apiKey is the Amp API key (never the Tingly Box model token).
func RenderAmpSecretsJSON(baseURL, apiKey string) ([]byte, error) {
	doc := map[string]interface{}{ampSecretsKey(baseURL): apiKey}
	return json.MarshalIndent(doc, "", "  ")
}

// applyAmpJSONFile merges one document into path and writes it back.
//
// MERGE semantics: merge mutates only the keys tb owns; everything else in the
// file survives. A previous file is backed up before a rewrite, a byte-identical
// file is not rewritten, and both the file and its backup end at filePerm.
func applyAmpJSONFile(path string, dirPerm, filePerm os.FileMode, merge func(map[string]interface{})) (*ApplyResult, error) {
	result := &ApplyResult{}
	if err := os.MkdirAll(filepath.Dir(path), dirPerm); err != nil {
		result.Message = fmt.Sprintf("Failed to create directory: %v", err)
		return result, nil
	}

	doc := map[string]interface{}{}
	existing, readErr := os.ReadFile(path)
	if readErr == nil {
		if err := json.Unmarshal(existing, &doc); err != nil {
			result.Message = fmt.Sprintf("Failed to parse existing %s: %v", filepath.Base(path), err)
			return result, nil
		}
	}
	created := os.IsNotExist(readErr)

	merge(doc)
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		result.Message = fmt.Sprintf("Failed to marshal %s: %v", filepath.Base(path), err)
		return result, nil
	}

	write := func() bool {
		if err := os.WriteFile(path, out, filePerm); err != nil {
			result.Message = fmt.Sprintf("Failed to write file: %v", err)
			return false
		}
		if err := os.Chmod(path, filePerm); err != nil {
			result.Message = fmt.Sprintf("Failed to set file mode: %v", err)
			return false
		}
		return true
	}

	if created {
		if !write() {
			return result, nil
		}
		result.Created, result.Success = true, true
		result.Message = fmt.Sprintf("Created %s", path)
		return result, nil
	}

	if bytes.Equal(existing, out) {
		if err := os.Chmod(path, filePerm); err != nil {
			result.Message = fmt.Sprintf("Failed to set file mode: %v", err)
			return result, nil
		}
		result.Success = true
		result.Message = fmt.Sprintf("Unchanged %s", path)
		return result, nil
	}

	backupPath, err := backupFile(path)
	if err != nil {
		result.Message = fmt.Sprintf("Failed to create backup: %v", err)
		return result, nil
	}
	result.BackupPath = backupPath
	if err := os.Chmod(backupPath, filePerm); err != nil {
		result.Message = fmt.Sprintf("Failed to set backup mode: %v", err)
		return result, nil
	}
	if !write() {
		return result, nil
	}
	result.Updated, result.Success = true, true
	result.Message = fmt.Sprintf("Updated %s (backup: %s)", path, backupPath)
	return result, nil
}

// ApplyAmpSettings merges amp.url into ~/.config/amp/settings.json.
func ApplyAmpSettings(baseURL string) (*ApplyResult, error) {
	path, jsonc, err := ampSettingsTarget()
	if err != nil {
		return nil, err
	}
	if jsonc {
		return &ApplyResult{
			Message: fmt.Sprintf("Amp reads %s; tb does not rewrite JSONC settings. Set %q to %q there manually.", path, ampURLKey, baseURL),
		}, nil
	}
	return applyAmpJSONFile(path, 0755, 0644, func(doc map[string]interface{}) {
		mergeAmpSettings(doc, baseURL)
	})
}

// ApplyAmpSecrets stores the Amp API key for the local backend URL, preserving
// other backends' entries. It refuses to write an empty key.
func ApplyAmpSecrets(baseURL, ampAPIKey string) (*ApplyResult, error) {
	if strings.TrimSpace(ampAPIKey) == "" {
		return &ApplyResult{Message: "No Amp API key found. Run `amp login` first."}, nil
	}
	path, err := AmpSecretsPath()
	if err != nil {
		return nil, err
	}
	return applyAmpJSONFile(path, 0700, 0600, func(doc map[string]interface{}) {
		doc[ampSecretsKey(baseURL)] = ampAPIKey
	})
}
