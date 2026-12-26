// Package configsource reads and edits the on-disk guardrails config: the
// root guardrails.yaml and the fragment files it imports (custom, builtin and
// registry-installed policies). It also builds and swaps the runtime after an
// edit (Applier). The admin HTTP handlers in internal/server/module/guardrails
// use it; it has no HTTP types.
package configsource

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	guardrailsruntime "github.com/tingly-dev/tingly-box/internal/guardrails"
	guardrailscore "github.com/tingly-dev/tingly-box/internal/guardrails/core"
	guardrailsevaluate "github.com/tingly-dev/tingly-box/internal/guardrails/evaluate"
)

// Decode parses a whole guardrails config (YAML, else JSON) and resolves it
// the way the runtime does.
func Decode(data []byte) (guardrailscore.Config, error) {
	var cfg guardrailscore.Config
	if err := yaml.Unmarshal(data, &cfg); err == nil {
		return guardrailsevaluate.ResolveConfig(cfg)
	}
	if err := json.Unmarshal(data, &cfg); err == nil {
		return guardrailsevaluate.ResolveConfig(cfg)
	}
	return cfg, fmt.Errorf("invalid guardrails config: failed to decode yaml or json")
}

// validateInlineEditing is not called anywhere; it was carried over from the
// admin handler unchanged.
func validateInlineEditing(cfg guardrailscore.Config, resource string) error {
	if len(cfg.Imports) > 0 {
		return fmt.Errorf("%s editor APIs do not support guardrails configs with imports; edit guardrails.yaml directly", resource)
	}
	return nil
}

// DecodeFile parses one config file (YAML, else JSON) as written, without
// resolving it, so it can be edited and written back.
func DecodeFile(data []byte) (guardrailscore.Config, error) {
	var cfg guardrailscore.Config
	if err := yaml.Unmarshal(data, &cfg); err == nil {
		return cfg, nil
	}
	if err := json.Unmarshal(data, &cfg); err == nil {
		return cfg, nil
	}
	return cfg, fmt.Errorf("invalid guardrails config: failed to decode yaml or json")
}

// LoadFile reads and decodes one config file.
func LoadFile(path string) (guardrailscore.Config, error) {
	var cfg guardrailscore.Config
	data, err := os.ReadFile(path)
	if err != nil {
		return cfg, err
	}
	return DecodeFile(data)
}

// ResolveImportPath resolves an import entry relative to the root config's
// directory.
func ResolveImportPath(rootPath, importPath string) string {
	if filepath.IsAbs(importPath) {
		return importPath
	}
	return filepath.Join(filepath.Dir(rootPath), importPath)
}

// MergeImports appends the policies of every imported file, in import order,
// to the root config's own.
func MergeImports(rootCfg guardrailscore.Config, imported map[string]guardrailscore.Config, rootPath string) guardrailscore.Config {
	merged := rootCfg
	merged.Policies = append([]guardrailscore.Policy(nil), rootCfg.Policies...)
	for _, importPath := range rootCfg.Imports {
		resolved := ResolveImportPath(rootPath, importPath)
		child, ok := imported[resolved]
		if !ok {
			continue
		}
		merged.Policies = append(merged.Policies, child.Policies...)
	}
	return merged
}

// Load reads the root config at rootPath and each file it imports. It returns
// the root as written, the imported files keyed by resolved path, and the
// merged config as the runtime loads it.
func Load(rootPath string) (guardrailscore.Config, map[string]guardrailscore.Config, guardrailscore.Config, error) {
	var zero guardrailscore.Config

	rootCfg, err := LoadFile(rootPath)
	if err != nil {
		return zero, nil, zero, err
	}

	imported := make(map[string]guardrailscore.Config, len(rootCfg.Imports))
	for _, importPath := range rootCfg.Imports {
		if strings.TrimSpace(importPath) == "" {
			continue
		}
		resolved := ResolveImportPath(rootPath, importPath)
		childCfg, err := LoadFile(resolved)
		if err != nil {
			return zero, nil, zero, err
		}
		imported[resolved] = childCfg
	}

	merged, err := guardrailsruntime.LoadConfig(rootPath)
	if err != nil {
		return zero, nil, zero, err
	}
	return rootCfg, imported, merged, nil
}

// FindPolicySource returns the path of the file (root or import) that defines
// policyID.
func FindPolicySource(rootPath string, rootCfg guardrailscore.Config, imported map[string]guardrailscore.Config, policyID string) (string, error) {
	for _, policy := range rootCfg.Policies {
		if policy.ID == policyID {
			return rootPath, nil
		}
	}
	for _, importPath := range rootCfg.Imports {
		resolved := ResolveImportPath(rootPath, importPath)
		childCfg, ok := imported[resolved]
		if !ok {
			continue
		}
		for _, policy := range childCfg.Policies {
			if policy.ID == policyID {
				return resolved, nil
			}
		}
	}
	return "", fmt.Errorf("policy not found")
}

// BuiltinPolicyIDs returns the IDs of the embedded builtin policies.
func BuiltinPolicyIDs() (map[string]struct{}, error) {
	policies, err := guardrailsruntime.LoadBuiltinPolicies()
	if err != nil {
		return nil, err
	}
	out := make(map[string]struct{}, len(policies))
	for _, policy := range policies {
		out[policy.ID] = struct{}{}
	}
	return out, nil
}

// EnsureImport adds targetPath to the root config's imports, relative to the
// root, unless it is already imported. It reports whether it added it.
func EnsureImport(rootCfg *guardrailscore.Config, rootPath, targetPath string) bool {
	relPath, err := filepath.Rel(filepath.Dir(rootPath), targetPath)
	if err != nil {
		relPath = targetPath
	}
	relPath = filepath.ToSlash(relPath)
	for _, importPath := range rootCfg.Imports {
		if ResolveImportPath(rootPath, importPath) == targetPath {
			return false
		}
	}
	rootCfg.Imports = append(rootCfg.Imports, relPath)
	return true
}
