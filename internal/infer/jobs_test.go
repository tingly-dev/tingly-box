package infer

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	tinfer "github.com/tingly-dev/tingly-infer"
	"github.com/tingly-dev/tingly-infer/catalog"
	"github.com/tingly-dev/tingly-infer/setup"
)

const testSHA = "0000000000000000000000000000000000000000000000000000000000000000"

func testCatalog() *catalog.Catalog {
	file := func(path string, size int64) catalog.File {
		return catalog.File{Role: catalog.RoleWeights, Repo: "org/" + path, Revision: "0123456789abcdef0123456789abcdef01234567",
			Path: path + ".gguf", Size: size, SHA256: testSHA, Dest: "model.gguf"}
	}
	return &catalog.Catalog{Version: 1, Default: "tiny", Models: []catalog.Model{
		{Name: "tiny", Title: "Tiny", License: "MIT", Hardware: catalog.HardwareCPU, MinRAMGiB: 1, RecommendedRAMGiB: 2, Files: []catalog.File{file("tiny", 1000)}},
		{Name: "big", Title: "Big", License: "MIT", Hardware: catalog.HardwareCPU, MinRAMGiB: 30, RecommendedRAMGiB: 60, Files: []catalog.File{file("big", 5000)}},
		{Name: "mid", Title: "Mid", License: "MIT", Hardware: catalog.HardwareCPU, MinRAMGiB: 4, RecommendedRAMGiB: 8, Files: []catalog.File{file("mid", 3000)}},
		{Name: "voice", Title: "Voice", License: "MIT", Hardware: catalog.HardwareSpeech, MinRAMGiB: 1, RecommendedRAMGiB: 2, Files: []catalog.File{file("voice", 10)}},
	}}
}

// fakeInstaller runs setup's pure planning against a test catalog and
// scripts Ensure: it reports per-file progress, then either finishes, fails
// or blocks until canceled.
type fakeInstaller struct {
	host     setup.Host
	ensureFn func(ctx context.Context, plan *setup.ModelPlan, opts setup.Options) (*setup.Result, error)
	mu       sync.Mutex
	removed  []string
	// runtimes records each Runtime call's Offline flag.
	runtimes   []bool
	kinds      []setup.Runtime
	runtimeErr error
	// cat replaces testCatalog when set.
	cat *catalog.Catalog
}

func (f *fakeInstaller) Catalog() (*catalog.Catalog, error) {
	if f.cat != nil {
		return f.cat, nil
	}
	return testCatalog(), nil
}
func (f *fakeInstaller) Plan(ctx context.Context, cat *catalog.Catalog, name string, host setup.Host) (*setup.ModelPlan, error) {
	return setup.PlanFromCatalog(ctx, cat, name, host)
}
func (f *fakeInstaller) Ensure(ctx context.Context, plan *setup.ModelPlan, opts setup.Options) (*setup.Result, error) {
	if f.ensureFn != nil {
		return f.ensureFn(ctx, plan, opts)
	}
	// Runtime archive bytes are not model bytes.
	opts.Progress(setup.Event{Stage: setup.StageRuntime, Action: setup.ActionProgress, Name: "llama", Path: "llama.zip", Done: 7777, Total: 9999})
	for _, fp := range plan.Files {
		opts.Progress(setup.Event{Stage: setup.StageModel, Action: setup.ActionStart, Name: plan.Model.Name, Path: fp.Path, Total: fp.Size})
		opts.Progress(setup.Event{Stage: setup.StageModel, Action: setup.ActionProgress, Name: plan.Model.Name, Path: fp.Path, Done: fp.Size / 2, Total: fp.Size})
		opts.Progress(setup.Event{Stage: setup.StageModel, Action: setup.ActionFetched, Name: plan.Model.Name, Path: fp.Path, Done: fp.Size, Total: fp.Size})
	}
	return &setup.Result{Model: plan.Model}, nil
}
func (f *fakeInstaller) Doctor(context.Context, *setup.ModelPlan, setup.Options) (*setup.Report, error) {
	return &setup.Report{OK: true}, nil
}
func (f *fakeInstaller) Remove(_ context.Context, plan *setup.ModelPlan, _ setup.Options) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removed = append(f.removed, plan.Model.Name)
	return []string{"models/" + plan.Model.Name + "/model.gguf"}, nil
}
func (f *fakeInstaller) Host() setup.Host { return f.host }
func (f *fakeInstaller) Runtime(_ context.Context, kind setup.Runtime, _ setup.Host, opts setup.Options) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.runtimeErr != nil {
		return "", f.runtimeErr
	}
	f.runtimes = append(f.runtimes, opts.Offline)
	f.kinds = append(f.kinds, kind)
	return "/fake/lib/" + string(kind), nil
}

type memStore struct {
	mu    sync.Mutex
	saved []Config
}

func (m *memStore) SaveInfer(c Config) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.saved = append(m.saved, c.clone())
	return nil
}

func (m *memStore) last() Config {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.saved[len(m.saved)-1]
}

type memRoutes struct {
	mu       sync.Mutex
	byModel  map[string][]string
	removed  []string
	dropped  bool
	conflict bool
}

func (r *memRoutes) Scenarios(id string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string{}, r.byModel[id]...)
}
func (r *memRoutes) SetScenarios(id string, sc []string, opt RouteOptions) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.conflict && !opt.Fallback {
		return &APIError{Code: CodeConflict, Message: "taken"}
	}
	r.byModel[id] = sc
	return nil
}
func (r *memRoutes) Remove(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.byModel, id)
	r.removed = append(r.removed, id)
	return nil
}
func (r *memRoutes) DropProvider() error { r.dropped = true; return nil }

// okResolver pretends every catalog model is installed (no engine opens
// because the path does not exist; the model shows its load error instead).
type okResolver struct{}

func (okResolver) Resolve(_ context.Context, _ Config, dir string, mc ModelConfig) (tinfer.ModelConfig, error) {
	return tinfer.ModelConfig{}, errors.New("test: no engine")
}

func newTestService(t *testing.T, inst *fakeInstaller, enabled *bool) (*Service, *memStore, *memRoutes) {
	t.Helper()
	st := &memStore{}
	rt := &memRoutes{byModel: map[string][]string{}}
	opts := []Option{WithInstaller(inst), WithStore(st), WithRoutes(rt), WithResolver(okResolver{})}
	if enabled != nil {
		opts = append(opts, WithEnabled(func() bool { return *enabled }))
	}
	svc := NewService(Config{}, t.TempDir(), opts...)
	t.Cleanup(func() { _ = svc.Close() })
	return svc, st, rt
}

func waitJob(t *testing.T, svc *Service, id string) InferJob {
	t.Helper()
	replay, ch, stop, ok := svc.SubscribeJob(id, 0)
	require.True(t, ok)
	defer stop()
	_ = replay
	deadline := time.After(5 * time.Second)
	for {
		select {
		case _, open := <-ch:
			if !open {
				j, _ := svc.Job(id)
				return j
			}
		case <-deadline:
			t.Fatal("job did not finish")
		}
	}
}

func TestCatalogFitAndRecommendation(t *testing.T) {
	inst := &fakeInstaller{host: setup.Host{GOOS: "linux", GOARCH: "amd64", Profile: "cpu", TotalRAM: 16 << 30, AvailableRAM: 12 << 30, RAMKnown: true}}
	svc, _, _ := newTestService(t, inst, nil)
	list, err := svc.Catalog(context.Background())
	require.NoError(t, err)
	require.Len(t, list, 4)
	// The largest chat model that fits comfortably on 16 GB is "mid"; it sorts first.
	require.Equal(t, "mid", list[0].Name)
	require.True(t, list[0].Recommended)
	byName := map[string]CatalogEntry{}
	for _, e := range list {
		byName[e.Name] = e
	}
	require.Equal(t, "insufficient", byName["big"].RAM)
	require.Equal(t, "ok", byName["tiny"].RAM)
	require.Equal(t, int64(5000), byName["big"].TotalBytes)
}

func TestInstallAddsModelAndReportsProgress(t *testing.T) {
	inst := &fakeInstaller{host: setup.Host{GOOS: "linux", GOARCH: "amd64", Profile: "cpu"}}
	svc, st, _ := newTestService(t, inst, nil)
	job, err := svc.Install(context.Background(), "tiny", InstallRequest{ID: "chat"})
	require.NoError(t, err)
	require.Equal(t, int64(1000), job.BytesTotal)

	done := waitJob(t, svc, job.ID)
	require.Equal(t, JobSucceeded, done.State, "%+v", done.Error)
	require.Equal(t, int64(1000), done.BytesDone)

	// Replay from the start: running, progress, final.
	replay, _, stop, _ := svc.SubscribeJob(job.ID, 0)
	stop()
	require.NotEmpty(t, replay)
	last := replay[len(replay)-1]
	require.True(t, last.Final)
	require.Equal(t, JobSucceeded, last.State)
	for i := 1; i < len(replay); i++ {
		require.Greater(t, replay[i].Seq, replay[i-1].Seq)
	}

	cfg := st.last()
	require.Equal(t, []ModelConfig{{ID: "chat", Catalog: "tiny", KeepAlive: "5m"}}, cfg.Models)
	states := svc.States()
	require.Len(t, states, 1)
	require.Equal(t, "chat", states[0].ID)

	// Installing again is a repair: the config entry stays as it is.
	job2, err := svc.Install(context.Background(), "tiny", InstallRequest{ID: "chat"})
	require.NoError(t, err)
	require.Equal(t, JobSucceeded, waitJob(t, svc, job2.ID).State)
	require.Len(t, st.last().Models, 1)
}

func TestInstallJoinsRunningJobAndCancelPauses(t *testing.T) {
	started := make(chan struct{})
	inst := &fakeInstaller{host: setup.Host{GOOS: "linux", GOARCH: "amd64", Profile: "cpu"}}
	inst.ensureFn = func(ctx context.Context, plan *setup.ModelPlan, opts setup.Options) (*setup.Result, error) {
		close(started)
		<-ctx.Done()
		return nil, fmt.Errorf("download: %w", ctx.Err())
	}
	svc, st, _ := newTestService(t, inst, nil)
	a, err := svc.Install(context.Background(), "tiny", InstallRequest{})
	require.NoError(t, err)
	<-started
	b, err := svc.Install(context.Background(), "tiny", InstallRequest{})
	require.NoError(t, err)
	require.Equal(t, a.ID, b.ID, "a second install joins the running job")

	j, ok := svc.CancelJob(a.ID)
	require.True(t, ok)
	require.Equal(t, JobCanceled, j.State)
	require.Equal(t, CodeCanceled, j.Error.Code)
	require.Empty(t, st.saved, "a paused install changes no config")
}

func TestInstallErrorsAreClassified(t *testing.T) {
	inst := &fakeInstaller{host: setup.Host{GOOS: "linux", GOARCH: "amd64", Profile: "cpu"}}
	inst.ensureFn = func(context.Context, *setup.ModelPlan, setup.Options) (*setup.Result, error) {
		return nil, fmt.Errorf("fetch tiny.gguf: %w", setup.ErrDigestMismatch)
	}
	svc, _, _ := newTestService(t, inst, nil)
	job, err := svc.Install(context.Background(), "tiny", InstallRequest{})
	require.NoError(t, err)
	done := waitJob(t, svc, job.ID)
	require.Equal(t, JobFailed, done.State)
	require.Equal(t, CodeDigestMismatch, done.Error.Code)
	require.NotEmpty(t, done.Error.Hint)

	_, err = svc.Install(context.Background(), "nope", InstallRequest{})
	var e *APIError
	require.ErrorAs(t, err, &e)
	require.Equal(t, CodeNotFound, e.Code)
}

// A model whose required runtime has no build here is refused up front
// (darwin-amd64 has no whisper.cpp build).
func TestInstallRefusesUnsupportedRuntime(t *testing.T) {
	inst := &fakeInstaller{host: setup.Host{GOOS: "darwin", GOARCH: "amd64", Profile: "cpu"}}
	svc, _, _ := newTestService(t, inst, nil)
	_, err := svc.Install(context.Background(), "voice", InstallRequest{})
	var e *APIError
	require.ErrorAs(t, err, &e)
	require.Equal(t, CodeUnsupported, e.Code)
}

func TestDisabledServiceRefusesWork(t *testing.T) {
	off := false
	inst := &fakeInstaller{host: setup.Host{GOOS: "linux", GOARCH: "amd64", Profile: "cpu"}}
	svc, _, _ := newTestService(t, inst, &off)
	_, err := svc.Install(context.Background(), "tiny", InstallRequest{})
	require.ErrorIs(t, err, ErrDisabled)
	_, err = svc.Chat(context.Background(), "tiny", nil, tinfer.ChatOptions{}, nil)
	require.ErrorIs(t, err, ErrDisabled)
}

func TestRoutesAndUninstall(t *testing.T) {
	inst := &fakeInstaller{host: setup.Host{GOOS: "linux", GOARCH: "amd64", Profile: "cpu"}}
	svc, st, rt := newTestService(t, inst, nil)
	job, err := svc.Install(context.Background(), "tiny", InstallRequest{ID: "chat"})
	require.NoError(t, err)
	require.Equal(t, JobSucceeded, waitJob(t, svc, job.ID).State)

	got, err := svc.SetRoutes(context.Background(), "chat", []string{"openai", "anthropic"}, RouteOptions{})
	require.NoError(t, err)
	require.Equal(t, []string{"anthropic", "openai"}, got)
	require.Equal(t, []string{"anthropic", "openai"}, svc.Models(context.Background())[0].Scenarios)

	_, err = svc.SetRoutes(context.Background(), "ghost", []string{"openai"}, RouteOptions{})
	var e *APIError
	require.ErrorAs(t, err, &e)
	require.Equal(t, CodeNotFound, e.Code)

	rt.conflict = true
	_, err = svc.SetRoutes(context.Background(), "chat", []string{"claude_code"}, RouteOptions{})
	require.ErrorAs(t, err, &e)
	require.Equal(t, CodeConflict, e.Code)
	_, err = svc.SetRoutes(context.Background(), "chat", []string{"claude_code"}, RouteOptions{Fallback: true})
	require.NoError(t, err)

	removed, err := svc.Uninstall(context.Background(), "chat", false)
	require.NoError(t, err)
	require.Equal(t, []string{"models/tiny/model.gguf"}, removed)
	require.Equal(t, []string{"chat"}, rt.removed)
	require.True(t, rt.dropped, "the provider goes with the last model")
	require.Empty(t, st.last().Models)
	require.Equal(t, []string{"tiny"}, inst.removed)
}

func TestUpdateSettingsValidatesAndPersists(t *testing.T) {
	inst := &fakeInstaller{host: setup.Host{GOOS: "linux", GOARCH: "amd64", Profile: "cpu"}}
	svc, st, _ := newTestService(t, inst, nil)
	_, err := svc.UpdateSettings(context.Background(), InferSettings{Profile: "tpu"})
	var e *APIError
	require.ErrorAs(t, err, &e)
	require.Equal(t, CodeInvalid, e.Code)

	out, err := svc.UpdateSettings(context.Background(), InferSettings{Endpoint: "https://hf-mirror.com", Offline: true, Profile: "cuda", MaxLoaded: 2})
	require.NoError(t, err)
	require.Equal(t, "https://hf-mirror.com", out.Endpoint)
	require.Equal(t, "cuda", st.last().Profile)
	require.Equal(t, svc.Dir(), out.EffectiveDir)
	require.Equal(t, "cuda", svc.HostInfo().Profile)
}
