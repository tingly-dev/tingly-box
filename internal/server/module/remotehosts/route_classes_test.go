package remotehosts

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/tingly-dev/tingly-box/swagger"
)

// specClasses reads the x-remote class of every operation of a committed
// spec that declares one, keyed "METHOD /path/{param}".
func specClasses(t *testing.T, file string) map[string]routeClass {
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
	out := map[string]routeClass{}
	for path, ops := range spec.Paths {
		for method, op := range ops {
			var o struct {
				Remote string `json:"x-remote"`
			}
			if json.Unmarshal(op, &o) != nil || o.Remote == "" {
				continue
			}
			c, ok := classOf(o.Remote)
			if !ok {
				t.Errorf("%s %s: unknown x-remote %q", method, path, o.Remote)
			}
			out[strings.ToUpper(method)+" "+path] = c
		}
	}
	return out
}

// TestGatewayRoutesDeclareAClass: every route the gateway sits in front of
// declares its class in the committed specs (codegen fails on one that does
// not, GroupRequireExtension), with a value this build reads.
func TestGatewayRoutesDeclareAClass(t *testing.T) {
	for _, file := range []string{"projects/openapi.json", "openapi.json"} {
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
		declared := specClasses(t, file)
		n := 0
		for path, ops := range spec.Paths {
			gated := file == "projects/openapi.json" ||
				strings.HasPrefix(path, "/api/v1/projects") || path == teamsPrefix || strings.HasPrefix(path, teamsPrefix+"/")
			if !gated {
				continue
			}
			for method := range ops {
				n++
				if key := strings.ToUpper(method) + " " + path; declared[key] == 0 {
					t.Errorf("%s: %s declares no x-remote class", file, key)
				}
			}
		}
		if n == 0 {
			t.Fatalf("%s: no gateway routes found", file)
		}
	}
}

// TestRouteClassesFromGroup: the gateway's table is what the group's routes
// declare, keyed as a request matches; an unknown value is dropped.
func TestRouteClassesFromGroup(t *testing.T) {
	g := swagger.NewRouteManager(gin.New()).NewGroup("api", "v1", "")
	noop := func(*gin.Context) {}
	g.GET("/projects/:id", noop, swagger.WithRemoteClass(swagger.RemoteRewrite))
	g.GET("/projects/runtime", noop, swagger.WithRemoteClass(swagger.RemotePlain))
	g.PUT("/projects/channel-bindings", noop, swagger.WithRemoteClass(swagger.RemoteLocal))
	g.GET("/projects/future", noop, swagger.WithExtension(swagger.RemoteExtension, "mirror"))
	g.GET("/projects/undeclared", noop)
	got := routeClasses(g)
	want := map[string]routeClass{
		"GET /api/v1/projects/:id":              routeRewrite,
		"GET /api/v1/projects/runtime":          routePlain,
		"PUT /api/v1/projects/channel-bindings": routeLocal,
	}
	if len(got) != len(want) {
		t.Fatalf("routeClasses = %v", got)
	}
	for k, c := range want {
		if got[k] != c {
			t.Errorf("%s = %d, want %d", k, got[k], c)
		}
	}
}
