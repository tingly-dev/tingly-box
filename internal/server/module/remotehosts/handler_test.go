package remotehosts

import (
	"testing"

	"github.com/tingly-dev/tingly-box/internal/remotehost"
)

func remoteHostSSH(host, user string) remotehost.SSHAuth {
	return remotehost.SSHAuth{Host: host, User: user, Auth: remotehost.AuthAgent}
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

func TestMergeSecretProxyPassword(t *testing.T) {
	stored := remotehost.Secret{Token: "tok", Password: "pw", ProxyPassword: "old"}

	// A password typed into the URL is moved to the secret, never stored in config.
	req := HostRequest{SSH: remotehost.SSHAuth{Host: "h", User: "u", Auth: remotehost.AuthAgent, ProxyURL: "socks5://alice:typed@proxy:1080"}}
	cfg := req.hostConfig("id-1", nil)
	sec := req.mergeSecret(&cfg, stored)
	if cfg.SSH.ProxyURL != "socks5://alice@proxy:1080" || sec.ProxyPassword != "typed" {
		t.Fatalf("url %q pass %q", cfg.SSH.ProxyURL, sec.ProxyPassword)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("validate after split: %v", err)
	}

	// Empty secret fields keep the stored values.
	req = HostRequest{SSH: remotehost.SSHAuth{Host: "h", User: "u", Auth: remotehost.AuthAgent, ProxyURL: "socks5://alice@proxy:1080"}}
	cfg = req.hostConfig("id-1", nil)
	sec = req.mergeSecret(&cfg, stored)
	if sec != stored {
		t.Fatalf("an empty update changed secrets: %+v", sec)
	}

	// The form field wins, and removing the proxy clears its password.
	req.ProxyPassword = "field"
	cfg = req.hostConfig("id-1", nil)
	if sec = req.mergeSecret(&cfg, stored); sec.ProxyPassword != "field" {
		t.Fatalf("pass %q, want field", sec.ProxyPassword)
	}
	req = HostRequest{SSH: remotehost.SSHAuth{Host: "h", User: "u", Auth: remotehost.AuthAgent}}
	cfg = req.hostConfig("id-1", nil)
	if sec = req.mergeSecret(&cfg, stored); sec.ProxyPassword != "" || sec.Token != "tok" {
		t.Fatalf("removing the proxy: %+v", sec)
	}
}
