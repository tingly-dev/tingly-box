package infer

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/ai"
	tinfer "github.com/tingly-dev/tingly-infer"
	"github.com/tingly-dev/tingly-infer/catalog"
	"github.com/tingly-dev/tingly-infer/setup"
)

var (
	macHost   = setup.Host{GOOS: "darwin", GOARCH: "arm64", Profile: "metal"}
	linuxHost = setup.Host{GOOS: "linux", GOARCH: "amd64", Profile: "cpu"}
)

// mlxCatalog is testCatalog plus one MLX directory entry.
func mlxCatalog() *catalog.Catalog {
	cat := testCatalog()
	cat.Models = append(cat.Models, catalog.Model{Name: "mlx-tiny", Title: "MLX Tiny", License: "MIT",
		Hardware: catalog.HardwareMLX, MinRAMGiB: 1, RecommendedRAMGiB: 2,
		Files: []catalog.File{{Role: catalog.RoleWeights, Repo: "mlx-community/tiny", Revision: "0123456789abcdef0123456789abcdef01234567",
			Path: "model.safetensors", Size: 100, SHA256: testSHA, Dest: "model.safetensors"}}})
	return cat
}

func mlxRepo(t *testing.T, hub, org, repo string, files ...string) string {
	t.Helper()
	if files == nil {
		files = []string{"config.json", "tokenizer.json", "tokenizer_config.json", "model.safetensors"}
	}
	return cachedRepo(t, hub, org, repo, files...)
}

func TestEngineModelsSplitsByHardware(t *testing.T) {
	cat := mlxCatalog()
	assert.Equal(t, []string{"tiny", "big", "mid"}, engineModels(cat, ai.InferEngineLlama))
	assert.Equal(t, []string{"mlx-tiny"}, engineModels(cat, ai.InferEngineMLX))
	assert.Empty(t, engineModels(cat, "other"))

	// The real catalog of the pinned infer has MLX entries now.
	models, err := EngineModels(ai.InferEngineMLX)
	require.NoError(t, err)
	assert.NotEmpty(t, models)
	for _, m := range models {
		assert.True(t, strings.HasPrefix(m, "mlx-"), m)
	}
	assert.True(t, EngineAvailable(ai.InferEngineMLX, macHost))
	assert.False(t, EngineAvailable(ai.InferEngineMLX, linuxHost))
}

func TestLocateMLX(t *testing.T) {
	hub := isolateHF(t)
	svc, _, _ := newTestService(t, &fakeInstaller{host: macHost, cat: mlxCatalog()}, nil)

	snap := mlxRepo(t, hub, "mlx-community", "Qwen3-0.6B-4bit")
	got := svc.Locate("mlx", "mlx-community/Qwen3-0.6B-4bit")
	assert.True(t, got.Found, got.Error)
	assert.Equal(t, SourceHFCache, got.Source)
	assert.Equal(t, snap, got.Path)

	// An absolute folder and a folder under <dir>/models.
	dir := filepath.Join(t.TempDir(), "my-mlx")
	for _, f := range []string{"config.json", "tokenizer.json", "model-00001-of-00002.safetensors"} {
		touch(t, filepath.Join(dir, f))
	}
	got = svc.Locate("mlx", dir)
	assert.True(t, got.Found, got.Error)
	assert.Equal(t, SourceFile, got.Source)
	for _, f := range []string{"config.json", "tokenizer.json", "model.safetensors"} {
		touch(t, filepath.Join(svc.Dir(), "models", "local-mlx", f))
	}
	assert.True(t, svc.Locate("mlx", "local-mlx").Found)

	// Catalog names keep to their engine.
	got = svc.Locate("mlx", "mlx-tiny")
	assert.Equal(t, SourceCatalog, got.Source)
	got = svc.Locate("mlx", "tiny")
	assert.False(t, got.Found)
	assert.Contains(t, got.Hint, "tingly-infer-llama")
	got = svc.Locate("llama", "mlx-tiny")
	assert.False(t, got.Found)
	assert.Contains(t, got.Hint, "tingly-infer-mlx")

	// A GGUF repo or an incomplete folder is not an MLX model; selectors are GGUF-only.
	cachedRepo(t, hub, "Org", "Gguf", "m.gguf")
	got = svc.Locate("mlx", "Org/Gguf")
	assert.False(t, got.Found)
	assert.Contains(t, got.Error, "missing config.json, tokenizer.json, model*.safetensors")
	assert.Contains(t, got.Hint, "MLX")
	got = svc.Locate("mlx", "mlx-community/Qwen3-0.6B-4bit:q4")
	assert.False(t, got.Found)
	assert.Contains(t, got.Error, "whole folder")
}

func TestLocateMLXOffApple(t *testing.T) {
	hub := isolateHF(t)
	svc, _, _ := newTestService(t, &fakeInstaller{host: linuxHost, cat: mlxCatalog()}, nil)
	mlxRepo(t, hub, "mlx-community", "Qwen3-0.6B-4bit")
	got := svc.Locate("mlx", "mlx-community/Qwen3-0.6B-4bit")
	assert.False(t, got.Found)
	assert.Contains(t, got.Error, "Apple silicon")
}

func TestChatAdoptsAnMLXCustomModel(t *testing.T) {
	hub := isolateHF(t)
	inst := &fakeInstaller{host: macHost, cat: mlxCatalog()}
	svc, st, _ := newTestService(t, inst, nil)
	snap := mlxRepo(t, hub, "mlx-community", "SmolLM2-135M-Instruct-8bit")
	ctx := WithEngine(context.Background(), ai.InferEngineMLX)

	// The engine cannot load the fake folder; registration happens first.
	_, err := svc.Chat(ctx, "mlx-community/SmolLM2-135M-Instruct-8bit", nil, tinfer.ChatOptions{}, nil)
	require.Error(t, err)
	assert.False(t, IsModelNotFound(err))
	require.NotEmpty(t, st.saved)
	models := st.saved[len(st.saved)-1].Models
	require.Len(t, models, 1)
	assert.Equal(t, ModelConfig{ID: "mlx-community/SmolLM2-135M-Instruct-8bit", Path: snap, Source: SourceHFCache,
		Backend: tinfer.BackendMLX, KeepAlive: "5m"}, models[0])
	// mlx-c installed (online) at adoption, then verified offline when applied.
	assert.Equal(t, []setup.Runtime{setup.RuntimeMLX, setup.RuntimeMLX}, inst.kinds)
	assert.Equal(t, []bool{false, true}, inst.runtimes)

	// Through the llama provider the same name is a GGUF lookup and fails.
	_, err = svc.Chat(context.Background(), "mlx-community/Other", nil, tinfer.ChatOptions{}, nil)
	assert.True(t, IsModelNotFound(err), err)
}

func TestCheckMLX(t *testing.T) {
	mlx := func(o tinfer.CPUOptions) tinfer.ModelConfig {
		o.Backend = tinfer.BackendMLX
		return tinfer.ModelConfig{ID: "m", Options: o}
	}
	assert.NoError(t, checkMLX(mlx(tinfer.CPUOptions{}), macHost))
	assert.NoError(t, checkMLX(mlx(tinfer.CPUOptions{Parallel: 1}), macHost))
	assert.NoError(t, checkMLX(tinfer.ModelConfig{Options: tinfer.CPUOptions{Parallel: 4, Sessions: 2}}, linuxHost), "llama is not checked")
	assert.ErrorContains(t, checkMLX(mlx(tinfer.CPUOptions{}), linuxHost), "Apple silicon")
	err := checkMLX(mlx(tinfer.CPUOptions{Parallel: 2, Sessions: 1, PrefixSlots: 1, Batch: true, MMProj: "p.gguf", Isolation: &tinfer.Isolation{}}), macHost)
	assert.ErrorContains(t, err, "parallel (use 1), sessions, prefix_slots, batching, mmproj, isolation")
}

// An MLX entry that cannot run here is reported on its own; it does not take
// the other models down with it.
func TestApplyReportsMLXOffApplePerModel(t *testing.T) {
	isolateHF(t)
	inst := &fakeInstaller{host: linuxHost}
	svc, _, _ := newTestService(t, inst, nil)
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "config.json"), []byte("{}"), 0o644))
	err := svc.Apply(context.Background(), Config{Models: []ModelConfig{
		{ID: "mlx-custom", Path: dir, Backend: tinfer.BackendMLX, Source: SourceFile},
	}})
	require.NoError(t, err)
	states := svc.States()
	require.Len(t, states, 1)
	assert.Contains(t, states[0].Error, "Apple silicon")
}
