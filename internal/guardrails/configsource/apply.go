package configsource

import (
	"os"
	"path/filepath"

	"github.com/tingly-dev/tingly-box/internal/config"
	guardrailsruntime "github.com/tingly-dev/tingly-box/internal/guardrails"
	guardrailscore "github.com/tingly-dev/tingly-box/internal/guardrails/core"
	guardrailsevaluate "github.com/tingly-dev/tingly-box/internal/guardrails/evaluate"
)

// RuntimeSetter swaps the live guardrails runtime; context names the change
// for logs.
type RuntimeSetter interface {
	SetGuardrailsRuntime(runtime *guardrailsruntime.Guardrails, context string)
}

// FileWrite is one config file to write: the root config or a fragment.
type FileWrite struct {
	Path string
	Data []byte
}

// Applier makes a config change take effect. Each method builds the
// replacement policy engine first, so an invalid change fails before anything
// is written and disk and memory never disagree; then it writes the files and
// swaps the runtime.
type Applier struct {
	runtime RuntimeSetter
}

// NewApplier returns an Applier that swaps runtimes through rt.
func NewApplier(rt RuntimeSetter) *Applier {
	return &Applier{runtime: rt}
}

// Rebuild swaps in a runtime built from cfg without writing anything.
func (a *Applier) Rebuild(cfg guardrailscore.Config, context string) error {
	policy, err := guardrailsevaluate.BuildPolicyEngine(cfg, guardrailsevaluate.Dependencies{})
	if err != nil {
		return err
	}
	a.runtime.SetGuardrailsRuntime(&guardrailsruntime.Guardrails{Policy: policy}, context)
	return nil
}

// WriteConfig replaces the root config at path with data (cfg is data
// decoded). When cfg has imports, they are resolved relative to path.
func (a *Applier) WriteConfig(path string, cfg guardrailscore.Config, data []byte, context string) error {
	policy, err := buildPolicyEngineForConfigData(path, cfg, data)
	if err != nil {
		return err
	}
	if err := config.WriteFileAtomic(path, data); err != nil {
		return err
	}
	a.runtime.SetGuardrailsRuntime(&guardrailsruntime.Guardrails{Policy: policy}, context)
	return nil
}

// WriteFiles writes edited config files; mergedCfg is the whole config
// (root plus imports) after the edit.
func (a *Applier) WriteFiles(mergedCfg guardrailscore.Config, writes []FileWrite, context string) error {
	policy, err := guardrailsevaluate.BuildPolicyEngine(mergedCfg, guardrailsevaluate.Dependencies{})
	if err != nil {
		return err
	}
	for _, write := range writes {
		if err := config.WriteFileAtomic(write.Path, write.Data); err != nil {
			return err
		}
	}
	a.runtime.SetGuardrailsRuntime(&guardrailsruntime.Guardrails{Policy: policy}, context)
	return nil
}

// buildPolicyEngineForConfigData builds the engine for a root config that is
// not on disk yet. With imports, it writes data to a temp file next to path so
// the imports resolve as they will once written.
func buildPolicyEngineForConfigData(path string, cfg guardrailscore.Config, data []byte) (*guardrailsevaluate.PolicyEngine, error) {
	if len(cfg.Imports) == 0 {
		return guardrailsevaluate.BuildPolicyEngine(cfg, guardrailsevaluate.Dependencies{})
	}

	dir := filepath.Dir(path)
	pattern := "guardrails-config-*" + filepath.Ext(path)
	tmp, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return nil, err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return nil, err
	}
	if err := tmp.Close(); err != nil {
		return nil, err
	}

	resolvedCfg, err := guardrailsruntime.LoadConfig(tmpPath)
	if err != nil {
		return nil, err
	}
	return guardrailsevaluate.BuildPolicyEngine(resolvedCfg, guardrailsevaluate.Dependencies{})
}
