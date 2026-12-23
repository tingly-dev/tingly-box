package projects

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/tingly-dev/tingly-box/internal/server/module"
	"github.com/tingly-dev/tingly-box/internal/server/module/scenario"
	"github.com/tingly-dev/tingly-box/internal/typ"
	projectsapp "github.com/tingly-dev/tingly-box/projects"
	"github.com/tingly-dev/tingly-box/swagger"
)

// TestProfileAliasesRunTheScenarioHandlers: an alias runs the scenario
// route's own handler with the scenario fixed to claude_code and the query
// as sent.
func TestProfileAliasesRunTheScenarioHandlers(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	echo := func(kind string) gin.HandlerFunc {
		return func(c *gin.Context) {
			c.JSON(http.StatusOK, gin.H{"kind": kind, "scenario": c.Param("scenario"), "query": c.Request.URL.RawQuery})
		}
	}
	r.GET("/api/v1/scenario/:scenario/profiles", echo("profiles"))
	r.GET("/api/v1/scenario/:scenario/models", echo("models"))
	r.GET("/api/v1/scenario/:scenario/route", echo("route"))
	a := &profileAliases{router: r}
	r.GET("/api/v1/projects/profiles", gin.HandlerFunc(a.run(borrowedProfiles)))
	r.GET("/api/v1/projects/profiles/models", gin.HandlerFunc(a.run(borrowedModels)))
	r.GET("/api/v1/projects/profiles/route", gin.HandlerFunc(a.run(borrowedRoute)))

	for path, want := range map[string]map[string]string{
		"/api/v1/projects/profiles":                                    {"kind": "profiles", "scenario": "claude_code", "query": ""},
		"/api/v1/projects/profiles/models?profile=p1":                  {"kind": "models", "scenario": "claude_code", "query": "profile=p1"},
		"/api/v1/projects/profiles/route?profile=p1&tier=opus&model=x": {"kind": "route", "scenario": "claude_code", "query": "profile=p1&tier=opus&model=x"},
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		var got map[string]string
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		for k, v := range want {
			if got[k] != v {
				t.Errorf("%s: %s = %q, want %q", path, k, got[k], v)
			}
		}
	}
}

func TestProfileAliasesWithoutTheScenarioRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/api/v1/projects/profiles", gin.HandlerFunc((&profileAliases{router: r}).run(borrowedProfiles)))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/projects/profiles", nil))
	if w.Code != http.StatusNotImplemented {
		t.Fatalf("got %d, want 501", w.Code)
	}
}

// TestProfileAliasTargetsExist: the scenario routes the aliases run are in
// the root API, so renaming one fails here instead of answering 501.
func TestProfileAliasTargetsExist(t *testing.T) {
	raw, err := os.ReadFile("../../../../openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	for _, b := range []borrowed{borrowedProfiles, borrowedModels, borrowedRoute} {
		path := strings.ReplaceAll(b.path, ":scenario", "{scenario}")
		if _, ok := spec.Paths[path][strings.ToLower(b.method)]; !ok {
			t.Errorf("%s %s is not in openapi.json", b.method, path)
		}
	}
	for _, alias := range []string{"/api/v1/projects/profiles", "/api/v1/projects/profiles/models", "/api/v1/projects/profiles/route"} {
		if _, ok := spec.Paths[alias]["get"]; !ok {
			t.Errorf("GET %s is not in openapi.json (regenerate it)", alias)
		}
	}
}

// TestProfileAliasesOnTheRealRoutes: mounted as the server mounts them, the
// aliases reach the scenario module's handlers through the engine.
func TestProfileAliasesOnTheRealRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cfg := newConfig(t)
	p, err := cfg.CreateProfile(typ.ScenarioClaudeCode, "work")
	if err != nil {
		t.Fatal(err)
	}
	app, err := projectsapp.New(projectsapp.Options{Host: nopHost{}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Close() })
	engine := gin.New()
	mgr := swagger.NewRouteManager(engine)
	module.Mount(&module.Routes{V1: mgr.NewGroup("api", "v1", ""), Manager: mgr}, scenario.NewHandler(cfg, nil))
	h := NewHandler(app, func() bool { return true }, nil)
	h.SetRouter(engine)
	module.Mount(&module.Routes{Manager: mgr}, h)

	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w
	}
	w := get("/api/v1/projects/profiles")
	var list LaunchProfilesResponse
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || w.Code != http.StatusOK || len(list.Data) != 1 || list.Data[0].ID != p.ID {
		t.Fatalf("profiles: %d %s", w.Code, w.Body)
	}
	if w := get("/api/v1/projects/profiles/models?profile=nope"); w.Code != http.StatusNotFound {
		t.Fatalf("an unknown profile is the scenario handler's 404, got %d %s", w.Code, w.Body)
	}
	if w := get("/api/v1/projects/profiles/route?profile=nope"); w.Code != http.StatusNotFound {
		t.Fatalf("an unknown profile is the scenario handler's 404, got %d %s", w.Code, w.Body)
	}
}
