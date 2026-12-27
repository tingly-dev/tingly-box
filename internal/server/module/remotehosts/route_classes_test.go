package remotehosts

import (
	"context"
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/tingly-dev/tingly-box/internal/server/module"
	projectsmodule "github.com/tingly-dev/tingly-box/internal/server/module/projects"
	"github.com/tingly-dev/tingly-box/internal/server/module/team"
	"github.com/tingly-dev/tingly-box/projects"
	"github.com/tingly-dev/tingly-box/swagger"
)

var registerOnce sync.Once

// noHost is a Projects host for route registration only: nothing runs.
type noHost struct{}

func (noHost) Models(context.Context) ([]projects.Model, error) { return nil, nil }
func (noHost) ThreadEnv(context.Context) ([]string, string)     { return nil, "" }

// registerGatewayRoutes registers the real routes the gateways front, as the
// server does: Projects' group (Projects' own routes and the host's) and
// Team's. Their declared classes (projects.WithRemoteClass) are then in the
// process's record.
func registerGatewayRoutes(t *testing.T) {
	t.Helper()
	registerOnce.Do(func() {
		gin.SetMode(gin.TestMode)
		engine := gin.New()
		m := swagger.NewRouteManager(engine)
		dir, err := os.MkdirTemp("", "remotehosts-routes-")
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(dir)
		app, err := projects.New(projects.Options{DataDir: dir, Host: noHost{}})
		if err != nil {
			t.Fatalf("projects.New: %v", err)
		}
		defer app.Close()
		rt := &module.Routes{Manager: m}
		projectsmodule.NewHandler(app, func() bool { return false }, func() {}).RegisterRoutes(rt)
		team.NewAPI(team.APIDeps{Router: engine}).RegisterRoutes(rt)
	})
}

var specParam = regexp.MustCompile(`\{([^}]+)\}`)

// specClasses is the declared class of every operation of a committed spec
// whose route declared one, keyed "METHOD /path/{param}".
func specClasses(t *testing.T, file string) map[string]routeClass {
	t.Helper()
	registerGatewayRoutes(t)
	out := map[string]routeClass{}
	for path, ops := range specPaths(t, file) {
		base := "/api/v1"
		if strings.HasPrefix(path, "/api/v2/") {
			base = "/api/v2"
		}
		rel := specParam.ReplaceAllString(strings.TrimPrefix(path, base), ":$1")
		for method := range ops {
			m := strings.ToUpper(method)
			if c := declaredClass(m, rel); c != 0 {
				out[m+" "+path] = c
			}
		}
	}
	return out
}

func specPaths(t *testing.T, file string) map[string]map[string]json.RawMessage {
	t.Helper()
	raw, err := os.ReadFile(repoFile(t, file))
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	return spec.Paths
}

// TestGatewayRoutesDeclareAClass: every route the gateways front declares its
// class where it is registered. Both codegens fail on one that does not; this
// checks the committed specs against the routes registered here.
func TestGatewayRoutesDeclareAClass(t *testing.T) {
	registerGatewayRoutes(t)
	for _, c := range []struct{ file, base, under string }{
		{"projects/openapi.json", "/api/v1", "/projects"},
		{"openapi.json", "/api/v1", "/projects"},
		{"openapi.json", "/api/v2", "/teams"},
	} {
		raw, err := os.ReadFile(repoFile(t, c.file))
		if err != nil {
			t.Fatal(err)
		}
		if err := projects.CheckRemoteClasses(string(raw), c.base, c.under); err != nil {
			t.Errorf("%s: %v", c.file, err)
		}
	}
	if n := len(specClasses(t, "openapi.json")); n < 150 {
		t.Fatalf("only %d gateway routes declare a class; registration did not run?", n)
	}
}

// TestUndeclaredRouteStaysLocal: a route without a class is not forwarded.
func TestUndeclaredRouteStaysLocal(t *testing.T) {
	registerGatewayRoutes(t)
	if c := declaredClass("GET", "/projects/:id"); c != routeRewrite {
		t.Fatalf("GET /projects/:id = %d, want rewrite", c)
	}
	if c := declaredClass("GET", "/projects/never-registered"); c != 0 {
		t.Fatalf("an unregistered route has class %d", c)
	}
}
