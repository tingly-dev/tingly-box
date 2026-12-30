package remotehost

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/tingly-dev/tingly-ssh/pkg/sshconfig"
)

// SSHConfigList is the local OpenSSH client config as the picker lists it.
type SSHConfigList struct {
	// Path is the file the list was read from (~/.ssh/config by default).
	Path     string              `json:"path"`
	Hosts    []sshconfig.Summary `json:"hosts"`
	Warnings []string            `json:"warnings,omitempty"`
}

// ListSSHConfig reads the local OpenSSH client config; an empty path means
// ~/.ssh/config. It lists the concrete aliases and resolves each for a picker;
// a host whose ProxyCommand or jump chain cannot be used carries the reason.
func ListSSHConfig(path string) (SSHConfigList, error) {
	loaded, err := sshconfig.Load(path)
	if err != nil {
		return SSHConfigList{}, err
	}
	return SSHConfigList{Path: loaded.Path, Hosts: loaded.Summaries(), Warnings: loaded.Warnings()}, nil
}

// sshResolution is one host's alias resolved to connection settings.
type sshResolution struct {
	Host string
	Port int
	User string
	// Identities are the IdentityFiles that exist, in the config's order. All
	// are offered, like ssh: a host's own key may sit after a Host * default.
	Identities []string
	Jump       *sshResolution
}

// label is user@host:port for display.
func (r *sshResolution) label() string {
	if r == nil {
		return ""
	}
	host := r.Host
	if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
		host = "[" + host + "]"
	}
	return fmt.Sprintf("%s@%s:%d", r.User, host, r.Port)
}

// resolveSSHConfig resolves a host configured by alias; nil for a manual host.
// The config is read on every connect, so an edit to ~/.ssh/config takes
// effect on the next connection without touching the saved host.
func resolveSSHConfig(cfg HostConfig) (*sshResolution, error) {
	if !cfg.UsesSSHConfig() {
		return nil, nil
	}
	loaded, err := sshconfig.Load(cfg.SSH.SSHConfigFile)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrSSHConfig, err)
	}
	resolved, err := loaded.Resolve(cfg.SSH.SSHConfigHost)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrSSHConfig, err)
	}
	out := &sshResolution{
		Host: resolved.HostName, Port: resolved.Port, User: resolved.User,
		Identities: existing(identityFiles(resolved.IdentityFiles)),
	}
	if resolved.Jump != nil {
		out.Jump = &sshResolution{
			Host: resolved.Jump.HostName, Port: resolved.Jump.Port, User: resolved.Jump.User,
			Identities: existing(identityFiles(resolved.Jump.IdentityFiles)),
		}
	}
	return out, nil
}

// defaultIdentities are the keys ssh tries when a host names no IdentityFile.
var defaultIdentities = []string{"id_rsa", "id_ecdsa", "id_ecdsa_sk", "id_ed25519", "id_ed25519_sk", "id_xmss", "id_dsa"}

// identityFiles is a host's IdentityFile list, or ssh's defaults in ~/.ssh
// when it names none: a host that works with plain `ssh alias` relying on
// ~/.ssh/id_ed25519 must work here too.
func identityFiles(files []string) []string {
	if len(files) > 0 {
		return files
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(defaultIdentities))
	for _, name := range defaultIdentities {
		out = append(out, filepath.Join(home, ".ssh", name))
	}
	return out
}

// existing keeps the IdentityFiles that are files on disk, in order.
func existing(files []string) []string {
	out := make([]string, 0, len(files))
	for _, file := range files {
		if info, err := os.Stat(file); err == nil && !info.IsDir() {
			out = append(out, file)
		}
	}
	return out
}
