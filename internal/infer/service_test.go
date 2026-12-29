package infer

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	tinfer "github.com/tingly-dev/tingly-infer"
)

func TestValidate(t *testing.T) {
	cases := []struct {
		name string
		cfg  Config
		want string
	}{
		{"ok manual and catalog", Config{Models: []ModelConfig{{ID: "a", Path: "/a.gguf"}, {ID: "b", Catalog: "qwen2.5-0.5b"}}}, ""},
		{"missing id", Config{Models: []ModelConfig{{Path: "/a.gguf"}}}, "id is required"},
		{"duplicate id", Config{Models: []ModelConfig{{ID: "a", Path: "/a"}, {ID: "a", Path: "/b"}}}, "duplicate"},
		{"no source", Config{Models: []ModelConfig{{ID: "a"}}}, "exactly one of catalog and path"},
		{"both sources", Config{Models: []ModelConfig{{ID: "a", Path: "/a", Catalog: "x"}}}, "exactly one of catalog and path"},
		{"bad duration", Config{Models: []ModelConfig{{ID: "a", Path: "/a", KeepAlive: "soon"}}}, "keep_alive"},
		{"negative max_loaded", Config{MaxLoaded: -1}, "max_loaded"},
		{"llama and mlx backends", Config{Models: []ModelConfig{{ID: "a", Path: "/a", Backend: "llama"}, {ID: "b", Path: "/b", Backend: "mlx"}}}, ""},
		// tingly-infer v0.3.0 dropped the GoInfer engines.
		{"removed cpu backend", Config{Models: []ModelConfig{{ID: "a", Path: "/a", Backend: "cpu"}}}, "backend \"cpu\" is no longer supported"},
		{"removed cuda backend", Config{Models: []ModelConfig{{ID: "a", Path: "/a", Backend: "cuda"}}}, "no longer supported"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.cfg.Validate()
			if tc.want == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.want)
		})
	}
}

// TB options override what the source resolved; zero values keep it, so a
// catalog model keeps its runtime library and projector.
func TestApplyLayersOverResolvedConfig(t *testing.T) {
	base := tinfer.ModelConfig{ID: "ignored", Path: "/cache/model.gguf",
		Options: tinfer.CPUOptions{Library: "/lib/b13368", MMProj: "/cache/mmproj.gguf", Context: 4096}}
	mc := ModelConfig{ID: "chat", Catalog: "qwen2.5-0.5b", Context: 2048, KeepAlive: "5m", Preload: true, MaxOutputTokens: 256, Isolation: true}
	got, err := mc.apply(base)
	require.NoError(t, err)
	require.Equal(t, "chat", got.ID)
	require.Equal(t, "/cache/model.gguf", got.Path)
	require.Equal(t, "/lib/b13368", got.Options.Library)
	require.Equal(t, "/cache/mmproj.gguf", got.Options.MMProj)
	require.Equal(t, 2048, got.Options.Context)
	require.Equal(t, 5*time.Minute, got.KeepAlive)
	require.True(t, got.Preload)
	require.Equal(t, 256, got.Options.Policy.MaxOutputTokens)
	require.NotNil(t, got.Options.Isolation)

	manual, err := ModelConfig{ID: "m", Path: "/abs/m.gguf", Library: "/abs/lib"}.apply(tinfer.ModelConfig{})
	require.NoError(t, err)
	require.Equal(t, "/abs/m.gguf", manual.Path)
	require.Equal(t, "/abs/lib", manual.Options.Library)
}

type fakeResolver struct {
	calls []string
	dirs  []string
	err   error
}

func (f *fakeResolver) Resolve(_ context.Context, _ Config, dir string, mc ModelConfig) (tinfer.ModelConfig, error) {
	f.calls = append(f.calls, mc.Catalog)
	f.dirs = append(f.dirs, dir)
	return tinfer.ModelConfig{}, f.err
}

// A model that is not configured is "not installed" (the gateway answers 503
// with the hint to install it from Model Select).
func TestServiceChatUnknownModelIsNotInstalled(t *testing.T) {
	isolateHF(t)
	svc := NewService(Config{}, t.TempDir())
	require.NoError(t, svc.Start(context.Background()))
	require.Empty(t, svc.IDs())
	// A catalog name that is not installed yet.
	_, err := svc.Chat(context.Background(), "qwen2.5-0.5b", nil, tinfer.ChatOptions{}, nil)
	require.ErrorIs(t, err, ErrNotInstalled)
	// Any other name is looked up on this machine (locate.go) and not found.
	_, err = svc.Chat(context.Background(), "x", nil, tinfer.ChatOptions{}, nil)
	require.True(t, IsModelNotFound(err), err)
	require.NoError(t, svc.Close())
}

// A catalog model whose files are missing is reported and left out; nothing
// downloads and the service still starts.
func TestServiceReportsUnresolvedCatalogModel(t *testing.T) {
	res := &fakeResolver{err: errors.New("setup: offline: qwen2.5-0.5b not cached")}
	svc := NewService(Config{Models: []ModelConfig{{ID: "chat", Catalog: "qwen2.5-0.5b"}}}, "/tb/infer", WithResolver(res))
	require.NoError(t, svc.Start(context.Background()))
	require.Equal(t, []string{"qwen2.5-0.5b"}, res.calls)
	require.Equal(t, []string{"/tb/infer"}, res.dirs)
	require.Equal(t, []ModelState{{ID: "chat", Catalog: "qwen2.5-0.5b", Error: "setup: offline: qwen2.5-0.5b not cached"}}, svc.States())
	require.Empty(t, svc.IDs())
	_, err := svc.Chat(context.Background(), "chat", nil, tinfer.ChatOptions{}, nil)
	require.ErrorIs(t, err, ErrNotConfigured)
}

func TestServiceDirPrefersConfig(t *testing.T) {
	res := &fakeResolver{err: errors.New("missing")}
	svc := NewService(Config{Dir: "/custom", Models: []ModelConfig{{ID: "c", Catalog: "x"}}}, "/tb/infer", WithResolver(res))
	require.Equal(t, "/custom", svc.Dir())
	require.NoError(t, svc.Start(context.Background()))
	require.Equal(t, []string{"/custom"}, res.dirs)
}

// An invalid config is rejected before anything is resolved, and the error is
// what requests see while no engine is serving.
func TestServiceRejectsInvalidConfig(t *testing.T) {
	res := &fakeResolver{}
	svc := NewService(Config{Models: []ModelConfig{{ID: "a"}}}, t.TempDir(), WithResolver(res))
	err := svc.Start(context.Background())
	require.ErrorContains(t, err, "exactly one of catalog and path")
	require.Empty(t, res.calls)
	_, chatErr := svc.Chat(context.Background(), "a", nil, tinfer.ChatOptions{}, nil)
	require.ErrorContains(t, chatErr, "exactly one of catalog and path")
}
