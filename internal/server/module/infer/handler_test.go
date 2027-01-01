package infer

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	tinfer "github.com/tingly-dev/tingly-infer"
	"github.com/tingly-dev/tingly-infer/catalog"
	"github.com/tingly-dev/tingly-infer/setup"

	infersvc "github.com/tingly-dev/tingly-box/internal/infer"
	"github.com/tingly-dev/tingly-box/internal/server/module"
	"github.com/tingly-dev/tingly-box/swagger"
)

type stubInstaller struct{}

func (stubInstaller) Catalog() (*catalog.Catalog, error) {
	return &catalog.Catalog{Version: 1, Default: "tiny", Models: []catalog.Model{{
		Name: "tiny", Title: "Tiny", License: "MIT", Hardware: catalog.HardwareCPU, MinRAMGiB: 1, RecommendedRAMGiB: 2,
		Files: []catalog.File{{Role: catalog.RoleWeights, Repo: "org/tiny", Revision: "0123456789abcdef0123456789abcdef01234567",
			Path: "tiny.gguf", Size: 42, SHA256: strings.Repeat("0", 64), Dest: "model.gguf"}},
	}}}, nil
}
func (stubInstaller) Plan(ctx context.Context, cat *catalog.Catalog, name string, host setup.Host) (*setup.ModelPlan, error) {
	return setup.PlanFromCatalog(ctx, cat, name, host)
}
func (stubInstaller) Ensure(_ context.Context, plan *setup.ModelPlan, opts setup.Options) (*setup.Result, error) {
	opts.Progress(setup.Event{Stage: setup.StageModel, Action: setup.ActionFetched, Path: "tiny.gguf", Done: 42, Total: 42})
	return &setup.Result{Model: plan.Model}, nil
}
func (stubInstaller) Doctor(context.Context, *setup.ModelPlan, setup.Options) (*setup.Report, error) {
	return &setup.Report{OK: true}, nil
}
func (stubInstaller) Remove(context.Context, *setup.ModelPlan, setup.Options) ([]string, error) {
	return nil, nil
}
func (stubInstaller) Runtime(context.Context, setup.Runtime, setup.Host, setup.Options) (string, error) {
	return "/stub/lib/llama", nil
}
func (stubInstaller) Host() setup.Host {
	return setup.Host{GOOS: "linux", GOARCH: "amd64", Profile: "cpu"}
}

type noResolve struct{}

func (noResolve) Resolve(context.Context, infersvc.Config, string, infersvc.ModelConfig) (tinfer.ModelConfig, error) {
	return tinfer.ModelConfig{}, context.Canceled
}

func newRouter(t *testing.T, enabled *bool) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	svc := infersvc.NewService(infersvc.Config{}, t.TempDir(),
		infersvc.WithInstaller(stubInstaller{}), infersvc.WithResolver(noResolve{}),
		infersvc.WithEnabled(func() bool { return *enabled }))
	t.Cleanup(func() { _ = svc.Close() })
	engine := gin.New()
	NewHandler(svc, func() bool { return *enabled }).RegisterRoutes(&module.Routes{Manager: swagger.NewRouteManager(engine)})
	return engine
}

func do(engine *gin.Engine, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)
	return w
}

func TestRoutesAreGatedBySwitch(t *testing.T) {
	off := false
	engine := newRouter(t, &off)
	for _, p := range []string{"/api/v1/infer/health", "/api/v1/infer/catalog", "/api/v1/infer/models", "/api/v1/infer/settings"} {
		w := do(engine, http.MethodGet, p, "")
		require.Equal(t, http.StatusForbidden, w.Code, p)
		var e ErrorResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &e))
		require.Equal(t, infersvc.CodeDisabled, e.Code)
	}
	require.Equal(t, http.StatusForbidden, do(engine, http.MethodPost, "/api/v1/infer/models/tiny/install", "").Code)
}

func TestInstallStreamsEventsUntilFinal(t *testing.T) {
	on := true
	engine := newRouter(t, &on)

	w := do(engine, http.MethodGet, "/api/v1/infer/catalog", "")
	require.Equal(t, http.StatusOK, w.Code)
	var cat CatalogResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &cat))
	require.Len(t, cat.Models, 1)
	require.True(t, cat.Models[0].Recommended)

	w = do(engine, http.MethodPost, "/api/v1/infer/models/tiny/install", "")
	require.Equal(t, http.StatusAccepted, w.Code, w.Body.String())
	var job infersvc.InferJob
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &job))

	srv := httptest.NewServer(engine)
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/api/v1/infer/jobs/" + job.ID + "/events")
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, "text/event-stream", resp.Header.Get("Content-Type"))
	var last infersvc.InferJobEvent
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		if data, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
			require.NoError(t, json.Unmarshal([]byte(data), &last))
		}
	}
	require.True(t, last.Final)
	require.Equal(t, infersvc.JobSucceeded, last.State)
	require.Equal(t, int64(42), last.BytesDone)

	w = do(engine, http.MethodGet, "/api/v1/infer/models", "")
	var models ModelsResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &models))
	require.Len(t, models.Models, 1)
	require.Equal(t, "tiny", models.Models[0].ID)
	require.Equal(t, []string{}, models.Models[0].Scenarios)
}

func TestErrorsMapToStatus(t *testing.T) {
	on := true
	engine := newRouter(t, &on)
	require.Equal(t, http.StatusNotFound, do(engine, http.MethodGet, "/api/v1/infer/jobs/nope", "").Code)
	require.Equal(t, http.StatusNotFound, do(engine, http.MethodGet, "/api/v1/infer/catalog/nope/plan", "").Code)
	require.Equal(t, http.StatusNotFound, do(engine, http.MethodDelete, "/api/v1/infer/models/nope", "").Code)
	require.Equal(t, http.StatusBadRequest, do(engine, http.MethodPut, "/api/v1/infer/settings", `{"profile":"tpu"}`).Code)
	require.Equal(t, http.StatusBadRequest, do(engine, http.MethodPut, "/api/v1/infer/models/x/routes", `not json`).Code)
}
