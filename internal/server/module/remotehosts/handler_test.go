package remotehosts

import (
	"testing"

	"github.com/tingly-dev/tingly-box/internal/remotehost"
)

func remoteHostSSH(host, user string) remotehost.SSHAuth {
	return remotehost.SSHAuth{Host: host, User: user, Auth: remotehost.AuthAgent}
}

func TestAllowedPath(t *testing.T) {
	// The remote's Projects API, reads and writes alike: what its own pages call.
	allowed := []string{
		"/api/v1/projects",
		"/api/v1/projects/p-1",
		"/api/v1/projects/p-1/events",
		"/api/v1/projects/p-1/library/file",
		"/api/v1/projects/directories",
		"/api/v1/projects/threads/t-1",
		"/api/v1/projects/threads/t-1/messages",
		"/api/v1/projects/threads/t-1/respond",
		"/api/v1/projects/threads/t-1/queue/q.1/insert",
		"/api/v1/projects/threads/permission-modes",
	}
	for _, p := range allowed {
		if !AllowedPath(p) {
			t.Errorf("%q should be proxied", p)
		}
	}
	// Anything else of that tingly-box, this box's IM bindings, and paths
	// that could step outside the Projects API.
	refused := []string{
		"/",
		"/projects",
		"/api/v1/providers",
		"/api/v1/config",
		"/api/v1/remote-hosts",
		"/api/v1/settings",
		"/api/v1/projectsx",
		"/api/v1/threads/t-1", // the old thread paths: one prefix only
		"/api/v1/projects/",
		"/api/v1/projects/../providers",
		"/api/v1/projects/./p-1",
		"/api/v1/projects//p-1",
		"/api/v1/projects/p%2F1",
		"/api/v1/projects/channel-bindings",
		"/api/v1/projects/channel-bindings/b-1",
		"/api/v2/projects",
	}
	for _, p := range refused {
		if AllowedPath(p) {
			t.Errorf("%q must not be proxied", p)
		}
	}
}

func TestHostRequestDefaults(t *testing.T) {
	cfg := (HostRequest{Name: "dev", SSH: remoteHostSSH("dev.example.com", "alice")}).hostConfig("", nil)
	if !cfg.Enabled {
		t.Fatal("a new host defaults to enabled")
	}
	if cfg.SSH.Port != 22 || cfg.SSH.Auth != "agent" {
		t.Fatalf("ssh defaults = %+v", cfg.SSH)
	}
	if cfg.Remote.Endpoint != "127.0.0.1:12580" {
		t.Fatalf("endpoint default = %q", cfg.Remote.Endpoint)
	}
	off := false
	cfg = (HostRequest{Enabled: &off, SSH: remoteHostSSH("h", "u")}).hostConfig("id-1", nil)
	if cfg.Enabled || cfg.ID != "id-1" {
		t.Fatalf("got %+v", cfg)
	}
}

func TestUpdateKeepsChosenProjects(t *testing.T) {
	current := remotehost.RemoteHostStatus{Projects: []remotehost.ProjectRef{{ID: "p-1", Name: "payments", Type: "project"}}}
	cfg := (HostRequest{Name: "renamed", SSH: remoteHostSSH("dev", "alice")}).hostConfig("id-1", &current)
	if len(cfg.Projects) != 1 || cfg.Projects[0].ID != "p-1" {
		t.Fatalf("an update dropped the subscription list: %+v", cfg.Projects)
	}
}
