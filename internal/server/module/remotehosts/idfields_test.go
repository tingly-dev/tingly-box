package remotehosts

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/tingly-dev/tingly-box/internal/remotehost"
)

// idFields classifies every id-named field the gateway can meet in an answer
// it rewrites: true is a Projects entity id (prefixed with the host), false
// keeps its value on any machine. A field the Projects API gains is not in
// here, and TestIDFieldsAreClassified fails until it is.
var idFields = map[string]bool{
	"Bookmark.copy_id":               true,
	"Bookmark.id":                    true,
	"Bookmark.project_id":            true,
	"Bookmark.thread_id":             true,
	"BtwResponse.question_id":        true,
	"BtwResponse.answer_id":          true,
	"Project.id":                     true,
	"Project.main_thread_id":         true,
	"ProjectSummary.id":              true,
	"ProjectSummary.main_thread_id":  true,
	"ProjectLeftovers.project_id":    true,
	"Thread.id":                      true,
	"Thread.parent_id":               true,
	"Thread.project_id":              true,
	"Thread.session_id":              false, // Claude Code's session
	"ThreadEvent.id":                 true,
	"ThreadEvent.thread_id":          true,
	"ThreadEvent.source_ref":         true, // a thread when source is "thread"
	"ThreadEvent.request_id":         false,
	"ThreadEvent.source_chat_id":     false,
	"ThreadGrant.id":                 true,
	"ThreadUsage.thread_id":          true,
	"Schedule.id":                    true,
	"Schedule.project_id":            true,
	"PublishedFile.thread_id":        true,
	"PublishedFile.event_id":         true,
	"Subagent.event_id":              true,
	"CleanupReport.thread_id":        true,
	"Event.project_id":               true,
	"BackgroundTask.task_id":         false,
	"LiveTask.task_id":               false,
	"SessionMetadata.session_id":     false,
	"LocalSession.session_id":        false, // a terminal's Claude Code session
	"LocalSession.thread_id":         true,
	"LocalSession.thread_project_id": true,

	// A fork's library copy names its source project, on the same host.
	"LibraryCopyStatus.source_project_id": true,
}

var idName = regexp.MustCompile(`(^id$|_id$|^ids$|_ids$|uuid|^source_ref$)`)

// TestIDFieldsAreClassified is the rewrite contract: it walks the answer of
// every Projects route the gateway rewrites (projects/openapi.json) and
// requires each id-named field to be classified, and the runtime rule to do
// what the class says.
func TestIDFieldsAreClassified(t *testing.T) {
	raw, err := os.ReadFile(repoFile(t, "projects/openapi.json"))
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths      map[string]map[string]json.RawMessage `json:"paths"`
		Components struct {
			Schemas map[string]map[string]any `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	found := map[string]string{} // Schema.field -> a route that answers it
	var walk func(any, map[string]bool, string)
	walk = func(node any, seen map[string]bool, route string) {
		m, ok := node.(map[string]any)
		if !ok {
			return
		}
		if ref, ok := m["$ref"].(string); ok {
			name := ref[strings.LastIndex(ref, "/")+1:]
			if seen[name] {
				return
			}
			seen[name] = true
			s := spec.Components.Schemas[name]
			if props, ok := s["properties"].(map[string]any); ok {
				for k := range props {
					if idName.MatchString(k) {
						if _, ok := found[name+"."+k]; !ok {
							found[name+"."+k] = route
						}
					}
				}
			}
			walk(s, seen, route)
			return
		}
		for _, k := range []string{"items", "additionalProperties"} {
			walk(m[k], seen, route)
		}
		for _, k := range []string{"allOf", "oneOf", "anyOf"} {
			if xs, ok := m[k].([]any); ok {
				for _, x := range xs {
					walk(x, seen, route)
				}
			}
		}
		if props, ok := m["properties"].(map[string]any); ok {
			for _, v := range props {
				walk(v, seen, route)
			}
		}
	}
	routes := 0
	for path, ops := range spec.Paths {
		for method, op := range ops {
			if projectsRoutes[strings.ToUpper(method)+" "+path] != routeRewrite {
				continue
			}
			var o struct {
				Responses map[string]struct {
					Content map[string]struct {
						Schema any `json:"schema"`
					} `json:"content"`
				} `json:"responses"`
			}
			if json.Unmarshal(op, &o) != nil {
				continue
			}
			routes++
			for _, r := range o.Responses {
				for _, c := range r.Content {
					walk(c.Schema, map[string]bool{}, strings.ToUpper(method)+" "+path)
				}
			}
		}
	}
	if routes < 50 {
		t.Fatalf("only %d routes walked: is the spec path right?", routes)
	}
	var keys []string
	for k := range found {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		want, ok := idFields[k]
		if !ok {
			t.Errorf("%s (answered by %s) is not classified: add it to idFields, and to keepIDFields if it is not an entity id", k, found[k])
			continue
		}
		field := k[strings.Index(k, ".")+1:]
		got := remotehost.RewritesField(field) || field == "source_ref"
		if got != want {
			t.Errorf("%s: classified rewrite=%v, but the rule does %v", k, want, got)
		}
	}
}

// TestRouteTableMatchesProjects: the gateway's route table is exactly the
// Projects API, so a route Projects gains is refused for remote hosts until
// it is classified here, and a removed one does not linger.
func TestRouteTableMatchesProjects(t *testing.T) {
	raw, err := os.ReadFile(repoFile(t, "projects/openapi.json"))
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for path, ops := range spec.Paths {
		for method := range ops {
			key := strings.ToUpper(method) + " " + path
			seen[key] = true
			if projectsRoutes[key] == 0 {
				t.Errorf("%s is not classified in projectsRoutes (routeRewrite, routePlain or routeLocal)", key)
			}
		}
	}
	for key := range projectsRoutes {
		if !seen[key] {
			t.Errorf("%s is in projectsRoutes but not in the Projects API", key)
		}
	}
}

// TestHostRouteTableMatchesRootSpec: the routes Tingly Box adds to Projects'
// group (the root openapi.json's /api/v1/projects… minus Projects' own) are
// exactly hostProjectsRoutes, so a host route under the Projects prefix is
// classified for remote hosts before it ships, and none is in both tables.
func TestHostRouteTableMatchesRootSpec(t *testing.T) {
	paths := func(file string) map[string]bool {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var spec struct {
			Paths map[string]map[string]json.RawMessage `json:"paths"`
		}
		if err := json.Unmarshal(raw, &spec); err != nil {
			t.Fatal(err)
		}
		out := map[string]bool{}
		for path, ops := range spec.Paths {
			for method := range ops {
				out[strings.ToUpper(method)+" "+path] = true
			}
		}
		return out
	}
	own := paths(repoFile(t, "projects/openapi.json"))
	root := paths(repoFile(t, "openapi.json"))
	for key := range root {
		if !strings.Contains(key, " /api/v1/projects") || own[key] {
			continue
		}
		if hostProjectsRoutes[key] == 0 {
			t.Errorf("%s is under the Projects prefix but not classified in hostProjectsRoutes", key)
		}
	}
	for key := range hostProjectsRoutes {
		if !root[key] {
			t.Errorf("%s is in hostProjectsRoutes but not in the root openapi.json", key)
		}
		if own[key] {
			t.Errorf("%s is Projects' own route; classify it in projectsRoutes only", key)
		}
	}
}

// repoFile is a path under the repository root: the nearest directory above
// this package holding Tingly Box's go.mod.
func repoFile(t *testing.T, rel string) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if mod, err := os.ReadFile(filepath.Join(dir, "go.mod")); err == nil && strings.HasPrefix(string(mod), "module github.com/tingly-dev/tingly-box\n") {
			return filepath.Join(dir, rel)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("repository root not found")
		}
		dir = parent
	}
}
