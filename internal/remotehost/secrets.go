package remotehost

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// Secret is everything about a remote host that must not be public. It is
// stored in remote_hosts.secrets.json (0600), never in config.json, never
// returned by an API and never logged.
type Secret struct {
	Token              string `json:"token,omitempty"`
	KeyPassphrase      string `json:"key_passphrase,omitempty"`
	Password           string `json:"password,omitempty"`
	TrustedFingerprint string `json:"trusted_fingerprint,omitempty"`
	// ProxyPassword is the SOCKS5 password for SSHAuth.ProxyURL's user.
	ProxyPassword string `json:"proxy_password,omitempty"`
}

// Empty reports whether nothing is stored for the host.
func (s Secret) Empty() bool { return s == Secret{} }

type secretsFile struct {
	Hosts map[string]Secret `json:"hosts"`
}

// SecretStore is the reloadable 0600 secrets file.
type SecretStore struct {
	path string
	mu   sync.RWMutex
	data secretsFile
}

// NewSecretStore opens path, creating an empty store when the file does not
// exist. A file that others can read or write is refused: it holds tokens and
// passwords.
func NewSecretStore(path string) (*SecretStore, error) {
	s := &SecretStore{path: path, data: secretsFile{Hosts: map[string]Secret{}}}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *SecretStore) load() error {
	info, err := os.Stat(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("remote host secrets %s: %w", s.path, err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("remote host secrets %s has mode %04o, want 0600", s.path, info.Mode().Perm())
	}
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return fmt.Errorf("remote host secrets %s: %w", s.path, err)
	}
	var data secretsFile
	if err := json.Unmarshal(raw, &data); err != nil {
		return fmt.Errorf("remote host secrets %s: %w", s.path, err)
	}
	if data.Hosts == nil {
		data.Hosts = map[string]Secret{}
	}
	s.data = data
	return nil
}

// Get returns the stored secret for a host (a copy).
func (s *SecretStore) Get(id string) Secret {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.data.Hosts[id]
}

// Set stores the secret for a host and persists the file atomically at 0600.
func (s *SecretStore) Set(id string, sec Secret) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.data.Hosts == nil {
		s.data.Hosts = map[string]Secret{}
	}
	s.data.Hosts[id] = sec
	return s.saveLocked()
}

// Delete removes a host's secret and persists the file.
func (s *SecretStore) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.data.Hosts[id]; !ok {
		return nil
	}
	delete(s.data.Hosts, id)
	return s.saveLocked()
}

func (s *SecretStore) saveLocked() error {
	if s.path == "" {
		return fmt.Errorf("remote host secrets path is empty")
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return fmt.Errorf("remote host secrets dir: %w", err)
	}
	data, err := json.MarshalIndent(s.data, "", "    ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(s.path), ".remote-hosts-secrets-*")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(name, s.path)
}
