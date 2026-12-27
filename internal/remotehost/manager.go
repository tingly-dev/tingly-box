package remotehost

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/tingly-dev/tingly-ssh/pkg/sshclient"
)

// State is a remote host's connection state.
type State string

const (
	StateDisabled       State = "disabled"
	StateIdle           State = "idle"
	StateConnecting     State = "connecting"
	StateOnline         State = "online"
	StateReconnecting   State = "reconnecting"
	StateNeedsTrust     State = "needs_trust"
	StateAuthFailed     State = "auth_failed"
	StateHostKeyChanged State = "host_key_changed"
	StateError          State = "error"
)

// MaxProxyBody caps one proxied request body (an upload is the largest).
const MaxProxyBody = 256 << 20

var (
	// ErrNotFound is an unknown host id.
	ErrNotFound = errors.New("remote host not found")
	// ErrDuplicate is an id already in use.
	ErrDuplicate = errors.New("remote host id already exists")
	// ErrNotOnline is a proxy request for a host that is not connected.
	ErrNotOnline = errors.New("remote host is not connected")
	// ErrTokenRejected means the remote tingly-box refused the user token.
	ErrTokenRejected = errors.New("remote user token was rejected")
	// ErrProjectsOff means Projects is switched off on the remote host.
	ErrProjectsOff = errors.New("Projects is off on the remote host")
	// ErrBodyTooLarge is a proxied request body over MaxProxyBody.
	ErrBodyTooLarge = fmt.Errorf("request body over %d MiB", MaxProxyBody>>20)
	// ErrSSHConfig means the local ssh config cannot describe this host
	// (unknown alias, ProxyCommand, more than one jump). It is fatal until
	// the config or the host is edited.
	ErrSSHConfig = errors.New("ssh config")
)

// Status is one host as the API and UI see it. It never carries a secret.
type RemoteHostStatus struct {
	ID                 string `json:"id"`
	Name               string `json:"name"`
	Enabled            bool   `json:"enabled"`
	State              State  `json:"state"`
	Error              string `json:"error,omitempty"`
	Fingerprint        string `json:"fingerprint,omitempty"`
	TrustedFingerprint string `json:"trusted_fingerprint,omitempty"`
	Version            string `json:"version,omitempty"`
	SSH                string `json:"ssh"`
	Remote             string `json:"remote"`
	// The non-secret connection fields, for the edit form.
	SSHHost        string `json:"ssh_host"`
	SSHPort        int    `json:"ssh_port"`
	SSHUser        string `json:"ssh_user"`
	SSHAuth        string `json:"ssh_auth"`
	IdentityFile   string `json:"identity_file,omitempty"`
	KnownHostsFile string `json:"known_hosts_file,omitempty"`
	SSHConfigHost  string `json:"ssh_config_host,omitempty"`
	SSHConfigFile  string `json:"ssh_config_file,omitempty"`
	// ProxyURL is the SOCKS5 proxy without its password (see HasProxyPassword).
	ProxyURL string `json:"proxy_url,omitempty"`
	Endpoint string `json:"endpoint"`
	// Resolved and Jump are the alias's effective target and jump host once a
	// connection has resolved them ("user@host:port").
	Resolved      string `json:"resolved,omitempty"`
	Jump          string `json:"jump,omitempty"`
	HasToken      bool   `json:"has_token"`
	HasPassword   bool   `json:"has_password"`
	HasPassphrase bool   `json:"has_passphrase"`
	// HasProxyPassword reports a stored SOCKS5 proxy password.
	HasProxyPassword bool `json:"has_proxy_password"`
	// Projects is the local subscription list (HostConfig.Projects).
	Projects []ProjectRef `json:"projects"`
	// Teams is the chosen Teams (HostConfig.Teams).
	Teams []TeamRef `json:"teams"`
	// TeamBaseURL is where Team members reach the host (HostConfig.TeamBaseURL).
	TeamBaseURL string `json:"team_base_url,omitempty"`
}

// TestResult is what a Test connection call found.
type RemoteHostTestResult struct {
	State              State  `json:"state"`
	Fingerprint        string `json:"fingerprint,omitempty"`
	TrustedFingerprint string `json:"trusted_fingerprint,omitempty"`
	FingerprintMatches bool   `json:"fingerprint_matches"`
	Version            string `json:"version,omitempty"`
	Error              string `json:"error,omitempty"`
	ProjectCount       int    `json:"project_count,omitempty"`
}

// Manager owns every configured remote host and its connection.
type Manager struct {
	ctx    context.Context
	cancel context.CancelFunc

	secrets *SecretStore

	mu    sync.RWMutex
	hosts map[string]*host
	order []string
	subs  map[chan RemoteHostStatus]struct{}
}

// NewManager loads the hosts without opening tunnels. A bad secrets file
// fails closed: the caller should log and leave Remote unavailable until it is
// fixed.
func NewManager(parent context.Context, configs []HostConfig, secretsPath string) (*Manager, error) {
	secrets, err := NewSecretStore(secretsPath)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(parent)
	m := &Manager{
		ctx:     ctx,
		cancel:  cancel,
		secrets: secrets,
		hosts:   map[string]*host{},
		subs:    map[chan RemoteHostStatus]struct{}{},
	}
	for _, cfg := range configs {
		cfg.Normalize()
		if _, ok := m.hosts[cfg.ID]; ok {
			continue
		}
		h := newHost(m, cfg)
		m.hosts[cfg.ID] = h
		m.order = append(m.order, cfg.ID)
	}
	return m, nil
}

// Close stops every connection and subscriber.
func (m *Manager) Close() {
	m.cancel()
	m.mu.Lock()
	hosts := make([]*host, 0, len(m.hosts))
	for _, h := range m.hosts {
		hosts = append(hosts, h)
	}
	for ch := range m.subs {
		delete(m.subs, ch)
	}
	m.mu.Unlock()
	for _, h := range hosts {
		h.close()
	}
}

// Configs returns the non-secret host configs in list order.
func (m *Manager) Configs() []HostConfig {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]HostConfig, 0, len(m.order))
	for _, id := range m.order {
		out = append(out, m.hosts[id].cfg)
	}
	return out
}

// List returns every host's status.
func (m *Manager) List() []RemoteHostStatus {
	m.mu.RLock()
	hosts := make([]*host, 0, len(m.order))
	for _, id := range m.order {
		hosts = append(hosts, m.hosts[id])
	}
	m.mu.RUnlock()
	out := make([]RemoteHostStatus, 0, len(hosts))
	for _, h := range hosts {
		out = append(out, h.status())
	}
	return out
}

// Status returns one host's status.
func (m *Manager) Status(id string) (RemoteHostStatus, error) {
	h, ok := m.get(id)
	if !ok {
		return RemoteHostStatus{}, ErrNotFound
	}
	return h.status(), nil
}

// HostConfig returns one host's non-secret config.
func (m *Manager) HostConfig(id string) (HostConfig, error) {
	h, ok := m.get(id)
	if !ok {
		return HostConfig{}, ErrNotFound
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.cfg, nil
}

// Secret returns a host's stored secret (for merging an update; never expose
// it in a response).
func (m *Manager) Secret(id string) Secret { return m.secrets.Get(id) }

func (m *Manager) get(id string) (*host, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	h, ok := m.hosts[id]
	return h, ok
}

// Add stores the secret, creates an idle or disabled host.
func (m *Manager) Add(cfg HostConfig, sec Secret) (RemoteHostStatus, error) {
	cfg.Normalize()
	if err := cfg.Validate(); err != nil {
		return RemoteHostStatus{}, err
	}
	m.mu.Lock()
	if _, ok := m.hosts[cfg.ID]; ok {
		m.mu.Unlock()
		return RemoteHostStatus{}, ErrDuplicate
	}
	if err := m.secrets.Set(cfg.ID, sec); err != nil {
		m.mu.Unlock()
		return RemoteHostStatus{}, err
	}
	h := newHost(m, cfg)
	m.hosts[cfg.ID] = h
	m.order = append(m.order, cfg.ID)
	m.mu.Unlock()
	m.broadcast()
	return h.status(), nil
}

// Update replaces a host's config and secret (the caller merges untouched
// secret fields) and drops the old connection.
func (m *Manager) Update(cfg HostConfig, sec Secret) (RemoteHostStatus, error) {
	cfg.Normalize()
	if err := cfg.Validate(); err != nil {
		return RemoteHostStatus{}, err
	}
	m.mu.Lock()
	h, ok := m.hosts[cfg.ID]
	if !ok {
		m.mu.Unlock()
		return RemoteHostStatus{}, ErrNotFound
	}
	if err := m.secrets.Set(cfg.ID, sec); err != nil {
		m.mu.Unlock()
		return RemoteHostStatus{}, err
	}
	m.mu.Unlock()
	h.replace(cfg)
	return h.status(), nil
}

// Remove stops a host and deletes its secret.
func (m *Manager) Remove(id string) error {
	m.mu.Lock()
	h, ok := m.hosts[id]
	if !ok {
		m.mu.Unlock()
		return ErrNotFound
	}
	delete(m.hosts, id)
	for i, v := range m.order {
		if v == id {
			m.order = append(m.order[:i], m.order[i+1:]...)
			break
		}
	}
	m.mu.Unlock()
	h.close()
	return m.secrets.Delete(id)
}

// Trust pins the fingerprint the user confirmed and reconnects.
func (m *Manager) Trust(id, fingerprint string) (RemoteHostStatus, error) {
	h, ok := m.get(id)
	if !ok {
		return RemoteHostStatus{}, ErrNotFound
	}
	sec := m.secrets.Get(id)
	sec.TrustedFingerprint = fingerprint
	if err := m.secrets.Set(id, sec); err != nil {
		return RemoteHostStatus{}, err
	}
	h.start(true)
	return h.status(), nil
}

// SetProjects replaces the projects the user chose to show for a host. The
// remote is not touched: this is local state, saved with the host config.
func (m *Manager) SetProjects(id string, refs []ProjectRef) (RemoteHostStatus, error) {
	h, ok := m.get(id)
	if !ok {
		return RemoteHostStatus{}, ErrNotFound
	}
	refs = NormalizeProjectRefs(refs)
	h.mu.Lock()
	h.cfg.Projects = refs
	h.mu.Unlock()
	m.broadcast()
	return h.status(), nil
}

// SetTeams replaces the Teams the user chose to show for a host. Like
// SetProjects it is local state only.
func (m *Manager) SetTeams(id string, refs []TeamRef) (RemoteHostStatus, error) {
	h, ok := m.get(id)
	if !ok {
		return RemoteHostStatus{}, ErrNotFound
	}
	refs = NormalizeTeamRefs(refs)
	h.mu.Lock()
	h.cfg.Teams = refs
	h.mu.Unlock()
	m.broadcast()
	return h.status(), nil
}

// Connect starts a host now.
func (m *Manager) Connect(id string) (RemoteHostStatus, error) {
	h, ok := m.get(id)
	if !ok {
		return RemoteHostStatus{}, ErrNotFound
	}
	h.start(true)
	return h.status(), nil
}

// Disconnect stops a host until it is connected again.
func (m *Manager) Disconnect(id string) (RemoteHostStatus, error) {
	h, ok := m.get(id)
	if !ok {
		return RemoteHostStatus{}, ErrNotFound
	}
	h.stop(StateIdle, "disconnected")
	return h.status(), nil
}

// Test checks a host before it is saved: its host key, then (when trusted) its
// authentication, health and Projects API.
func (m *Manager) Test(ctx context.Context, cfg HostConfig, sec Secret) (RemoteHostTestResult, error) {
	cfg.Normalize()
	if err := cfg.Validate(); err != nil {
		return RemoteHostTestResult{}, err
	}
	// The alias, its keys and its jump host are resolved first: a target that
	// only exists in the config has no address of its own, and one behind a
	// jump is only inspectable through it.
	base, _, err := sshConfig(cfg, sec)
	if err != nil {
		return RemoteHostTestResult{State: StateError, Error: err.Error()}, nil
	}
	fingerprint, err := sshclient.InspectHostKey(ctx, base)
	if err != nil {
		return RemoteHostTestResult{State: StateError, Error: err.Error()}, nil
	}
	res := RemoteHostTestResult{
		Fingerprint:        fingerprint,
		TrustedFingerprint: sec.TrustedFingerprint,
		FingerprintMatches: sec.TrustedFingerprint != "" && strings.EqualFold(sec.TrustedFingerprint, fingerprint),
	}
	if sec.TrustedFingerprint != "" && !res.FingerprintMatches {
		res.State = StateHostKeyChanged
		res.Error = fmt.Sprintf("host key changed: got %s, trusted %s", fingerprint, sec.TrustedFingerprint)
		return res, nil
	}
	if sec.TrustedFingerprint == "" && cfg.SSH.KnownHostsFile == "" {
		res.State = StateNeedsTrust
		return res, nil
	}
	client, httpc, version, key, _, err := dial(ctx, cfg, sec, nil)
	if err != nil {
		res.State, res.Error = classify(err, key)
		return res, nil
	}
	defer client.Disconnect()
	defer httpc.CloseIdleConnections()
	count, err := remoteProjectCount(ctx, httpc, cfg, sec.Token)
	if err != nil && !(errors.Is(err, ErrProjectsOff) && remoteHasTeams(ctx, httpc, cfg, sec.Token)) {
		res.State, res.Error = classify(err, nil)
		return res, nil
	}
	res.State = StateOnline
	res.Version = version
	res.ProjectCount = count
	return res, nil
}

// Proxy forwards one request to the host's Projects API at remotePath (the
// remote's own `/api/v1/…` path). The handler enforces which paths; this
// streams the body both ways.
func (m *Manager) Proxy(w http.ResponseWriter, r *http.Request, id, remotePath string) error {
	h, ok := m.get(id)
	if !ok {
		return ErrNotFound
	}
	return h.proxy(w, r, remotePath)
}

// Subscribe returns a channel of status changes and its leave function.
func (m *Manager) Subscribe() (<-chan RemoteHostStatus, func()) {
	ch := make(chan RemoteHostStatus, 16)
	m.mu.Lock()
	m.subs[ch] = struct{}{}
	m.mu.Unlock()
	return ch, func() {
		m.mu.Lock()
		delete(m.subs, ch)
		m.mu.Unlock()
	}
}

func (m *Manager) broadcast() {
	statuses := m.List()
	m.mu.RLock()
	subs := make([]chan RemoteHostStatus, 0, len(m.subs))
	for ch := range m.subs {
		subs = append(subs, ch)
	}
	m.mu.RUnlock()
	for _, st := range statuses {
		for _, ch := range subs {
			select {
			case ch <- st:
			default:
			}
		}
	}
}

// host is one remote host's connection.
type host struct {
	mgr *Manager

	mu       sync.RWMutex
	cfg      HostConfig
	state    State
	lastErr  string
	seenFP   string
	trusted  string
	version  string
	resolved string
	jump     string
	client   *sshclient.Client
	httpc    *http.Client
	runStop  context.CancelFunc
	ready    chan struct{}
	idle     *time.Timer
	active   int
	fatal    bool
	closed   bool
}

func newHost(m *Manager, cfg HostConfig) *host {
	h := &host{mgr: m, cfg: cfg, state: StateIdle}
	if !cfg.Enabled {
		h.state = StateDisabled
	}
	h.trusted = m.secrets.Get(cfg.ID).TrustedFingerprint
	return h
}

func (h *host) status() RemoteHostStatus {
	h.mu.RLock()
	defer h.mu.RUnlock()
	sec := h.mgr.secrets.Get(h.cfg.ID)
	return RemoteHostStatus{
		ID:                 h.cfg.ID,
		Name:               h.cfg.Name,
		Enabled:            h.cfg.Enabled,
		State:              h.state,
		Error:              h.lastErr,
		Fingerprint:        h.seenFP,
		TrustedFingerprint: sec.TrustedFingerprint,
		Version:            h.version,
		SSH:                h.cfg.SSHAddress(),
		Remote:             h.cfg.BaseURL(),
		SSHHost:            h.cfg.SSH.Host,
		SSHPort:            h.cfg.SSH.Port,
		SSHUser:            h.cfg.SSH.User,
		SSHAuth:            h.cfg.SSH.Auth,
		IdentityFile:       h.cfg.SSH.IdentityFile,
		KnownHostsFile:     h.cfg.SSH.KnownHostsFile,
		SSHConfigHost:      h.cfg.SSH.SSHConfigHost,
		SSHConfigFile:      h.cfg.SSH.SSHConfigFile,
		ProxyURL:           h.cfg.SSH.ProxyURL,
		Endpoint:           h.cfg.Remote.Endpoint,
		Resolved:           h.resolved,
		Jump:               h.jump,
		HasToken:           sec.Token != "",
		HasPassword:        sec.Password != "",
		HasPassphrase:      sec.KeyPassphrase != "",
		HasProxyPassword:   sec.ProxyPassword != "",
		Projects:           append([]ProjectRef{}, h.cfg.Projects...),
		Teams:              append([]TeamRef{}, h.cfg.Teams...),
		TeamBaseURL:        h.cfg.TeamBaseURL,
	}
}

const idleTimeout = 15 * time.Minute

// Access waits for a single shared dial. Only foreground requests acquire
// a lease. Polls and event streams use RoundTrip directly.
func (m *Manager) Access(ctx context.Context, id string) (func(), error) {
	h, ok := m.get(id)
	if !ok {
		return nil, ErrNotFound
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := m.ctx.Err(); err != nil {
		return nil, err
	}
	ready := h.start(false)
	if ready != nil {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-m.ctx.Done():
			return nil, m.ctx.Err()
		case <-ready:
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.state != StateOnline || h.closed {
		return nil, ErrNotOnline
	}
	h.active++
	if h.idle != nil {
		h.idle.Stop()
		h.idle = nil
	}
	session := h.httpc
	return func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.httpc == session {
			h.active--
			if h.active == 0 {
				h.armIdleLocked()
			}
		}
	}, nil
}

func (h *host) armIdleLocked() {
	if h.idle != nil {
		h.idle.Stop()
	}
	var timer *time.Timer
	timer = time.AfterFunc(idleTimeout, func() {
		h.mu.Lock()
		if h.idle != timer {
			h.mu.Unlock()
			return
		}
		h.stopLocked(StateIdle, "")
	})
	h.idle = timer
}

// Explicit Connect and Trust can retry a permanent error. A new access
// retries a transient failure, never a background retry loop.
func (h *host) start(explicit bool) <-chan struct{} {
	h.mu.Lock()
	if h.closed || h.mgr.ctx.Err() != nil || (!explicit && (!h.cfg.Enabled || h.fatal)) {
		h.mu.Unlock()
		return nil
	}
	if h.state == StateOnline {
		if explicit && h.active == 0 {
			h.armIdleLocked()
		}
		h.mu.Unlock()
		return nil
	}
	if h.ready != nil {
		ready := h.ready
		h.mu.Unlock()
		return ready
	}
	ctx, cancel := context.WithCancel(h.mgr.ctx)
	ready := make(chan struct{})
	h.ready, h.runStop = ready, cancel
	h.state, h.lastErr, h.fatal = StateConnecting, "", false
	cfg := h.cfg
	h.mu.Unlock()
	h.mgr.broadcast()
	go h.connect(ctx, cfg)
	return ready
}

func (h *host) stop(state State, msg string) {
	h.mu.Lock()
	h.stopLocked(state, msg)
}

// stopLocked detaches the session atomically and releases h.mu before I/O.
func (h *host) stopLocked(state State, msg string) {
	if h.runStop != nil {
		h.runStop()
		close(h.ready)
		h.ready, h.runStop = nil, nil
	}
	if h.idle != nil {
		h.idle.Stop()
		h.idle = nil
	}
	client, httpc := h.client, h.httpc
	h.client, h.httpc = nil, nil
	h.active, h.fatal = 0, false
	h.state, h.lastErr = state, msg
	h.mu.Unlock()
	if client != nil {
		client.Disconnect()
	}
	if httpc != nil {
		httpc.CloseIdleConnections()
	}
	h.mgr.broadcast()
}

func (h *host) close() {
	h.mu.Lock()
	h.closed = true
	h.stopLocked(StateDisabled, "")
}

func (h *host) replace(cfg HostConfig) {
	h.mu.Lock()
	h.cfg = cfg
	h.trusted = h.mgr.secrets.Get(cfg.ID).TrustedFingerprint
	state := StateIdle
	if !cfg.Enabled {
		state = StateDisabled
	}
	h.stopLocked(state, "")
}

func (h *host) connect(ctx context.Context, cfg HostConfig) {
	sec := h.mgr.secrets.Get(cfg.ID)
	client, httpc, version, key, resolved, err := dial(ctx, cfg, sec, h.lost)

	h.mu.Lock()
	// Disconnect or an edit may have already woken our waiters and
	// started a different dial. Never publish this one's late result.
	if ctx.Err() != nil {
		h.mu.Unlock()
		if client != nil {
			client.Disconnect()
			httpc.CloseIdleConnections()
		}
		return
	}
	h.runStop()
	close(h.ready)
	h.ready, h.runStop = nil, nil
	if key != nil && key.seen != "" {
		h.seenFP = key.seen
	}
	if err != nil {
		h.fatal = !retryable(err)
		h.state, h.lastErr = classify(err, key)
	} else {
		h.client, h.httpc, h.version = client, httpc, version
		if resolved != nil {
			h.resolved = resolved.label()
			if resolved.Jump != nil {
				h.jump = resolved.Jump.label()
			}
		}
		h.state, h.lastErr = StateOnline, ""
		h.armIdleLocked()
	}
	h.mu.Unlock()
	h.mgr.broadcast()
}

// lost is a connection's loss: client's own (keepalive, server gone) or a
// proxied request that found it dead. A loss is acted on only for the
// connection in use: a late report from one already replaced (an old
// client's monitor, requests that failed with it) must not tear down the new
// one. Only a new access should start another connection.
func (h *host) lost(client *sshclient.Client, reason string) {
	h.mu.Lock()
	if h.closed || client == nil || h.client != client {
		h.mu.Unlock()
		return
	}
	h.stopLocked(StateIdle, reason)
}

// lossListener reports one client's loss, so the host can tell it apart.
type lossListener struct {
	client *sshclient.Client
	onLost func(*sshclient.Client, string)
}

func (l lossListener) OnConnectionLost(reason string) { l.onLost(l.client, reason) }

func (h *host) proxy(w http.ResponseWriter, r *http.Request, remotePath string) error {
	var body io.Reader
	if r.Body != nil && r.Method != http.MethodGet {
		// Uploads (attachments, library files) are the largest bodies.
		body = http.MaxBytesReader(w, r.Body, MaxProxyBody)
	}
	resp, err := h.roundTrip(r.Context(), r.Method, remotePath, r.URL.RawQuery, r.Header, body, r.ContentLength)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return CopyResponse(w, resp)
}

// CopyResponse writes a remote response to w: status, the headers a page
// reads, and the body, an event stream flushed as it comes.
func CopyResponse(w http.ResponseWriter, resp *http.Response) error {
	for _, name := range []string{"Content-Type", "Content-Disposition", "Content-Length", "Content-Range", "Accept-Ranges", "X-Content-Type-Options", "Cache-Control", "ETag", "Last-Modified"} {
		if v := resp.Header.Get(name); v != "" {
			w.Header().Set(name, v)
		}
	}
	stream := strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream")
	if stream {
		w.Header().Set("X-Accel-Buffering", "no")
	}
	w.WriteHeader(resp.StatusCode)
	if stream {
		flusher, _ := w.(http.Flusher)
		buf := make([]byte, 32*1024)
		for {
			n, readErr := resp.Body.Read(buf)
			if n > 0 {
				if _, writeErr := w.Write(buf[:n]); writeErr != nil {
					return writeErr
				}
				if flusher != nil {
					flusher.Flush()
				}
			}
			if readErr != nil {
				return nil
			}
		}
	}
	_, err := io.Copy(w, resp.Body)
	return err
}

// DialProjectEvents is passive: use the open tunnel and the remote token,
// never the browser's credentials. Don't recursively aggregate other hosts.
func (m *Manager) DialProjectEvents(ctx context.Context, id string) (*websocket.Conn, error) {
	h, ok := m.get(id)
	if !ok {
		return nil, ErrNotFound
	}
	h.mu.RLock()
	client, cfg, online := h.httpc, h.cfg, !h.closed && h.state == StateOnline
	h.mu.RUnlock()
	if !online || client == nil {
		return nil, ErrNotOnline
	}
	headers := make(http.Header)
	if token := m.secrets.Get(id).Token; token != "" {
		headers.Set("Authorization", "Bearer "+token)
	}
	dial, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(dial, cfg.BaseURL()+"/api/v1/projects/events?local=true",
		&websocket.DialOptions{HTTPClient: client, HTTPHeader: headers})
	return conn, err
}

// RoundTrip sends one request to a host's tingly-box at remotePath (its own
// `/api/v1/…` path) with the remote token, and returns the response for the
// caller to read and close. Only the request headers the Projects API reads
// are passed on. Callers check the path; this only transports.
func (m *Manager) RoundTrip(ctx context.Context, id, method, remotePath, rawQuery string, header http.Header, body io.Reader, contentLength int64) (*http.Response, error) {
	h, ok := m.get(id)
	if !ok {
		return nil, ErrNotFound
	}
	return h.roundTrip(ctx, method, remotePath, rawQuery, header, body, contentLength)
}

func (h *host) roundTrip(ctx context.Context, method, remotePath, rawQuery string, header http.Header, body io.Reader, contentLength int64) (*http.Response, error) {
	h.mu.RLock()
	state := h.state
	httpc := h.httpc
	client := h.client
	closed := h.closed
	cfg := h.cfg
	h.mu.RUnlock()
	if closed {
		return nil, ErrNotFound
	}
	if state != StateOnline || httpc == nil {
		return nil, ErrNotOnline
	}
	sec := h.mgr.secrets.Get(cfg.ID)

	url := cfg.BaseURL() + remotePath
	if rawQuery != "" {
		url += "?" + rawQuery
	}
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.ContentLength = contentLength
	}
	if sec.Token != "" {
		req.Header.Set("Authorization", "Bearer "+sec.Token)
	}
	// Only what the Projects API reads; never the browser's cookies or this
	// box's own Authorization.
	for _, name := range []string{"Accept", "Content-Type", "Last-Event-ID", "If-None-Match", "If-Modified-Since", "Range", "If-Range"} {
		if v := header.Get(name); v != "" {
			req.Header.Set(name, v)
		}
	}
	resp, err := httpc.Do(req)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return nil, ErrBodyTooLarge
		}
		// A request that fails here may have reached the remote: a write is
		// not retried, the page shows the error and its state on the next read.
		// One failed request (the remote tingly-box slow or restarting) is not
		// a lost connection. Mark the host idle only if SSH is gone.
		if ctx.Err() == nil && client != nil && !client.IsConnected() {
			h.lost(client, err.Error())
		}
		return nil, err
	}
	return resp, nil
}

// hostKeyState is the HostKeyPrompt tingly-ssh calls for an unknown key.
type hostKeyState struct {
	trusted string
	seen    string
	changed bool
}

func (s *hostKeyState) ConfirmHostKey(_, fingerprint string) error {
	s.seen = fingerprint
	if s.trusted == "" {
		return fmt.Errorf("host key %s is not trusted yet", fingerprint)
	}
	if !strings.EqualFold(s.trusted, fingerprint) {
		s.changed = true
		return fmt.Errorf("host key changed: got %s, trusted %s", fingerprint, s.trusted)
	}
	return nil
}

// dial opens the SSH connection and builds the HTTP client over it, then
// checks health and the Projects API.
func dial(ctx context.Context, cfg HostConfig, sec Secret, onLost func(*sshclient.Client, string)) (*sshclient.Client, *http.Client, string, *hostKeyState, *sshResolution, error) {
	sc, resolved, err := sshConfig(cfg, sec)
	if err != nil {
		return nil, nil, "", nil, nil, err
	}
	key := &hostKeyState{trusted: sec.TrustedFingerprint}
	sc.HostKeyPrompt = key
	sc.HostKeyPolicy = sshclient.HostKeyPolicyStrict

	client := sshclient.NewClient()
	if onLost != nil {
		// Set before Connect so a drop during the first handshake is not missed.
		client.SetConnectionListener(lossListener{client: client, onLost: onLost})
	}
	done := make(chan error, 1)
	go func() { done <- client.Connect(sc) }()
	select {
	case <-ctx.Done():
		client.Disconnect()
		return nil, nil, "", key, resolved, ctx.Err()
	case err := <-done:
		if err != nil {
			return nil, nil, "", key, resolved, err
		}
	}

	transport := tunnelTransport(client, cfg.Remote.Endpoint)
	httpc := &http.Client{Transport: transport}

	version, err := remoteVersion(ctx, httpc, cfg, sec.Token)
	if err != nil {
		client.Disconnect()
		transport.CloseIdleConnections()
		return nil, nil, "", key, resolved, err
	}
	if _, err := remoteProjectCount(ctx, httpc, cfg, sec.Token); err != nil && !(errors.Is(err, ErrProjectsOff) && remoteHasTeams(ctx, httpc, cfg, sec.Token)) {
		client.Disconnect()
		transport.CloseIdleConnections()
		return nil, nil, "", key, resolved, err
	}
	return client, httpc, version, key, resolved, nil
}

func sshConfig(cfg HostConfig, sec Secret) (*sshclient.Config, *sshResolution, error) {
	resolved, err := resolveSSHConfig(cfg)
	if err != nil {
		return nil, nil, err
	}
	sc := &sshclient.Config{
		KnownHostsFile: expandHome(cfg.SSH.KnownHostsFile),
		HostKeyPolicy:  sshclient.HostKeyPolicyStrict,
	}
	if resolved != nil {
		sc.Host, sc.Port, sc.Username = resolved.Host, resolved.Port, resolved.User
	} else {
		sc.Host, sc.Port, sc.Username = cfg.SSH.Host, cfg.SSH.Port, cfg.SSH.User
	}
	switch cfg.SSH.Auth {
	case AuthAgent:
		if resolved == nil {
			sc.Agent = true
			break
		}
		// A tingly-box started from a desktop session may have no agent in its
		// environment; the config's keys still work, and with an agent ssh
		// offers both. Only ask for an agent when one is actually reachable.
		if os.Getenv("SSH_AUTH_SOCK") != "" {
			sc.Agent = true
		}
		sc.PrivateKeys = readKeys(resolved.Identities)
		if !sc.Agent && len(sc.PrivateKeys) == 0 {
			return nil, nil, fmt.Errorf("%w: no ssh-agent and no IdentityFile for %q", ErrSSHConfig, cfg.SSH.SSHConfigHost)
		}
	case AuthKey:
		if cfg.SSH.IdentityFile != "" {
			// An explicit key wins over the config's list (manual mode).
			raw, err := os.ReadFile(expandHome(cfg.SSH.IdentityFile))
			if err != nil {
				// Fatal, not retryable: a missing key does not fix itself.
				return nil, nil, &sshclient.Error{Code: sshclient.ErrAuthFailed, Message: fmt.Sprintf("read identity file: %v", err)}
			}
			sc.PrivateKey = string(raw)
			sc.Passphrase = sec.KeyPassphrase
			break
		}
		if resolved == nil {
			return nil, nil, fmt.Errorf("identity file is required for key auth")
		}
		// Like ssh: the config's keys, and the agent's when one is running
		// (a passphrase-protected key is usable only through the agent).
		sc.PrivateKeys = readKeys(resolved.Identities)
		if os.Getenv("SSH_AUTH_SOCK") != "" {
			sc.Agent = true
		}
		if !sc.Agent && len(sc.PrivateKeys) == 0 {
			return nil, nil, fmt.Errorf("%w: no IdentityFile and no ssh-agent for %q", ErrSSHConfig, cfg.SSH.SSHConfigHost)
		}
	case AuthPassword:
		sc.Password = sec.Password
	default:
		return nil, nil, fmt.Errorf("unknown ssh auth %q", cfg.SSH.Auth)
	}
	if resolved != nil && resolved.Jump != nil {
		jump, err := jumpConfig(cfg, resolved.Jump)
		if err != nil {
			return nil, nil, err
		}
		sc.Jump = jump
	}
	// The proxy is set on the target config; tingly-ssh applies it to the
	// first hop (the jump host when there is one).
	sc.ProxyURL = cfg.SSH.ProxyURL
	if proxyUser(cfg.SSH.ProxyURL) != "" {
		sc.ProxyPassword = sec.ProxyPassword
	}
	return sc, resolved, nil
}

// jumpConfig builds the hop through a ProxyJump target. The jump authenticates
// with its own IdentityFile and the ssh-agent when it is running; tb has no
// separate password for a jump host.
func jumpConfig(cfg HostConfig, jump *sshResolution) (*sshclient.Config, error) {
	out := &sshclient.Config{
		Host:     jump.Host,
		Port:     jump.Port,
		Username: jump.User,
	}
	out.PrivateKeys = readKeys(jump.Identities)
	if sock := os.Getenv("SSH_AUTH_SOCK"); sock != "" {
		out.Agent, out.AgentSocket = true, sock
	}
	if len(out.PrivateKeys) == 0 && !out.Agent {
		return nil, fmt.Errorf("%w: jump host %s needs a key or a running ssh-agent", ErrSSHConfig, jump.label())
	}
	return out, nil
}

// readKeys reads key files, in order, skipping ones that cannot be read. The
// client offers them all; an empty result means there is nothing to offer.
func readKeys(files []string) []string {
	out := make([]string, 0, len(files))
	for _, file := range files {
		if raw, err := os.ReadFile(expandHome(file)); err == nil && len(raw) > 0 {
			out = append(out, string(raw))
		}
	}
	return out
}

// tunnelTransport is the HTTP transport over one host's SSH session.
func tunnelTransport(client *sshclient.Client, endpoint string) *http.Transport {
	return &http.Transport{
		DialContext:        dialContext(client, endpoint),
		DisableCompression: true,
		ForceAttemptHTTP2:  false,
		// No response-header timeout: a slow remote call (a worktree being
		// made, a long git step) is the page's to wait for, and a timeout
		// here used to read as a lost connection. The request's context
		// bounds it; health checks bound theirs.
		IdleConnTimeout: 90 * time.Second,
		// Keep the channels a page opens at once (it reads many things in
		// parallel): each new one costs a round trip to the remote, two
		// through a jump host.
		MaxIdleConnsPerHost: 32,
	}
}

func dialContext(client *sshclient.Client, endpoint string) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, _ string) (net.Conn, error) {
		type result struct {
			conn net.Conn
			err  error
		}
		ch := make(chan result, 1)
		go func() {
			conn, err := client.Dial(network, endpoint)
			ch <- result{conn, err}
		}()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case r := <-ch:
			return r.conn, r.err
		}
	}
}

func remoteVersion(ctx context.Context, httpc *http.Client, cfg HostConfig, token string) (string, error) {
	hctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(hctx, http.MethodGet, cfg.BaseURL()+"/api/v1/info/version", nil)
	if err != nil {
		return "", err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := httpc.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return "", ErrTokenRejected
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("remote info/version: HTTP %d", resp.StatusCode)
	}
	var body struct {
		Data struct {
			Version string `json:"version"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return "", nil // a tb that does not answer this yet is still usable
	}
	return body.Data.Version, nil
}

func remoteProjectCount(ctx context.Context, httpc *http.Client, cfg HostConfig, token string) (int, error) {
	hctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(hctx, http.MethodGet, cfg.BaseURL()+"/api/v1/projects", nil)
	if err != nil {
		return 0, err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := httpc.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return 0, ErrTokenRejected
	case http.StatusNotFound:
		return 0, ErrProjectsOff
	default:
		return 0, fmt.Errorf("remote projects: HTTP %d", resp.StatusCode)
	}
	var body struct {
		Projects []json.RawMessage `json:"projects"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return 0, err
	}
	return len(body.Projects), nil
}

// remoteHasTeams reports whether the host serves the Team API
// (.design/team-remote-hosts.md), so a host with Projects off is still
// usable for its Teams.
func remoteHasTeams(ctx context.Context, httpc *http.Client, cfg HostConfig, token string) bool {
	hctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(hctx, http.MethodGet, cfg.BaseURL()+"/api/v2/teams", nil)
	if err != nil {
		return false
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := httpc.Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusOK && strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json")
}

func classify(err error, key *hostKeyState) (State, string) {
	if key != nil && key.changed {
		return StateHostKeyChanged, err.Error()
	}
	if errors.Is(err, ErrTokenRejected) {
		return StateAuthFailed, err.Error()
	}
	if errors.Is(err, ErrProjectsOff) || errors.Is(err, ErrSSHConfig) {
		return StateError, err.Error()
	}
	var e *sshclient.Error
	if errors.As(err, &e) {
		switch e.Code {
		case sshclient.ErrHostKeyUnknown:
			return StateNeedsTrust, e.Message
		case sshclient.ErrHostKeyMismatch:
			return StateHostKeyChanged, e.Message
		case sshclient.ErrAuthFailed, sshclient.ErrKeyInvalid:
			return StateAuthFailed, e.Message
		}
	}
	return StateError, err.Error()
}

func retryable(err error) bool {
	if errors.Is(err, ErrTokenRejected) || errors.Is(err, ErrProjectsOff) || errors.Is(err, ErrSSHConfig) {
		return false
	}
	var e *sshclient.Error
	if errors.As(err, &e) {
		switch e.Code {
		case sshclient.ErrAuthFailed, sshclient.ErrKeyInvalid,
			sshclient.ErrHostKeyUnknown, sshclient.ErrHostKeyMismatch,
			sshclient.ErrInvalidConfig:
			return false
		}
	}
	return true
}

func expandHome(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			if path == "~" {
				return home
			}
			return home + path[1:]
		}
	}
	return path
}

var _ sshclient.ConnectionListener = lossListener{}

// AttachForTesting marks a host online over httpc, with no SSH session: the
// gateway's tests drive a plain HTTP stand-in for the remote tingly-box.
// Not for production use.
func (m *Manager) AttachForTesting(id string, httpc *http.Client) error {
	h, ok := m.get(id)
	if !ok {
		return ErrNotFound
	}
	h.mu.Lock()
	h.state, h.httpc = StateOnline, httpc
	h.mu.Unlock()
	return nil
}
