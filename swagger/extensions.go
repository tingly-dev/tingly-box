package swagger

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// Route extensions are metadata a route declares where it is registered
// (WithExtension). The OpenAPI v3 spec carries them on the operation as
// `x-...` fields; code reads them back from the group (RouteExtensions).

// WithExtension sets an OpenAPI extension on the route's operation. The key
// must start with "x-"; a later call with the same key replaces the value.
func WithExtension(key string, value any) func(*RouteConfig) {
	if !strings.HasPrefix(key, "x-") {
		panic(fmt.Sprintf("swagger: extension %q must start with x-", key))
	}
	return func(rc *RouteConfig) {
		if rc.Extensions == nil {
			rc.Extensions = map[string]any{}
		}
		rc.Extensions[key] = value
	}
}

// GroupRequireExtension makes every route of the group declare the extension:
// GenerateOpenAPI fails naming each route that does not, so a route added
// without it fails at codegen.
func GroupRequireExtension(key string) RouteGroupOption {
	return func(rg *RouteGroup) {
		rg.requiredExtensions = append(rg.requiredExtensions, key)
	}
}

// RouteExtensions maps each route of the group that declares the extension,
// as "METHOD /full/gin/path" (the form of c.Request.Method+" "+c.FullPath()),
// to its value.
func (rg *RouteGroup) RouteExtensions(key string) map[string]any {
	out := map[string]any{}
	for _, r := range rg.routes {
		if v, ok := r.Extensions[key]; ok {
			out[r.Method+" "+rg.prefix+r.Path] = v
		}
	}
	return out
}

// checkRequiredExtensions reports every route missing an extension its group
// requires (GroupRequireExtension).
func (rm *RouteManager) checkRequiredExtensions() error {
	var missing []string
	for _, g := range rm.groups {
		for _, key := range g.requiredExtensions {
			for _, r := range g.routes {
				if _, ok := r.Extensions[key]; !ok {
					missing = append(missing, fmt.Sprintf("%s %s%s lacks %s", r.Method, g.prefix, r.Path, key))
				}
			}
		}
	}
	if len(missing) == 0 {
		return nil
	}
	sort.Strings(missing)
	return fmt.Errorf("swagger: routes missing a required extension:\n  %s", strings.Join(missing, "\n  "))
}

// MarshalJSON writes the operation's fields, then its extensions in key
// order, so a spec without extensions is byte for byte what it was.
func (o OperationV3) MarshalJSON() ([]byte, error) {
	type plain OperationV3
	raw, err := json.Marshal(plain(o))
	if err != nil || len(o.Extensions) == 0 {
		return raw, err
	}
	keys := make([]string, 0, len(o.Extensions))
	for k := range o.Extensions {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var buf bytes.Buffer
	buf.Write(raw[:len(raw)-1]) // drop the closing brace
	for _, k := range keys {
		kb, _ := json.Marshal(k)
		vb, err := json.Marshal(o.Extensions[k])
		if err != nil {
			return nil, err
		}
		buf.WriteByte(',')
		buf.Write(kb)
		buf.WriteByte(':')
		buf.Write(vb)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

// RemoteExtension is the OpenAPI extension that says how Tingly Box's
// remote-hosts gateway treats a route when the request names a remote host
// (.design/remote-hosts.md D16).
const RemoteExtension = "x-remote"

// RemoteClass is a value of RemoteExtension.
type RemoteClass string

const (
	// RemoteRewrite: forwarded; host-prefixed ids are stripped on the way out
	// and the answer's ids are prefixed with the host.
	RemoteRewrite RemoteClass = "rewrite"
	// RemotePlain: forwarded; the answer carries no entity ids and passes as is.
	RemotePlain RemoteClass = "plain"
	// RemoteLocal: this box's only (IM bindings, Chats, settings, signed
	// links); never forwarded.
	RemoteLocal RemoteClass = "local"
)

// WithRemoteClass declares how the remote-hosts gateway treats the route.
func WithRemoteClass(c RemoteClass) func(*RouteConfig) {
	switch c {
	case RemoteRewrite, RemotePlain, RemoteLocal:
	default:
		panic(fmt.Sprintf("swagger: unknown remote class %q", c))
	}
	return WithExtension(RemoteExtension, string(c))
}
