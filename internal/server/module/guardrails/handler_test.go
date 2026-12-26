package guardrails

// Characterisation tests for the guardrails admin API. They drive every route
// through gin exactly as the server mounts it and record, per request, the
// status, the response body, which runtime swaps happened and which files under
// the guardrails directory changed. The transcript is compared with
// testdata/admin_api.golden, so any change in observable behaviour shows up as
// a diff. Regenerate with: go test ./internal/server/module/guardrails -update

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/internal/config"
	guardrailsruntime "github.com/tingly-dev/tingly-box/internal/guardrails"
	guardrailsutils "github.com/tingly-dev/tingly-box/internal/guardrails/utils"
	"github.com/tingly-dev/tingly-box/internal/server/module"
	"github.com/tingly-dev/tingly-box/swagger"
)

var updateGolden = flag.Bool("update", false, "rewrite testdata/admin_api.golden")

type fakeRuntime struct {
	mu       sync.Mutex
	current  *guardrailsruntime.Guardrails
	contexts []string
}

func (r *fakeRuntime) CurrentGuardrailsRuntime() *guardrailsruntime.Guardrails {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.current
}

func (r *fakeRuntime) SetGuardrailsRuntime(rt *guardrailsruntime.Guardrails, context string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.current = rt
	r.contexts = append(r.contexts, context)
}

func (r *fakeRuntime) GetGuardrailsSupportedScenarios() []string {
	return []string{"anthropic", "openai"}
}

func (r *fakeRuntime) takeContexts() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.contexts
	r.contexts = nil
	return out
}

type adminFixture struct {
	t        *testing.T
	dir      string
	registry string
	engine   *gin.Engine
	runtime  *fakeRuntime
	files    map[string]string
	out      bytes.Buffer
}

func newAdminFixture(t *testing.T, cfg *config.Config, dir string) *adminFixture {
	t.Helper()
	gin.SetMode(gin.TestMode)
	rt := &fakeRuntime{}
	h := NewHandler(Deps{Config: cfg, Runtime: rt, GuardrailsConfigMu: &sync.Mutex{}})
	engine := gin.New()
	manager := swagger.NewRouteManager(engine)
	v1 := manager.NewGroup("api", "v1", "")
	h.RegisterRoutes(&module.Routes{V1: v1})
	f := &adminFixture{t: t, dir: dir, engine: engine, runtime: rt, files: map[string]string{}}
	if dir != "" {
		f.files = f.snapshot()
	}
	return f
}

// registryServer serves policy fragments the way the remote registry does.
func registryServer(t *testing.T) *httptest.Server {
	t.Helper()
	fragments := map[string]string{
		"/policies/remote-one.yaml":  "policies:\n  - id: remote-one\n    name: Remote one\n    groups: [default]\n    kind: content\n    verdict: block\n    match:\n      patterns: [\"secret-token\"]\n",
		"/policies/multi.yaml":       "policies:\n  - id: multi-a\n    kind: content\n    match:\n      patterns: [\"a\"]\n  - id: multi-b\n    kind: content\n    verdict: review\n    match:\n      patterns: [\"b\"]\n",
		"/policies/mismatch.yaml":    "policies:\n  - id: something-else\n    kind: content\n    match:\n      patterns: [\"x\"]\n",
		"/policies/with-groups.yaml": "groups:\n  - id: g\npolicies:\n  - id: with-groups\n    kind: content\n    match:\n      patterns: [\"x\"]\n",
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := fragments[r.URL.Path]
		if !ok {
			http.Error(w, "no such fragment", http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// seedRegistryCache writes the registry index cache so the handler never
// reaches the real GitHub registry. Entry paths are absolute URLs on the test
// server; they resolve against the registry URL unchanged.
func (f *adminFixture) seedRegistryCache(base string) {
	f.t.Helper()
	f.registry = base
	entry := func(id, path string) map[string]string {
		return map[string]string{"id": id, "name": "Name " + id, "reason": "Reason " + id, "path": base + path}
	}
	cache := map[string]any{
		"url": "https://registry.invalid/index.yaml",
		"policies": []map[string]string{
			entry("remote-one", "/policies/remote-one.yaml"),
			entry("multi-b", "/policies/multi.yaml"),
			entry("mismatch", "/policies/mismatch.yaml"),
			entry("with-groups", "/policies/with-groups.yaml"),
			entry("broken", "/policies/missing.yaml"),
			{"id": "no-path", "path": ""},
		},
	}
	data, err := json.Marshal(cache)
	require.NoError(f.t, err)
	require.NoError(f.t, config.WriteFileAtomic(config.RegistryCachePath(f.dir), data))
	f.files = f.snapshot()
}

func (f *adminFixture) snapshot() map[string]string {
	f.t.Helper()
	out := map[string]string{}
	root := config.Dir(f.dir)
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		data, err := os.ReadFile(path)
		require.NoError(f.t, err)
		rel, _ := filepath.Rel(root, path)
		out[filepath.ToSlash(rel)] = string(data)
		return nil
	})
	return out
}

func (f *adminFixture) normalize(s string) string {
	if f.registry != "" {
		s = strings.ReplaceAll(s, f.registry, "$REGISTRY")
	}
	if f.dir != "" {
		s = strings.ReplaceAll(s, f.dir, "$CONFIG_DIR")
	}
	return s
}

type step struct {
	name     string
	method   string
	path     string
	body     any
	skipBody bool
}

func (f *adminFixture) run(s step) *httptest.ResponseRecorder {
	f.t.Helper()
	var reqBody string
	switch b := s.body.(type) {
	case nil:
	case string:
		reqBody = b
	default:
		data, err := json.Marshal(b)
		require.NoError(f.t, err)
		reqBody = string(data)
	}
	req := httptest.NewRequest(s.method, s.path, strings.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	f.engine.ServeHTTP(w, req)

	fmt.Fprintf(&f.out, "### %s\n%s %s\n", s.name, s.method, s.path)
	if reqBody != "" {
		fmt.Fprintf(&f.out, "request: %s\n", reqBody)
	}
	fmt.Fprintf(&f.out, "status: %d\n", w.Code)
	if s.skipBody {
		f.out.WriteString("body: (not recorded)\n")
	} else {
		var pretty bytes.Buffer
		if err := json.Indent(&pretty, w.Body.Bytes(), "", "  "); err != nil {
			pretty.Reset()
			pretty.Write(w.Body.Bytes())
		}
		fmt.Fprintf(&f.out, "body: %s\n", f.normalize(pretty.String()))
	}
	if ctxs := f.runtime.takeContexts(); len(ctxs) > 0 {
		fmt.Fprintf(&f.out, "runtime swaps: %s\n", strings.Join(ctxs, ", "))
	}
	if f.dir != "" {
		next := f.snapshot()
		keys := make([]string, 0, len(next)+len(f.files))
		seen := map[string]bool{}
		for k := range next {
			keys, seen[k] = append(keys, k), true
		}
		for k := range f.files {
			if !seen[k] {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		for _, k := range keys {
			before, had := f.files[k]
			after, has := next[k]
			switch {
			case !has:
				fmt.Fprintf(&f.out, "file deleted: %s\n", k)
			case !had:
				fmt.Fprintf(&f.out, "file created: %s\n%s", k, indent(f.normalize(after)))
			case before != after:
				fmt.Fprintf(&f.out, "file changed: %s\n%s", k, indent(f.normalize(after)))
			}
		}
		f.files = next
	}
	f.out.WriteString("\n")
	return w
}

func indent(s string) string {
	if s == "" {
		return "    (empty)\n"
	}
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	return "    " + strings.Join(lines, "\n    ") + "\n"
}

func (f *adminFixture) compareGolden(name string) {
	f.t.Helper()
	path := filepath.Join("testdata", name)
	got := f.out.String()
	if *updateGolden {
		require.NoError(f.t, os.MkdirAll("testdata", 0o755))
		require.NoError(f.t, os.WriteFile(path, []byte(got), 0o644))
		return
	}
	want, err := os.ReadFile(path)
	require.NoError(f.t, err, "golden file missing; run with -update")
	assert.Equal(f.t, string(want), got)
}

func isolatedConfig(t *testing.T) (*config.Config, string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	return &config.Config{ConfigDir: dir}, dir
}

func TestAdminAPI_Characterisation(t *testing.T) {
	cfg, dir := isolatedConfig(t)
	f := newAdminFixture(t, cfg, dir)
	srv := registryServer(t)

	policy := func(extra map[string]any) map[string]any {
		p := map[string]any{"kind": "content", "verdict": "block", "match": map[string]any{"patterns": []string{"danger"}}}
		for k, v := range extra {
			p[k] = v
		}
		return p
	}

	steps := []step{
		{name: "config before any file", method: "GET", path: "/api/v1/guardrails/config"},
		{name: "reload without a config", method: "POST", path: "/api/v1/guardrails/reload"},
		{name: "export without a config", method: "POST", path: "/api/v1/guardrails/fragment/export", body: map[string]any{"paths": []string{"x"}}},
		{name: "history with no runtime", method: "GET", path: "/api/v1/guardrails/history"},
		{name: "clear history with no runtime", method: "DELETE", path: "/api/v1/guardrails/history"},

		{name: "create policy on empty dir", method: "POST", path: "/api/v1/guardrails/policy",
			body: policy(map[string]any{"id": "custom-a", "name": "Custom A", "enabled": true, "scope": map[string]any{"scenarios": []string{"anthropic", "bogus"}}})},
		{name: "create duplicate policy", method: "POST", path: "/api/v1/guardrails/policy", body: policy(map[string]any{"id": "custom-a"})},
		{name: "create policy with unknown group", method: "POST", path: "/api/v1/guardrails/policy", body: policy(map[string]any{"id": "custom-b", "groups": []string{"nope"}})},
		{name: "create policy missing kind", method: "POST", path: "/api/v1/guardrails/policy", body: map[string]any{"id": "custom-c"}},
		{name: "create policy with blank id", method: "POST", path: "/api/v1/guardrails/policy", body: policy(map[string]any{"id": "  "})},
		{name: "create policy with builtin id", method: "POST", path: "/api/v1/guardrails/policy", body: policy(map[string]any{"id": "block-destructive-rm"})},
		{name: "create invalid policy", method: "POST", path: "/api/v1/guardrails/policy", body: map[string]any{"id": "bad-kind", "kind": "nonsense"}},

		{name: "create group", method: "POST", path: "/api/v1/guardrails/group", body: map[string]any{"id": "team", "name": "Team", "enabled": true, "severity": "low"}},
		{name: "create duplicate group", method: "POST", path: "/api/v1/guardrails/group", body: map[string]any{"id": "team"}},
		{name: "create group blank id", method: "POST", path: "/api/v1/guardrails/group", body: map[string]any{"id": " "}},
		{name: "create second group", method: "POST", path: "/api/v1/guardrails/group", body: map[string]any{"id": "spare"}},

		{name: "update policy fields", method: "PUT", path: "/api/v1/guardrails/policy/custom-a",
			body: map[string]any{"name": "A", "groups": []string{"team", " team ", ""}, "enabled": false, "scope": map[string]any{"scenarios": []string{"openai", "x"}}, "reason": "why", "verdict": "review"}},
		{name: "update policy to existing id", method: "PUT", path: "/api/v1/guardrails/policy/custom-a", body: map[string]any{"id": "block-destructive-rm"}},
		{name: "update policy unknown group", method: "PUT", path: "/api/v1/guardrails/policy/custom-a", body: map[string]any{"groups": []string{"ghost"}}},
		{name: "update missing policy", method: "PUT", path: "/api/v1/guardrails/policy/missing", body: map[string]any{"name": "x"}},
		{name: "update policy rename", method: "PUT", path: "/api/v1/guardrails/policy/custom-a", body: map[string]any{"id": "custom-renamed", "kind": "content"}},

		{name: "rename group updates policy refs", method: "PUT", path: "/api/v1/guardrails/group/team", body: map[string]any{"id": "team2", "severity": "high", "name": "Team 2", "enabled": false}},
		{name: "rename group to existing id", method: "PUT", path: "/api/v1/guardrails/group/team2", body: map[string]any{"id": "spare"}},
		{name: "update missing group", method: "PUT", path: "/api/v1/guardrails/group/ghost", body: map[string]any{"name": "x"}},
		{name: "delete referenced group", method: "DELETE", path: "/api/v1/guardrails/group/team2"},
		{name: "delete default group", method: "DELETE", path: "/api/v1/guardrails/group/default"},
		{name: "delete missing group", method: "DELETE", path: "/api/v1/guardrails/group/ghost"},

		{name: "import fragment adds default group", method: "POST", path: "/api/v1/guardrails/fragment/import",
			body: map[string]any{"content": "policies:\n  - id: frag-1\n    groups: [default]\n    kind: content\n    match:\n      patterns: [\"f\"]\n  - id: frag-2\n    kind: content\n    match:\n      patterns: [\"g\"]\n"}},
		{name: "import fragment duplicate id", method: "POST", path: "/api/v1/guardrails/fragment/import",
			body: map[string]any{"content": "policies:\n  - id: frag-1\n    kind: content\n    match:\n      patterns: [\"f\"]\n"}},
		{name: "import fragment blank id", method: "POST", path: "/api/v1/guardrails/fragment/import",
			body: map[string]any{"content": "policies:\n  - kind: content\n    match:\n      patterns: [\"f\"]\n"}},
		{name: "import fragment declaring groups", method: "POST", path: "/api/v1/guardrails/fragment/import",
			body: map[string]any{"content": "groups:\n  - id: x\npolicies:\n  - id: frag-3\n    kind: content\n"}},
		{name: "import fragment without policies", method: "POST", path: "/api/v1/guardrails/fragment/import", body: map[string]any{"content": "policies: []\n"}},
		{name: "import fragment unknown group", method: "POST", path: "/api/v1/guardrails/fragment/import",
			body: map[string]any{"content": "policies:\n  - id: frag-4\n    groups: [ghost]\n    kind: content\n    match:\n      patterns: [\"f\"]\n"}},
		{name: "import fragment as json", method: "POST", path: "/api/v1/guardrails/fragment/import",
			body: map[string]any{"content": `{"policies":[{"id":"frag-json","kind":"content","match":{"patterns":["j"]}}]}`}},
		{name: "import fragment not decodable", method: "POST", path: "/api/v1/guardrails/fragment/import", body: map[string]any{"content": "[[["}},
		{name: "import fragment empty content", method: "POST", path: "/api/v1/guardrails/fragment/import", body: map[string]any{"content": "   "}},

		{name: "export fragments", method: "POST", path: "/api/v1/guardrails/fragment/export",
			body: map[string]any{"paths": []string{"custom/import.yaml", " custom/import.yaml ", "", "custom/policies.yaml"}}},
		{name: "export unknown import", method: "POST", path: "/api/v1/guardrails/fragment/export", body: map[string]any{"paths": []string{"custom/none.yaml"}}},
		{name: "export blank paths only", method: "POST", path: "/api/v1/guardrails/fragment/export", body: map[string]any{"paths": []string{" "}}},
		{name: "export empty list", method: "POST", path: "/api/v1/guardrails/fragment/export", body: map[string]any{"paths": []string{}}},
	}
	for _, s := range steps {
		f.run(s)
	}

	f.seedRegistryCache(srv.URL)
	registrySteps := []step{
		{name: "list registry from cache", method: "GET", path: "/api/v1/guardrails/registry"},
		{name: "install registry policy", method: "POST", path: "/api/v1/guardrails/registry/install", body: map[string]any{"id": "remote-one"}},
		{name: "install installed policy", method: "POST", path: "/api/v1/guardrails/registry/install", body: map[string]any{"id": "remote-one"}},
		{name: "install unknown policy", method: "POST", path: "/api/v1/guardrails/registry/install", body: map[string]any{"id": "not-there"}},
		{name: "install with blank id", method: "POST", path: "/api/v1/guardrails/registry/install", body: map[string]any{"id": "  "}},
		{name: "install entry without path", method: "POST", path: "/api/v1/guardrails/registry/install", body: map[string]any{"id": "no-path"}},
		{name: "install unreachable fragment", method: "POST", path: "/api/v1/guardrails/registry/install", body: map[string]any{"id": "broken"}},
		{name: "install fragment lacking the id", method: "POST", path: "/api/v1/guardrails/registry/install", body: map[string]any{"id": "mismatch"}},
		{name: "install fragment declaring groups", method: "POST", path: "/api/v1/guardrails/registry/install", body: map[string]any{"id": "with-groups"}},
		{name: "install one policy of a multi fragment", method: "POST", path: "/api/v1/guardrails/registry/install", body: map[string]any{"id": "multi-b"}},

		{name: "config with imports", method: "GET", path: "/api/v1/guardrails/config"},
		{name: "delete imported policy", method: "DELETE", path: "/api/v1/guardrails/policy/frag-1"},
		{name: "delete custom policy", method: "DELETE", path: "/api/v1/guardrails/policy/custom-renamed"},
		{name: "delete missing policy", method: "DELETE", path: "/api/v1/guardrails/policy/custom-renamed"},
		{name: "delete unreferenced group", method: "DELETE", path: "/api/v1/guardrails/group/team2"},
		{name: "reload from disk", method: "POST", path: "/api/v1/guardrails/reload"},

		{name: "replace config without imports", method: "PUT", path: "/api/v1/guardrails/config",
			body: map[string]any{"content": "groups:\n  - id: default\n    enabled: true\npolicies:\n  - id: root-only\n    groups: [default]\n    kind: content\n    match:\n      patterns: [\"r\"]\n"}},
		{name: "replace config with imports", method: "PUT", path: "/api/v1/guardrails/config",
			body: map[string]any{"content": "imports:\n  - custom/import.yaml\ngroups:\n  - id: default\n    enabled: true\npolicies:\n  - id: root-two\n    kind: content\n    match:\n      patterns: [\"r\"]\n"}},
		{name: "replace config with missing import", method: "PUT", path: "/api/v1/guardrails/config",
			body: map[string]any{"content": "imports:\n  - custom/nowhere.yaml\n"}},
		{name: "replace config invalid policy", method: "PUT", path: "/api/v1/guardrails/config",
			body: map[string]any{"content": "policies:\n  - id: x\n    kind: nonsense\n"}},
		{name: "replace config undecodable", method: "PUT", path: "/api/v1/guardrails/config", body: map[string]any{"content": "[[["}},
		{name: "replace config blank", method: "PUT", path: "/api/v1/guardrails/config", body: map[string]any{"content": "  "}},
		{name: "replace config bad json body", method: "PUT", path: "/api/v1/guardrails/config", body: "{"},
		{name: "config after replace", method: "GET", path: "/api/v1/guardrails/config"},
		{name: "builtins", method: "GET", path: "/api/v1/guardrails/builtins", skipBody: true},
	}
	for _, s := range registrySteps {
		f.run(s)
	}

	// History reads and clears the current runtime's store.
	store := guardrailsutils.NewStore(10, filepath.Join(t.TempDir(), "history.json"))
	store.Add(guardrailsutils.Entry{Time: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), Scenario: "anthropic", Model: "m", Verdict: "block"})
	f.runtime.SetGuardrailsRuntime(&guardrailsruntime.Guardrails{History: store}, "test")
	f.runtime.takeContexts()
	f.run(step{name: "history with entries", method: "GET", path: "/api/v1/guardrails/history"})
	f.run(step{name: "clear history", method: "DELETE", path: "/api/v1/guardrails/history"})
	f.run(step{name: "history after clear", method: "GET", path: "/api/v1/guardrails/history"})

	f.compareGolden("admin_api.golden")
}

func TestAdminAPI_BuiltinsMatchEmbedded(t *testing.T) {
	cfg, dir := isolatedConfig(t)
	f := newAdminFixture(t, cfg, dir)
	w := f.run(step{name: "builtins", method: "GET", path: "/api/v1/guardrails/builtins"})
	require.Equal(t, http.StatusOK, w.Code)
	var resp guardrailsBuiltinsResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	want, err := guardrailsruntime.LoadBuiltinPolicies()
	require.NoError(t, err)
	assert.Equal(t, want, resp.Policies)
	assert.NotEmpty(t, resp.Policies)
}

// Every route that touches the config directory refuses to run without one.
func TestAdminAPI_NoConfigDir(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, cfg := range []*config.Config{nil, {}} {
		f := newAdminFixture(t, cfg, "")
		for _, s := range []step{
			{name: "get config", method: "GET", path: "/api/v1/guardrails/config"},
			{name: "update config", method: "PUT", path: "/api/v1/guardrails/config", body: map[string]any{"content": "x"}},
			{name: "registry", method: "GET", path: "/api/v1/guardrails/registry"},
			{name: "install", method: "POST", path: "/api/v1/guardrails/registry/install", body: map[string]any{"id": "x"}},
			{name: "import", method: "POST", path: "/api/v1/guardrails/fragment/import", body: map[string]any{"content": "x"}},
			{name: "export", method: "POST", path: "/api/v1/guardrails/fragment/export", body: map[string]any{"paths": []string{"x"}}},
			{name: "update policy", method: "PUT", path: "/api/v1/guardrails/policy/x", body: map[string]any{}},
			{name: "delete policy", method: "DELETE", path: "/api/v1/guardrails/policy/x"},
			{name: "create policy", method: "POST", path: "/api/v1/guardrails/policy", body: map[string]any{"id": "x", "kind": "content"}},
			{name: "update group", method: "PUT", path: "/api/v1/guardrails/group/x", body: map[string]any{}},
			{name: "delete group", method: "DELETE", path: "/api/v1/guardrails/group/x"},
			{name: "create group", method: "POST", path: "/api/v1/guardrails/group", body: map[string]any{"id": "x"}},
			{name: "reload", method: "POST", path: "/api/v1/guardrails/reload"},
		} {
			w := f.run(s)
			assert.Equal(t, http.StatusInternalServerError, w.Code, s.name)
			assert.Contains(t, w.Body.String(), "config directory not set", s.name)
		}
		assert.Empty(t, f.runtime.takeContexts())
	}
}

// A config with only strategy settings (no policies or groups) fails to load,
// so the editors report the load error rather than the "policy config" check.
func TestAdminAPI_NonPolicyConfig(t *testing.T) {
	cfg, dir := isolatedConfig(t)
	require.NoError(t, config.WriteFileAtomic(config.ConfigPath(dir), []byte("strategy: most_severe\n")))
	f := newAdminFixture(t, cfg, dir)
	for _, s := range []step{
		{name: "get config", method: "GET", path: "/api/v1/guardrails/config"},
		{name: "reload", method: "POST", path: "/api/v1/guardrails/reload"},
		{name: "update policy", method: "PUT", path: "/api/v1/guardrails/policy/x", body: map[string]any{}},
		{name: "delete policy", method: "DELETE", path: "/api/v1/guardrails/policy/x"},
		{name: "create policy", method: "POST", path: "/api/v1/guardrails/policy", body: map[string]any{"id": "x", "kind": "content"}},
		{name: "update group", method: "PUT", path: "/api/v1/guardrails/group/x", body: map[string]any{}},
		{name: "delete group", method: "DELETE", path: "/api/v1/guardrails/group/x"},
		{name: "create group", method: "POST", path: "/api/v1/guardrails/group", body: map[string]any{"id": "x"}},
		{name: "import", method: "POST", path: "/api/v1/guardrails/fragment/import", body: map[string]any{"content": "policies:\n  - id: a\n    kind: content\n"}},
		{name: "export", method: "POST", path: "/api/v1/guardrails/fragment/export", body: map[string]any{"paths": []string{"x"}}},
	} {
		f.run(s)
	}
	f.compareGolden("non_policy_config.golden")
}
