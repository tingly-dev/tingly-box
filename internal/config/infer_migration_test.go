package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The P1 branch stored local models under "local_inference"; load moves them
// into the v2 "infer" section and the next save writes only "infer".
func TestLoadMovesLocalInferenceIntoInfer(t *testing.T) {
	dir := t.TempDir()
	legacy := `{"local_inference":{"max_loaded":2,"models":[{"id":"qwen","path":"/m/q.gguf","context":2048}]}}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := NewConfig(WithConfigDir(dir))
	if err != nil {
		t.Fatalf("NewConfig: %v", err)
	}
	defer cfg.CloseStores()
	if got := cfg.Infer.Models; len(got) != 1 || got[0].ID != "qwen" || got[0].Path != "/m/q.gguf" || !got[0].Manual() {
		t.Fatalf("infer models = %+v", got)
	}
	if cfg.Infer.MaxLoaded != 2 || cfg.LegacyLocalInference != nil {
		t.Fatalf("max_loaded=%d legacy=%v", cfg.Infer.MaxLoaded, cfg.LegacyLocalInference)
	}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "local_inference") || !strings.Contains(string(data), `"infer"`) {
		t.Fatalf("saved config still has local_inference or lacks infer:\n%s", data)
	}
}

// An existing v2 section wins over a stale legacy copy.
func TestLoadKeepsInferOverLocalInference(t *testing.T) {
	dir := t.TempDir()
	both := `{"infer":{"models":[{"id":"new","catalog":"qwen2.5-0.5b"}]},"local_inference":{"models":[{"id":"old","path":"/m/old.gguf"}]}}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(both), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := NewConfig(WithConfigDir(dir))
	if err != nil {
		t.Fatalf("NewConfig: %v", err)
	}
	defer cfg.CloseStores()
	if got := cfg.Infer.Models; len(got) != 1 || got[0].ID != "new" || got[0].Catalog != "qwen2.5-0.5b" {
		t.Fatalf("infer models = %+v", got)
	}
}
