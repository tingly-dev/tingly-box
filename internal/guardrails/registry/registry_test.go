package registry

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	guardrailscore "github.com/tingly-dev/tingly-box/internal/guardrails/core"
)

func TestLoadIndexFetchesCachesAndRefreshes(t *testing.T) {
	var hits atomic.Int32
	version := "one"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		fmt.Fprintf(w, "policies:\n  - id: %s\n    path: policies/%s.yaml\n", version, version)
	}))
	defer srv.Close()
	cachePath := filepath.Join(t.TempDir(), "cache", "registry_index.json")
	ctx := context.Background()

	index, err := LoadIndex(ctx, cachePath, srv.URL+"/index.yaml", false)
	require.NoError(t, err)
	assert.Equal(t, []Entry{{ID: "one", Path: "policies/one.yaml"}}, index.Policies)
	data, err := os.ReadFile(cachePath)
	require.NoError(t, err)
	assert.JSONEq(t, `{"url":"`+srv.URL+`/index.yaml","policies":[{"id":"one","path":"policies/one.yaml"}]}`, string(data))

	version = "two"
	index, err = LoadIndex(ctx, cachePath, srv.URL+"/index.yaml", false)
	require.NoError(t, err)
	assert.Equal(t, "one", index.Policies[0].ID, "served from cache")
	assert.EqualValues(t, 1, hits.Load())

	index, err = LoadIndex(ctx, cachePath, srv.URL+"/index.yaml", true)
	require.NoError(t, err)
	assert.Equal(t, "two", index.Policies[0].ID)
	assert.EqualValues(t, 2, hits.Load())
}

func TestLoadIndexRetriesServerErrors(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			http.Error(w, "busy", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(`{"policies":[{"id":"a","path":"a.yaml"}]}`))
	}))
	defer srv.Close()
	index, err := LoadIndex(context.Background(), filepath.Join(t.TempDir(), "c.json"), srv.URL, true)
	require.NoError(t, err)
	assert.Equal(t, "a", index.Policies[0].ID)
	assert.EqualValues(t, 2, hits.Load())
}

func TestDownloadFragmentResolvesRelativePath(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/reg/policies/a.yaml" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte("policies:\n  - id: a\n    kind: content\n"))
	}))
	defer srv.Close()
	data, cfg, err := DownloadFragment(context.Background(), srv.URL+"/reg/index.yaml", Entry{ID: "a", Path: "policies/a.yaml"})
	require.NoError(t, err)
	assert.Contains(t, string(data), "id: a")
	require.Len(t, cfg.Policies, 1)
	assert.Equal(t, "a", cfg.Policies[0].ID)
}

func TestURLCandidatesAddJSDelivrMirrorForRawGitHub(t *testing.T) {
	assert.Equal(t, []string{
		"https://raw.githubusercontent.com/o/r/main/dir/index.yaml",
		"https://cdn.jsdelivr.net/gh/o/r@main/dir/index.yaml",
	}, urlCandidates("https://raw.githubusercontent.com/o/r/main/dir/index.yaml"))
	assert.Equal(t, []string{"http://raw.githubusercontent.com/o/r/main/x"}, urlCandidates("http://raw.githubusercontent.com/o/r/main/x"))
	assert.Equal(t, []string{"https://raw.githubusercontent.com/o/r/main"}, urlCandidates("https://raw.githubusercontent.com/o/r/main"))
	assert.Equal(t, []string{"https://example.com/index.yaml"}, urlCandidates("https://example.com/index.yaml"))
}

func TestFetchPlanFailsFastOnPrimaryWhenMirrorExists(t *testing.T) {
	attempts, base, step := fetchPlan(0, 2)
	assert.Equal(t, 1, attempts)
	assert.NotZero(t, base)
	assert.Zero(t, step)
	attempts, _, step = fetchPlan(1, 2)
	assert.Equal(t, 2, attempts)
	assert.NotZero(t, step)
	attempts, _, _ = fetchPlan(0, 1)
	assert.Equal(t, 2, attempts)
}

func TestShouldRetryAndFetchStatus(t *testing.T) {
	for _, code := range []int{408, 429, 502, 503, 504} {
		assert.True(t, shouldRetry(nil, code), code)
	}
	for _, code := range []int{400, 401, 403, 404, 500} {
		assert.False(t, shouldRetry(nil, code), code)
	}
	assert.False(t, shouldRetry(nil, 0))
	assert.False(t, shouldRetry(context.Canceled, 0))
	assert.True(t, shouldRetry(context.DeadlineExceeded, 0))
	assert.True(t, shouldRetry(errors.New("read: connection reset by peer"), 0))
	assert.False(t, shouldRetry(errors.New("no such host"), 0))

	assert.Equal(t, http.StatusGatewayTimeout, FetchStatus(fmt.Errorf("fetch: %w", context.DeadlineExceeded)))
	assert.Equal(t, http.StatusBadGateway, FetchStatus(errors.New("boom")))
	assert.Equal(t, http.StatusBadGateway, FetchStatus(nil))
}

func TestSelectPolicy(t *testing.T) {
	_, err := SelectPolicy(cfgWith("a", "b"), "c")
	assert.ErrorContains(t, err, `does not contain policy "c"`)
	_, err = SelectPolicy(cfgWith("a", "a"), "a")
	assert.ErrorContains(t, err, `duplicate policy id "a"`)
	got, err := SelectPolicy(cfgWith("a", "b"), "b")
	require.NoError(t, err)
	require.Len(t, got.Policies, 1)
	assert.Equal(t, "b", got.Policies[0].ID)
}

func cfgWith(ids ...string) guardrailscore.Config {
	var cfg guardrailscore.Config
	for _, id := range ids {
		cfg.Policies = append(cfg.Policies, guardrailscore.Policy{ID: id})
	}
	return cfg
}
