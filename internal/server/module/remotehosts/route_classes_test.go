package remotehosts

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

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

// classOf reads an x-remote value.
func classOf(v any) (routeClass, bool) {
	switch v {
	case string(swagger.RemoteRewrite):
		return routeRewrite, true
	case string(swagger.RemotePlain):
		return routePlain, true
	case string(swagger.RemoteLocal):
		return routeLocal, true
	}
	return 0, false
}

func diffClasses(t *testing.T, name string, got, want map[string]routeClass) {
	t.Helper()
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s: %s is %d in the spec, %d in the table", name, k, got[k], w)
		}
	}
	for k := range got {
		if _, ok := want[k]; !ok {
			t.Errorf("%s: %s is declared in the spec but not in the table", name, k)
		}
	}
}

// TestDeclaredClassesMatchTables: the x-remote classes declared at
// registration are the hand tables, route for route.
func TestDeclaredClassesMatchTables(t *testing.T) {
	diffClasses(t, "projects", specClasses(t, "projects/openapi.json"), projectsRoutes)
	root := specClasses(t, "openapi.json")
	host, teams := map[string]routeClass{}, map[string]routeClass{}
	for k, c := range root {
		path := k[strings.Index(k, " ")+1:]
		switch {
		case strings.HasPrefix(path, "/api/v2/teams"):
			teams[k] = c
		case projectsRoutes[k] == 0:
			host[k] = c
		}
	}
	diffClasses(t, "host", host, hostProjectsRoutes)
	diffClasses(t, "teams", teams, teamRoutes)
}
