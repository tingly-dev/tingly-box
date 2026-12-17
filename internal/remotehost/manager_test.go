package remotehost

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tingly-dev/tingly-ssh/pkg/sshclient"
)

func TestHostConfigNormalizeAndValidate(t *testing.T) {
	cfg := HostConfig{SSH: SSHAuth{Host: "dev.example.com", User: "alice"}}
	cfg.Normalize()
	if cfg.ID == "" || cfg.Name != "dev.example.com" || cfg.SSH.Port != 22 || cfg.SSH.Auth != AuthAgent {
		t.Fatalf("normalize = %+v", cfg)
	}
	if cfg.Remote.Scheme != "http" || cfg.Remote.Endpoint != "127.0.0.1:12580" {
		t.Fatalf("endpoint defaults = %+v", cfg.Remote)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("validate: %v", err)
	}

	key := cfg
	key.SSH.Auth = AuthKey
	if err := key.Validate(); err == nil {
		t.Fatal("key auth without identity_file should fail")
	}
	key.SSH.IdentityFile = "~/.ssh/id_ed25519"
	if err := key.Validate(); err != nil {
		t.Fatalf("key auth: %v", err)
	}

	bad := cfg
	bad.Remote.Endpoint = "not-a-host-port"
	if err := bad.Validate(); err == nil {
		t.Fatal("bad endpoint should fail")
	}
}

func TestHostKeyPrompt(t *testing.T) {
	k := &hostKeyState{}
	if err := k.ConfirmHostKey("dev", "SHA256:one"); err == nil {
		t.Fatal("an untrusted key should be refused")
	}
	if k.seen != "SHA256:one" {
		t.Fatalf("seen = %q", k.seen)
	}

	k = &hostKeyState{trusted: "SHA256:one"}
	if err := k.ConfirmHostKey("dev", "SHA256:one"); err != nil {
		t.Fatalf("matching key: %v", err)
	}

	k = &hostKeyState{trusted: "SHA256:one"}
	if err := k.ConfirmHostKey("dev", "SHA256:two"); err == nil || !k.changed {
		t.Fatalf("changed key not detected: err=%v changed=%v", err, k.changed)
	}
}

func TestClassify(t *testing.T) {
	cases := []struct {
		name string
		err  error
		key  *hostKeyState
		want State
	}{
		{"unknown key", &sshclient.Error{Code: sshclient.ErrHostKeyUnknown}, nil, StateNeedsTrust},
		{"changed key", &sshclient.Error{Code: sshclient.ErrHostKeyMismatch}, nil, StateHostKeyChanged},
		{"prompt changed", &sshclient.Error{Code: sshclient.ErrHostKeyUnknown}, &hostKeyState{changed: true}, StateHostKeyChanged},
		{"auth", &sshclient.Error{Code: sshclient.ErrAuthFailed}, nil, StateAuthFailed},
		{"key", &sshclient.Error{Code: sshclient.ErrKeyInvalid}, nil, StateAuthFailed},
		{"network", errors.New("connection reset"), nil, StateError},
		{"token", ErrTokenRejected, nil, StateAuthFailed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got, _ := classify(tc.err, tc.key); got != tc.want {
				t.Fatalf("state = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestRetryable(t *testing.T) {
	if retryable(&sshclient.Error{Code: sshclient.ErrHostKeyUnknown}) {
		t.Fatal("an untrusted host key must not retry")
	}
	if retryable(&sshclient.Error{Code: sshclient.ErrAuthFailed}) {
		t.Fatal("a failed auth must not retry")
	}
	if retryable(ErrTokenRejected) || retryable(ErrProjectsOff) {
		t.Fatal("token/projects errors must not retry")
	}
	if !retryable(errors.New("network down")) {
		t.Fatal("a network error should retry")
	}
}

func TestProxyFailsClosedWhenNotOnline(t *testing.T) {
	m := newTestManager(t)
	status, err := m.Add(HostConfig{
		Name:    "off",
		Enabled: false,
		SSH:     SSHAuth{Host: "127.0.0.1", Port: 2222, User: "u", Auth: AuthAgent},
	}, Secret{Token: "tok"})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/projects", nil)
	rec := httptest.NewRecorder()
	if err := m.Proxy(rec, req, status.ID, "/api/v1/projects"); !errors.Is(err, ErrNotOnline) {
		t.Fatalf("want ErrNotOnline, got %v", err)
	}
	if err := m.Proxy(rec, req, "missing", "/api/v1/projects"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestStatusNeverCarriesSecrets(t *testing.T) {
	m := newTestManager(t)
	status, err := m.Add(HostConfig{
		Name:    "dev",
		Enabled: false,
		SSH:     SSHAuth{Host: "127.0.0.1", Port: 2222, User: "u", Auth: AuthAgent},
	}, Secret{Token: "very-secret-token", Password: "very-secret-pw", KeyPassphrase: "very-secret-pp"})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(m.List())
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"very-secret-token", "very-secret-pw", "very-secret-pp"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("status leaked %q: %s", secret, raw)
		}
	}
	if !status.HasToken || !status.HasPassword || !status.HasPassphrase {
		t.Fatalf("has_* flags = %+v", status)
	}
}

func TestStartEnabledLeavesDisabledHostsAlone(t *testing.T) {
	m := newTestManager(t)
	status, err := m.Add(HostConfig{
		Name:    "off",
		Enabled: false,
		SSH:     SSHAuth{Host: "127.0.0.1", Port: 2222, User: "u", Auth: AuthAgent},
	}, Secret{Token: "tok"})
	if err != nil {
		t.Fatal(err)
	}
	m.StartEnabled()
	if got := statusOf(t, m, status.ID); got != StateDisabled {
		t.Fatalf("state = %q, want disabled", got)
	}
}

func TestSetProjectsIsLocalAndDeduped(t *testing.T) {
	m := newTestManager(t)
	status, err := m.Add(HostConfig{
		Name:    "dev",
		Enabled: false,
		SSH:     SSHAuth{Host: "127.0.0.1", Port: 2222, User: "u", Auth: AuthAgent},
	}, Secret{Token: "tok"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := m.SetProjects(status.ID, []ProjectRef{
		{ID: " p-1 ", Name: "payments", Type: "project"},
		{ID: "p-1", Name: "dup"},
		{ID: "", Name: "blank"},
		{ID: "f-1", Name: "~/scratch", Type: "folder"},
		{ID: "p-2", Name: "", Type: "weird"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []ProjectRef{
		{ID: "p-1", Name: "payments", Type: "project"},
		{ID: "f-1", Name: "~/scratch", Type: "folder"},
		{ID: "p-2", Name: "p-2", Type: "project"},
	}
	if len(got.Projects) != len(want) {
		t.Fatalf("projects = %+v", got.Projects)
	}
	for i := range want {
		if got.Projects[i] != want[i] {
			t.Fatalf("projects[%d] = %+v, want %+v", i, got.Projects[i], want[i])
		}
	}
	// The list is part of the host config, so it persists with the host and is
	// returned on a later list.
	configs := m.Configs()
	if len(configs) != 1 || len(configs[0].Projects) != len(want) {
		t.Fatalf("configs = %+v", configs)
	}
	if _, err := m.SetProjects("missing", nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	// The remote is not touched: the host stays exactly as disconnected.
	if state := statusOf(t, m, status.ID); state != StateDisabled {
		t.Fatalf("state = %q, want disabled", state)
	}
}

func TestNormalizeProjectRefsCapsTheList(t *testing.T) {
	refs := make([]ProjectRef, MaxProjectRefs+10)
	for i := range refs {
		refs[i] = ProjectRef{ID: "p-" + string(rune('a'+i%26)) + string(rune('0'+i/26))}
	}
	if got := NormalizeProjectRefs(refs); len(got) != MaxProjectRefs {
		t.Fatalf("len = %d, want %d", len(got), MaxProjectRefs)
	}
}

func newTestManager(t *testing.T) *Manager {
	t.Helper()
	m, err := NewManager(context.Background(), nil, filepath.Join(t.TempDir(), "remote_hosts.secrets.json"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	return m
}

func statusOf(t *testing.T, m *Manager, id string) State {
	t.Helper()
	st, err := m.Status(id)
	if err != nil {
		t.Fatal(err)
	}
	return st.State
}
