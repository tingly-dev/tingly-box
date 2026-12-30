package remotehost

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/tingly-dev/tingly-ssh/pkg/sshconfig"
)

// sshConfigHome writes an ssh config (and any identity files) under a fresh
// HOME and points the test at it.
func sshConfigHome(t *testing.T, config string, files ...string) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SSH_AUTH_SOCK", "")
	dir := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("key"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return home
}

func TestSSHConfigAliasResolvesTargetAndJump(t *testing.T) {
	sshConfigHome(t, `
Host bastion
	HostName bastion.example.com
	User ops
	Port 2200
	IdentityFile ~/.ssh/bastion_key

Host box
	HostName box.example.com
	User alice
	Port 2222
	IdentityFile ~/.ssh/missing_key
	IdentityFile ~/.ssh/box_key
	ProxyJump bastion
`, "bastion_key", "box_key")

	cfg := HostConfig{SSH: SSHAuth{SSHConfigHost: "box", Auth: AuthAgent}}
	cfg.Normalize()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("an alias host validates without host/user/port: %v", err)
	}
	sc, resolved, err := sshConfig(cfg, Secret{})
	if err != nil {
		t.Fatal(err)
	}
	if sc.Host != "box.example.com" || sc.Port != 2222 || sc.Username != "alice" {
		t.Fatalf("target = %s@%s:%d", sc.Username, sc.Host, sc.Port)
	}
	// The missing key is skipped; the existing one is offered.
	want := filepath.Join(os.Getenv("HOME"), ".ssh", "box_key")
	if len(resolved.Identities) != 1 || resolved.Identities[0] != want || len(sc.PrivateKeys) != 1 || sc.PrivateKeys[0] != "key" {
		t.Fatalf("identities = %v (keys %v)", resolved.Identities, sc.PrivateKeys)
	}
	if sc.Jump == nil {
		t.Fatal("ProxyJump was not turned into a hop")
	}
	if sc.Jump.Host != "bastion.example.com" || sc.Jump.Port != 2200 || sc.Jump.Username != "ops" {
		t.Fatalf("jump = %s@%s:%d", sc.Jump.Username, sc.Jump.Host, sc.Jump.Port)
	}
	if resolved.label() != "alice@box.example.com:2222" || len(sc.Jump.PrivateKeys) != 1 {
		t.Fatalf("resolved = %+v jump keys %v", resolved, sc.Jump.PrivateKeys)
	}
}

func TestSSHConfigRefusesUnsupportedSettings(t *testing.T) {
	sshConfigHome(t, `
Host cloud
	ProxyCommand cloudflared access ssh --hostname %h

Host two
	ProxyJump a,b
`)
	for alias, want := range map[string]error{
		"cloud": sshconfig.ErrProxyCommand,
		"two":   sshconfig.ErrTooManyHops,
	} {
		cfg := HostConfig{SSH: SSHAuth{SSHConfigHost: alias, Auth: AuthAgent}}
		cfg.Normalize()
		_, _, err := sshConfig(cfg, Secret{})
		if !errors.Is(err, ErrSSHConfig) || !errors.Is(err, want) {
			t.Fatalf("%s: want ErrSSHConfig wrapping %v, got %v", alias, want, err)
		}
		if retryable(err) {
			t.Fatalf("%s: a config error must not retry", alias)
		}
		if state, _ := classify(err, nil); state != StateError {
			t.Fatalf("%s: state = %q", alias, state)
		}
	}
}

func TestManualHostIgnoresSSHConfig(t *testing.T) {
	sshConfigHome(t, "Host box\n\tHostName box.example.com\n")
	cfg := HostConfig{SSH: SSHAuth{Host: "manual.lan", Port: 22, User: "me", Auth: AuthAgent}}
	cfg.Normalize()
	sc, resolved, err := sshConfig(cfg, Secret{})
	if err != nil {
		t.Fatal(err)
	}
	if resolved != nil || sc.Host != "manual.lan" || sc.Username != "me" {
		t.Fatalf("manual host = %+v", sc)
	}
}

func TestListSSHConfigForThePicker(t *testing.T) {
	sshConfigHome(t, `
Host bastion
	HostName bastion.example.com
	User ops

Host box
	HostName box.example.com
	ProxyJump bastion

Host *.lan
	User lan
`)
	path := filepath.Join(os.Getenv("HOME"), ".ssh", "config")
	list, err := ListSSHConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Hosts) != 2 || list.Hosts[0].Alias != "bastion" || list.Hosts[1].Alias != "box" {
		t.Fatalf("hosts = %+v", list.Hosts)
	}
	if list.Hosts[1].ProxyJump != "ops@bastion.example.com:22" {
		t.Fatalf("jump label = %q", list.Hosts[1].ProxyJump)
	}
	if list.Path != path {
		t.Fatalf("path = %q", list.Path)
	}
}
