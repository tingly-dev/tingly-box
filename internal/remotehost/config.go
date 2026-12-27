// Package remotehost reaches a tingly-box running on another machine over SSH
// and proxies its read-only Projects API. See .design/remote-hosts.md.
package remotehost

import (
	"fmt"
	"net"
	"strings"

	"github.com/google/uuid"
)

// SSH authentication methods a host may use.
const (
	AuthAgent    = "agent"
	AuthKey      = "key"
	AuthPassword = "password"
)

// HostConfig is one remote host as stored in config.json. Secrets are not
// here: they live in the 0600 secrets file (see SecretStore).
type HostConfig struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Enabled bool     `json:"enabled"`
	SSH     SSHAuth  `json:"ssh"`
	Remote  Endpoint `json:"remote"`
	// Projects is the subscription list: the remote projects the user chose
	// to show in the local Workspace, in the user's order. The remote is not
	// touched and nothing is mirrored; Name is the last one the remote
	// reported, so a row can still render while the host is offline.
	Projects []ProjectRef `json:"projects,omitempty"`
	// Teams is the same kind of list for the host's Teams
	// (.design/team-remote-hosts.md G4): which of them appear in this box's
	// Team section. Local state; the remote is not written.
	Teams []TeamRef `json:"teams,omitempty"`
	// TeamBaseURL is the address Team members use to reach this host's
	// model API (its /tingly/team). Optional: this box only knows the
	// host's loopback endpoint, which members cannot use.
	TeamBaseURL string `json:"team_base_url,omitempty"`
}

// TeamRef is one chosen remote Team: its id on the host, and the name and
// slug the host last reported, so a row renders while the host is offline.
type TeamRef struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Slug      string `json:"slug"`
	IsDefault bool   `json:"is_default,omitempty"`
}

// MaxTeamRefs bounds one host's chosen Teams.
const MaxTeamRefs = 100

// NormalizeTeamRefs trims, drops empty ids, keeps the first of a duplicated
// id and caps the list.
func NormalizeTeamRefs(refs []TeamRef) []TeamRef {
	out := make([]TeamRef, 0, len(refs))
	seen := make(map[string]struct{}, len(refs))
	for _, ref := range refs {
		ref.ID = strings.TrimSpace(ref.ID)
		if ref.ID == "" {
			continue
		}
		if _, dup := seen[ref.ID]; dup {
			continue
		}
		seen[ref.ID] = struct{}{}
		ref.Name = strings.TrimSpace(ref.Name)
		ref.Slug = strings.TrimSpace(ref.Slug)
		if ref.Name == "" {
			ref.Name = ref.ID
		}
		out = append(out, ref)
		if len(out) == MaxTeamRefs {
			break
		}
	}
	return out
}

// ProjectRef is one chosen remote project. Type is "project" or "folder";
// a folder's Path (on the remote) is where its page opens.
type ProjectRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type,omitempty"`
	Path string `json:"path,omitempty"`
}

// MaxProjectRefs bounds one host's subscription list.
const MaxProjectRefs = 200

// NormalizeProjectRefs trims, drops empty ids, keeps the first of a duplicated
// id, defaults the type and caps the list.
func NormalizeProjectRefs(refs []ProjectRef) []ProjectRef {
	out := make([]ProjectRef, 0, len(refs))
	seen := make(map[string]struct{}, len(refs))
	for _, ref := range refs {
		ref.ID = strings.TrimSpace(ref.ID)
		if ref.ID == "" {
			continue
		}
		if _, dup := seen[ref.ID]; dup {
			continue
		}
		seen[ref.ID] = struct{}{}
		ref.Name = strings.TrimSpace(ref.Name)
		if ref.Name == "" {
			ref.Name = ref.ID
		}
		if ref.Type != "folder" {
			ref.Type = "project"
			ref.Path = ""
		}
		ref.Path = strings.TrimSpace(ref.Path)
		out = append(out, ref)
		if len(out) == MaxProjectRefs {
			break
		}
	}
	return out
}

// SSHAuth is how to reach sshd on the remote machine.
type SSHAuth struct {
	Host string `json:"host"`
	Port int    `json:"port"`
	User string `json:"user"`
	Auth string `json:"auth"`
	// IdentityFile is read at connect time for auth "key"; it is never copied.
	IdentityFile string `json:"identity_file,omitempty"`
	// KnownHostsFile is optional; the trusted fingerprint in the secrets file
	// is the fallback trust anchor.
	KnownHostsFile string `json:"known_hosts_file,omitempty"`
	// SSHConfigHost picks a Host alias from the local OpenSSH client config:
	// its HostName, User, Port, IdentityFile and ProxyJump (one hop) are
	// resolved at connect time, so edits to ~/.ssh/config apply on reconnect.
	// With an alias, Host, User and Port may be left empty.
	SSHConfigHost string `json:"ssh_config_host,omitempty"`
	// SSHConfigFile overrides the client config path (default ~/.ssh/config).
	SSHConfigFile string `json:"ssh_config_file,omitempty"`
	// ProxyURL reaches sshd through a SOCKS5 proxy: socks5://[user@]host[:port]
	// (port 1080 by default). It carries the first hop: the jump host when the
	// alias has a ProxyJump. The SSH host name is resolved by the proxy. The
	// password is never here: it lives in the secrets file (Secret.ProxyPassword).
	ProxyURL string `json:"proxy_url,omitempty"`
}

// UsesSSHConfig reports whether the host is configured by alias rather than
// by explicit host/port/user.
func (h HostConfig) UsesSSHConfig() bool { return strings.TrimSpace(h.SSH.SSHConfigHost) != "" }

// Endpoint is the remote tingly-box address, reached through the SSH session.
type Endpoint struct {
	Scheme   string `json:"scheme,omitempty"`
	Endpoint string `json:"endpoint,omitempty"`
}

// Normalize fills defaults in place.
func (h *HostConfig) Normalize() {
	if strings.TrimSpace(h.ID) == "" {
		h.ID = uuid.NewString()
	}
	h.Name = strings.TrimSpace(h.Name)
	h.SSH.SSHConfigHost = strings.TrimSpace(h.SSH.SSHConfigHost)
	h.SSH.SSHConfigFile = strings.TrimSpace(h.SSH.SSHConfigFile)
	h.SSH.ProxyURL = strings.TrimSpace(h.SSH.ProxyURL)
	if h.Name == "" {
		h.Name = h.SSH.Host
		if h.Name == "" {
			h.Name = h.SSH.SSHConfigHost
		}
	}
	if h.SSH.Port == 0 && h.SSH.SSHConfigHost == "" {
		h.SSH.Port = 22
	}
	if h.SSH.Auth == "" {
		h.SSH.Auth = AuthAgent
	}
	if h.Remote.Scheme == "" {
		h.Remote.Scheme = "http"
	}
	if h.Remote.Endpoint == "" {
		h.Remote.Endpoint = "127.0.0.1:12580"
	}
}

// Validate checks the non-secret fields. Normalize should run first.
func (h HostConfig) Validate() error {
	// The id stands before IDSep in every id the UI sees from this host.
	if h.ID != "" && !ValidHostID(h.ID) {
		return fmt.Errorf("host id %q: use letters, digits, '-' and '_'", h.ID)
	}
	alias := h.UsesSSHConfig()
	if !alias {
		if strings.TrimSpace(h.SSH.Host) == "" {
			return fmt.Errorf("ssh host or ssh_config_host is required")
		}
		if strings.TrimSpace(h.SSH.User) == "" {
			return fmt.Errorf("ssh user is required")
		}
	}
	if h.SSH.Port < 0 || h.SSH.Port > 65535 {
		return fmt.Errorf("ssh port must be between 1 and 65535")
	}
	if !alias && h.SSH.Port < 1 {
		return fmt.Errorf("ssh port must be between 1 and 65535")
	}
	switch h.SSH.Auth {
	case AuthAgent, AuthPassword:
	case AuthKey:
		// With an alias the IdentityFile may come from the ssh config.
		if !alias && strings.TrimSpace(h.SSH.IdentityFile) == "" {
			return fmt.Errorf("identity_file is required for key auth")
		}
	default:
		return fmt.Errorf("unknown ssh auth %q (want agent, key or password)", h.SSH.Auth)
	}
	if err := validateProxyURL(h.SSH.ProxyURL); err != nil {
		return err
	}
	if h.Remote.Scheme != "http" {
		return fmt.Errorf("remote scheme must be http (reached through SSH)")
	}
	if _, _, err := net.SplitHostPort(h.Remote.Endpoint); err != nil {
		return fmt.Errorf("remote endpoint must be host:port: %w", err)
	}
	return nil
}

// SSHAddress is user@host:port for display; a configured alias names itself.
func (h HostConfig) SSHAddress() string {
	if h.UsesSSHConfig() {
		return h.SSH.SSHConfigHost
	}
	return fmt.Sprintf("%s@%s", h.SSH.User, net.JoinHostPort(h.SSH.Host, fmt.Sprint(h.SSH.Port)))
}

// BaseURL is the remote tingly-box origin.
func (h HostConfig) BaseURL() string {
	return h.Remote.Scheme + "://" + h.Remote.Endpoint
}
