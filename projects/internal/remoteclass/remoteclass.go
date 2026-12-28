// Package remoteclass records, where each route is registered, how a host's
// remote-hosts gateway treats it (Tingly Box .design/remote-hosts.md D16).
//
// A route declares its class with a route option, With(Rewrite) and so on, an
// ordinary func(*swagger.RouteConfig): it notes the route's method and path
// (relative to its group, gin form) in a process-wide record and leaves the
// route and its OpenAPI operation untouched. The gateway looks the matched
// route up with Of; a route that declared nothing is not in the record and
// stays on this box. Check fails code generation on a route that declares
// nothing.
//
// The record is process-wide because a class is a fact of the code, not of
// one server: every server built in the process registers the same routes
// with the same classes. Two different classes for one method and path is a
// programming error and panics at registration.
package remoteclass

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/tingly-dev/tingly-box/swagger"
)

// Class is what the gateway does with a route for a remote host.
type Class string

const (
	// Rewrite: forwarded; host-prefixed ids are stripped on the way out and
	// the answer's entity ids are prefixed with the host.
	Rewrite Class = "rewrite"
	// Plain: forwarded; the answer carries no entity ids and passes as is.
	Plain Class = "plain"
	// Local: this box's only (IM bindings, Chats, settings, signed links);
	// never forwarded.
	Local Class = "local"
)

var (
	mu      sync.RWMutex
	classes = map[string]Class{}
)

// With declares the route's class. The route must be registered through a
// swagger.RouteGroup method (GET, POST, …), which sets Method and Path before
// the options run.
func With(c Class) func(*swagger.RouteConfig) {
	switch c {
	case Rewrite, Plain, Local:
	default:
		panic(fmt.Sprintf("remoteclass: unknown class %q", c))
	}
	return func(rc *swagger.RouteConfig) {
		if rc.Method == "" || rc.Path == "" {
			panic("remoteclass: With used on a route without a method or path")
		}
		key := rc.Method + " " + rc.Path
		mu.Lock()
		defer mu.Unlock()
		if old, ok := classes[key]; ok && old != c {
			panic(fmt.Sprintf("remoteclass: %s declared %s and %s", key, old, c))
		}
		classes[key] = c
	}
}

// Of is the class a route declared: method and its gin path relative to its
// group (`/projects/:id`, not `/api/v1/projects/:id`).
func Of(method, path string) (Class, bool) {
	mu.RLock()
	defer mu.RUnlock()
	c, ok := classes[method+" "+path]
	return c, ok
}

var specParam = regexp.MustCompile(`\{([^}]+)\}`)

// Undeclared lists the operations of an OpenAPI document under base+under
// (e.g. "/api/v1" + "/projects") whose route declared no class, as
// "METHOD /spec/path". base is the route group's path, which the record's
// paths are relative to.
func Undeclared(spec, base, under string) ([]string, error) {
	var doc struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal([]byte(spec), &doc); err != nil {
		return nil, fmt.Errorf("remoteclass: read spec: %w", err)
	}
	var missing []string
	for path, ops := range doc.Paths {
		if !strings.HasPrefix(path, base+under) {
			continue
		}
		rel := specParam.ReplaceAllString(strings.TrimPrefix(path, base), ":$1")
		for method := range ops {
			m := strings.ToUpper(method)
			if _, ok := Of(m, rel); !ok {
				missing = append(missing, m+" "+path)
			}
		}
	}
	sort.Strings(missing)
	return missing, nil
}

// Check is Undeclared as an error naming every such route, for code
// generation: a route a remote host could reach must say how.
func Check(spec, base, under string) error {
	missing, err := Undeclared(spec, base, under)
	if err != nil || len(missing) == 0 {
		return err
	}
	return fmt.Errorf("routes without a remote class (remoteclass.With / projects.WithRemoteClass):\n  %s",
		strings.Join(missing, "\n  "))
}
