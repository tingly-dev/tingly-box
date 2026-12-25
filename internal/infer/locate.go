package infer

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/tingly-dev/tingly-box/ai"
	"github.com/tingly-dev/tingly-infer/hfcache"
	"github.com/tingly-dev/tingly-infer/setup"
)

// Custom models (.design/infer-extension.md §0.6): a name typed on a builtin
// Infer provider's "Custom Model" card is looked up on this machine only and
// served when it is found. Nothing is downloaded for it (the pinned llama.cpp
// runtime aside), because only catalog models have pinned digests.

// Where a located model comes from.
const (
	SourceCatalog = "catalog"  // a catalog name: installed through the install dialog
	SourceFile    = "file"     // an absolute .gguf path or a folder, or a name under <dir>/models
	SourceHFCache = "hf_cache" // org/repo[:file or quant] already in the Hugging Face cache
)

// CodeModelNotFound: a custom model name that matches nothing on this machine.
const CodeModelNotFound = "model_not_found"

// LocateResult says whether a model name can be served on this machine.
type LocateResult struct {
	Model  string `json:"model"`
	Found  bool   `json:"found"`
	Source string `json:"source,omitempty"`
	// Path is the weights file a custom model loads (empty for catalog names).
	Path   string `json:"path,omitempty"`
	MMProj string `json:"mmproj,omitempty"`
	// Installed: a catalog model that is installed, or a custom model already
	// registered with the engine.
	Installed bool   `json:"installed"`
	Error     string `json:"error,omitempty"`
	Hint      string `json:"hint,omitempty"`
}

var (
	hfRepoName = regexp.MustCompile(`^[A-Za-z0-9][\w.-]*/[\w.-]+$`)
	shardName  = regexp.MustCompile(`(?i)-(\d{5})-of-\d{5}\.gguf$`)
)

const customHint = "Use an absolute .gguf path, a name under the Infer models folder, or org/repo[:file or quant] already in the Hugging Face cache."

// Locate looks a model name up for engine (empty means llama), in this order:
// a catalog name, an already registered model, a file or folder, then the
// Hugging Face cache. It never touches the network.
func (s *Service) Locate(engine, name string) LocateResult {
	out := LocateResult{Model: name}
	name = strings.TrimSpace(name)
	if engine != "" && engine != ai.InferEngineLlama {
		out.Error, out.Hint = "custom models are not supported for "+engine+" yet", "Use tingly-infer-llama with a GGUF model."
		return out
	}
	if name == "" {
		out.Error, out.Hint = "empty model name", customHint
		return out
	}
	cfg := s.Config()
	if cat, err := s.installer.Catalog(); err == nil {
		if _, ok := cat.Get(name); ok {
			out.Found, out.Source = true, SourceCatalog
			for _, mc := range cfg.Models {
				if mc.Catalog == name {
					out.Installed = true
				}
			}
			return out
		}
	}
	for _, mc := range cfg.Models {
		if mc.ID == name {
			out.Found, out.Installed, out.Path, out.MMProj = true, true, mc.Path, mc.MMProj
			out.Source = mc.Source
			if out.Source == "" {
				out.Source = SourceFile
			}
			return out
		}
	}
	path, mmproj, source, err := s.find(cfg, name)
	if err != nil {
		out.Error, out.Hint = err.Error(), customHint
		return out
	}
	out.Found, out.Source, out.Path, out.MMProj = true, source, path, mmproj
	return out
}

func (s *Service) find(cfg Config, name string) (path, mmproj, source string, err error) {
	// An explicit path: a .gguf file or a folder holding one.
	if p, ok := expandPath(name); ok {
		path, mmproj, err = ggufIn(p, "")
		return path, mmproj, SourceFile, err
	}
	// A bare name under <dir>/models (catalog installs live there too, but a
	// catalog name was matched before).
	if !strings.ContainsAny(name, `/\:`) && name != "." && name != ".." {
		models := filepath.Join(s.dirFor(cfg), "models")
		for _, p := range []string{filepath.Join(models, name+".gguf"), filepath.Join(models, name)} {
			if _, statErr := os.Stat(p); statErr == nil {
				path, mmproj, err = ggufIn(p, "")
				return path, mmproj, SourceFile, err
			}
		}
		return "", "", "", fmt.Errorf("no local model named %q", name)
	}
	// org/repo[:selector] in a Hugging Face cache.
	repo, sel, _ := strings.Cut(name, ":")
	if !hfRepoName.MatchString(repo) {
		return "", "", "", fmt.Errorf("no local model named %q", name)
	}
	org, rest, _ := strings.Cut(repo, "/")
	for _, root := range hfcache.DefaultCacheDirs() {
		snap := snapshotDir(filepath.Join(root, "models--"+org+"--"+rest))
		if snap == "" {
			continue
		}
		path, mmproj, err = ggufIn(snap, sel)
		return path, mmproj, SourceHFCache, err
	}
	return "", "", "", fmt.Errorf("%s is not in the Hugging Face cache", repo)
}

// expandPath reports whether name is a filesystem path (absolute or ~/...).
func expandPath(name string) (string, bool) {
	if strings.HasPrefix(name, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", false
		}
		return filepath.Join(home, name[2:]), true
	}
	if filepath.IsAbs(name) {
		return filepath.Clean(name), true
	}
	return "", false
}

// snapshotDir is the snapshot refs/main points at, else the newest one.
func snapshotDir(repoDir string) string {
	if b, err := os.ReadFile(filepath.Join(repoDir, "refs", "main")); err == nil {
		if d := filepath.Join(repoDir, "snapshots", strings.TrimSpace(string(b))); isDir(d) {
			return d
		}
	}
	entries, err := os.ReadDir(filepath.Join(repoDir, "snapshots"))
	if err != nil {
		return ""
	}
	best, bestTime := "", int64(0)
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !e.IsDir() {
			continue
		}
		if t := info.ModTime().UnixNano(); best == "" || t > bestTime {
			best, bestTime = filepath.Join(repoDir, "snapshots", e.Name()), t
		}
	}
	return best
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// ggufIn picks the weights file at p: p itself when it is a .gguf file, or
// the one GGUF model in the folder (projectors and later shards left out).
// sel narrows a folder with several: an exact file name or a part of it
// such as a quant (Q4_K_M), case-insensitive.
func ggufIn(p, sel string) (path, mmproj string, err error) {
	st, err := os.Stat(p)
	if err != nil {
		return "", "", fmt.Errorf("%s does not exist", p)
	}
	if !st.IsDir() {
		if !strings.EqualFold(filepath.Ext(p), ".gguf") {
			return "", "", fmt.Errorf("%s is not a .gguf file", p)
		}
		return p, "", nil
	}
	var models, projectors []string
	walkErr := filepath.WalkDir(p, func(f string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.EqualFold(filepath.Ext(f), ".gguf") {
			return nil
		}
		base := strings.ToLower(filepath.Base(f))
		switch {
		case strings.Contains(base, "mmproj"):
			projectors = append(projectors, f)
		case shardName.MatchString(base) && !strings.Contains(base, "-00001-of-"):
		default:
			models = append(models, f)
		}
		return nil
	})
	if walkErr != nil {
		return "", "", walkErr
	}
	sort.Strings(models)
	if sel != "" {
		var hit []string
		for _, f := range models {
			base := filepath.Base(f)
			if base == sel {
				hit = []string{f}
				break
			}
			if strings.Contains(strings.ToLower(base), strings.ToLower(sel)) {
				hit = append(hit, f)
			}
		}
		if len(hit) == 0 {
			return "", "", fmt.Errorf("no GGUF matching %q in %s (has %s)", sel, p, names(models))
		}
		models = hit
	}
	switch len(models) {
	case 0:
		return "", "", fmt.Errorf("no GGUF model file in %s", p)
	case 1:
	default:
		return "", "", fmt.Errorf("several GGUF files in %s (%s); add :<file or quant> to pick one", p, names(models))
	}
	if len(projectors) == 1 {
		mmproj = projectors[0]
	}
	return models[0], mmproj, nil
}

func names(files []string) string {
	out := make([]string, 0, len(files))
	for i, f := range files {
		if i == 6 {
			out = append(out, "…")
			break
		}
		out = append(out, filepath.Base(f))
	}
	if len(out) == 0 {
		return "none"
	}
	return strings.Join(out, ", ")
}

var errAlreadyConfigured = errors.New("already configured")

// adopt registers a found custom model with the engine (persisted in
// config.json like an install), after making sure the pinned llama.cpp
// runtime is present.
func (s *Service) adopt(ctx context.Context, name string) error {
	loc := s.Locate(ai.InferEngineLlama, name)
	switch {
	case loc.Found && loc.Source == SourceCatalog:
		return ErrNotInstalled
	case loc.Installed:
		return nil
	case !loc.Found:
		return &APIError{Code: CodeModelNotFound, Message: loc.Error, Hint: loc.Hint}
	}
	if _, err := s.installer.Runtime(ctx, setup.RuntimeLlama, s.host(), s.setupOptions(s.Config())); err != nil {
		return classify(err)
	}
	err := s.mutate(ctx, func(c *Config) error {
		for _, mc := range c.Models {
			if mc.ID == name {
				return errAlreadyConfigured
			}
		}
		c.Models = append(c.Models, ModelConfig{ID: name, Path: loc.Path, MMProj: loc.MMProj, Source: loc.Source, KeepAlive: "5m"})
		return nil
	})
	if errors.Is(err, errAlreadyConfigured) {
		return nil
	}
	return err
}

// IsModelNotFound reports a custom model name that matched nothing here.
func IsModelNotFound(err error) bool {
	var e *APIError
	return errors.As(err, &e) && e.Code == CodeModelNotFound
}
