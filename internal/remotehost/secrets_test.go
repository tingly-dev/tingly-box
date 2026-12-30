package remotehost

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSecretStoreRoundTripAt0600(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "remote_hosts.secrets.json")
	s, err := NewSecretStore(path)
	if err != nil {
		t.Fatal(err)
	}
	want := Secret{Token: "tb-user-x", Password: "pw", KeyPassphrase: "pp", TrustedFingerprint: "SHA256:abc"}
	if err := s.Set("dev", want); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("mode = %04o, want 0600", got)
	}
	again, err := NewSecretStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := again.Get("dev"); got != want {
		t.Fatalf("secret = %+v, want %+v", got, want)
	}
	if err := again.Delete("dev"); err != nil {
		t.Fatal(err)
	}
	if got := again.Get("dev"); !got.Empty() {
		t.Fatalf("secret survived delete: %+v", got)
	}
}

func TestSecretStoreRefusesPermissiveMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "remote_hosts.secrets.json")
	if err := os.WriteFile(path, []byte(`{"hosts":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := NewSecretStore(path); err == nil {
		t.Fatal("want an error for a 0644 secrets file")
	}
}

func TestSecretStoreMissingFileIsEmpty(t *testing.T) {
	s, err := NewSecretStore(filepath.Join(t.TempDir(), "missing.json"))
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Get("dev"); !got.Empty() {
		t.Fatalf("got %+v", got)
	}
}
