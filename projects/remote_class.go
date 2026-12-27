package projects

import (
	"github.com/tingly-dev/tingly-box/projects/internal/remoteclass"
	"github.com/tingly-dev/tingly-box/swagger"
)

// RemoteClass is how a host's remote-hosts gateway treats a route: forwarded
// with ids rewritten, forwarded as is, or this box's only. Every route on the
// Projects group declares one where it is registered (Tingly Box
// .design/remote-hosts.md D16); a host declares its own routes on gateway
// groups the same way.
type RemoteClass = remoteclass.Class

const (
	RemoteRewrite = remoteclass.Rewrite
	RemotePlain   = remoteclass.Plain
	RemoteLocal   = remoteclass.Local
)

// WithRemoteClass is the route option that declares a route's class.
func WithRemoteClass(c RemoteClass) func(*swagger.RouteConfig) { return remoteclass.With(c) }

// RouteRemoteClass is the class a route declared: its method and gin path
// relative to its group (`/projects/:id`). false when it declared none.
func RouteRemoteClass(method, path string) (RemoteClass, bool) { return remoteclass.Of(method, path) }

// CheckRemoteClasses fails naming every operation of an OpenAPI document under
// base+under whose route declared no class; base is the route group's path.
func CheckRemoteClasses(spec, base, under string) error {
	return remoteclass.Check(spec, base, under)
}
