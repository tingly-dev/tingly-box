package infer

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	tinfer "github.com/tingly-dev/tingly-infer"
)

// isolateHF points every Hugging Face cache root at one empty temp dir.
func isolateHF(t *testing.T) string {
	t.Helper()
	hub := t.TempDir()
	t.Setenv("HF_HUB_CACHE", hub)
	t.Setenv("HF_HOME", "")
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	return hub
}

func touch(t *testing.T, path string) string {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte("GGUF"), 0o644))
	return path
}

// cachedRepo lays out models--org--repo with refs/main and one snapshot.
func cachedRepo(t *testing.T, hub, org, repo string, files ...string) string {
	t.Helper()
	base := filepath.Join(hub, "models--"+org+"--"+repo)
	snap := filepath.Join(base, "snapshots", "abc123")
	for _, f := range files {
		touch(t, filepath.Join(snap, f))
	}
	require.NoError(t, os.MkdirAll(filepath.Join(base, "refs"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(base, "refs", "main"), []byte("abc123\n"), 0o644))
	return snap
}

func TestLocateOrder(t *testing.T) {
	hub := isolateHF(t)
	svc, _, _ := newTestService(t, &fakeInstaller{}, nil)

	// a. A catalog name goes through the install dialog.
	got := svc.Locate("", "tiny")
	assert.True(t, got.Found)
	assert.Equal(t, SourceCatalog, got.Source)
	assert.False(t, got.Installed)

	// b. An absolute path, and a name under <dir>/models.
	abs := touch(t, filepath.Join(t.TempDir(), "My-Model.Q4.gguf"))
	got = svc.Locate("llama", abs)
	assert.True(t, got.Found, got.Error)
	assert.Equal(t, SourceFile, got.Source)
	assert.Equal(t, abs, got.Path)

	named := touch(t, filepath.Join(svc.Dir(), "models", "local-one", "w.gguf"))
	got = svc.Locate("", "local-one")
	assert.True(t, got.Found, got.Error)
	assert.Equal(t, named, got.Path)

	// c. org/repo in the HF cache: one model file, the projector found too,
	// later shards left out.
	snap := cachedRepo(t, hub, "Org", "Vis-GGUF", "vis-Q4_K_M.gguf", "mmproj-f16.gguf")
	got = svc.Locate("", "Org/Vis-GGUF")
	assert.True(t, got.Found, got.Error)
	assert.Equal(t, SourceHFCache, got.Source)
	assert.Equal(t, filepath.Join(snap, "vis-Q4_K_M.gguf"), got.Path)
	assert.Equal(t, filepath.Join(snap, "mmproj-f16.gguf"), got.MMProj)

	snap = cachedRepo(t, hub, "Org", "Split", "big-00001-of-00002.gguf", "big-00002-of-00002.gguf")
	got = svc.Locate("", "Org/Split")
	assert.True(t, got.Found, got.Error)
	assert.Equal(t, filepath.Join(snap, "big-00001-of-00002.gguf"), got.Path)
}

func TestLocateNeedsAPickWhenSeveralFiles(t *testing.T) {
	hub := isolateHF(t)
	svc, _, _ := newTestService(t, &fakeInstaller{}, nil)
	snap := cachedRepo(t, hub, "Org", "Multi", "m-Q4_K_M.gguf", "m-Q8_0.gguf")

	got := svc.Locate("", "Org/Multi")
	assert.False(t, got.Found)
	assert.Contains(t, got.Error, "m-Q4_K_M.gguf, m-Q8_0.gguf")

	got = svc.Locate("", "Org/Multi:q8_0")
	assert.True(t, got.Found, got.Error)
	assert.Equal(t, filepath.Join(snap, "m-Q8_0.gguf"), got.Path)

	got = svc.Locate("", "Org/Multi:Q2_K")
	assert.False(t, got.Found)
	assert.Contains(t, got.Error, `no GGUF matching "Q2_K"`)
}

func TestLocateMisses(t *testing.T) {
	isolateHF(t)
	svc, _, _ := newTestService(t, &fakeInstaller{}, nil)
	for _, name := range []string{"", "nothing-here", "Org/Absent", "../escape", "/no/such/file.gguf"} {
		got := svc.Locate("", name)
		assert.False(t, got.Found, name)
		assert.NotEmpty(t, got.Error, name)
		assert.NotEmpty(t, got.Hint, name)
	}
	txt := touch(t, filepath.Join(t.TempDir(), "notes.txt"))
	assert.Contains(t, svc.Locate("", txt).Error, "not a .gguf file")
	assert.False(t, svc.Locate("mlx", "Org/Anything").Found)
}

func TestChatAdoptsAFoundCustomModel(t *testing.T) {
	hub := isolateHF(t)
	inst := &fakeInstaller{}
	svc, st, _ := newTestService(t, inst, nil)
	snap := cachedRepo(t, hub, "Org", "Chat-GGUF", "chat-Q4_K_M.gguf")
	msgs := []tinfer.Message{{Role: "user", Content: "hi"}}

	// Not on this machine: 503-class "not found", nothing saved.
	_, err := svc.Chat(context.Background(), "Org/Nope", msgs, tinfer.ChatOptions{}, nil)
	assert.True(t, IsModelNotFound(err), err)
	// A catalog name still needs installing.
	_, err = svc.Chat(context.Background(), "tiny", msgs, tinfer.ChatOptions{}, nil)
	assert.ErrorIs(t, err, ErrNotInstalled)
	assert.Empty(t, st.saved)

	// Found: the runtime is ensured (online), the model is saved as a custom
	// entry and applied (the runtime verified offline). The fake file cannot
	// load, so the engine errors after registration.
	_, err = svc.Chat(context.Background(), "Org/Chat-GGUF", msgs, tinfer.ChatOptions{}, nil)
	require.Error(t, err)
	assert.False(t, IsModelNotFound(err))
	require.NotEmpty(t, st.saved)
	models := st.saved[len(st.saved)-1].Models
	require.Len(t, models, 1)
	assert.Equal(t, ModelConfig{ID: "Org/Chat-GGUF", Path: filepath.Join(snap, "chat-Q4_K_M.gguf"), Source: SourceHFCache, KeepAlive: "5m"}, models[0])
	assert.Equal(t, []bool{false, true}, inst.runtimes)

	loc := svc.Locate("", "Org/Chat-GGUF")
	assert.True(t, loc.Installed)
	assert.Equal(t, SourceHFCache, loc.Source)

	// Asking again does not register it twice.
	_, _ = svc.Chat(context.Background(), "Org/Chat-GGUF", msgs, tinfer.ChatOptions{}, nil)
	assert.Len(t, svc.Config().Models, 1)
}

func TestChatCustomModelRuntimeFailure(t *testing.T) {
	hub := isolateHF(t)
	inst := &fakeInstaller{runtimeErr: errors.New("boom")}
	svc, st, _ := newTestService(t, inst, nil)
	cachedRepo(t, hub, "Org", "R", "r.gguf")
	_, err := svc.Chat(context.Background(), "Org/R", nil, tinfer.ChatOptions{}, nil)
	require.Error(t, err)
	assert.Empty(t, st.saved)
}
