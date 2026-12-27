package remotehost

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tingly-dev/tingly-ssh/pkg/sshclient"
	"golang.org/x/crypto/ssh"
)

func TestHostConfigValidatesProxyURL(t *testing.T) {
	base := HostConfig{SSH: SSHAuth{Host: "dev.example.com", User: "alice"}}
	base.Normalize()
	cases := []struct {
		url     string
		wantErr string
	}{
		{url: ""},
		{url: "socks5://127.0.0.1:1080"},
		{url: "socks5h://proxy.corp:1080"},
		{url: "socks5://alice@proxy.corp"},
		{url: "  socks5://proxy.corp:1080  "},
		{url: "http://proxy.corp:3128", wantErr: "socks5"},
		{url: "https://proxy.corp:3128", wantErr: "socks5"},
		{url: "proxy.corp:1080", wantErr: "socks5"},
		{url: "socks5://:1080", wantErr: "host"},
		{url: "socks5://alice:pw@proxy.corp:1080", wantErr: "password"},
	}
	for _, tc := range cases {
		cfg := base
		cfg.SSH.ProxyURL = tc.url
		cfg.Normalize()
		err := cfg.Validate()
		if tc.wantErr == "" {
			if err != nil {
				t.Errorf("%q: unexpected error %v", tc.url, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), "proxy") || !strings.Contains(err.Error(), tc.wantErr) {
			t.Errorf("%q: got %v, want a proxy error mentioning %q", tc.url, err, tc.wantErr)
		}
	}
}

func TestApplyProxyCredentials(t *testing.T) {
	cases := []struct {
		name     string
		url      string
		stored   string // proxy password already in the secret
		typed    string // proxy_password in the request
		wantURL  string
		wantPass string
	}{
		{name: "password in the URL moves to the secret", url: "socks5://alice:pw@proxy:1080", wantURL: "socks5://alice@proxy:1080", wantPass: "pw"},
		{name: "typed password wins over the URL's", url: "socks5://alice:old@proxy:1080", typed: "new", wantURL: "socks5://alice@proxy:1080", wantPass: "new"},
		{name: "empty field keeps the stored password", url: "socks5://alice@proxy:1080", stored: "pw", wantURL: "socks5://alice@proxy:1080", wantPass: "pw"},
		{name: "no user drops the stored password", url: "socks5://proxy:1080", stored: "pw", wantURL: "socks5://proxy:1080"},
		{name: "no proxy drops the stored password", stored: "pw", typed: "x"},
		{name: "unparseable URL is left for Validate", url: "socks5://a b", wantURL: "socks5://a b"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			auth := SSHAuth{ProxyURL: tc.url}
			sec := Secret{ProxyPassword: tc.stored, Token: "tok"}
			ApplyProxyCredentials(&auth, &sec, tc.typed)
			if auth.ProxyURL != tc.wantURL || sec.ProxyPassword != tc.wantPass {
				t.Fatalf("got url %q pass %q, want %q %q", auth.ProxyURL, sec.ProxyPassword, tc.wantURL, tc.wantPass)
			}
			if sec.Token != "tok" {
				t.Fatal("other secrets changed")
			}
		})
	}
}

func TestStatusShowsProxyButNotItsPassword(t *testing.T) {
	m := newTestManager(t)
	status, err := m.Add(HostConfig{
		Name: "dev",
		SSH:  SSHAuth{Host: "127.0.0.1", Port: 2222, User: "u", Auth: AuthAgent, ProxyURL: "socks5://alice@proxy:1080"},
	}, Secret{Token: "t", ProxyPassword: "very-secret-proxy-pw"})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(m.List())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "very-secret-proxy-pw") {
		t.Fatalf("status leaked the proxy password: %s", raw)
	}
	if status.ProxyURL != "socks5://alice@proxy:1080" || !status.HasProxyPassword {
		t.Fatalf("proxy_url %q has_proxy_password %v", status.ProxyURL, status.HasProxyPassword)
	}
}

func TestSecretStoreKeepsProxyPassword(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secrets.json")
	s, err := NewSecretStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Set("h1", Secret{ProxyPassword: "pw"}); err != nil {
		t.Fatal(err)
	}
	again, err := NewSecretStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := again.Get("h1").ProxyPassword; got != "pw" {
		t.Fatalf("proxy password after reload = %q", got)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("secrets file mode %v, want 0600", info.Mode().Perm())
	}
}

// TestConnectThroughSOCKS5Proxy is the real path: a saved host with a proxy
// URL and a proxy password in its secret reaches sshd only through the proxy,
// for both the host-key inspection (Test) and the connection.
func TestConnectThroughSOCKS5Proxy(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SSH_AUTH_SOCK", "")
	keyPath, key := writeTestKey(t, home, "id_ed25519")
	srv := startSSHTestServer(t, key, "")
	_, port := srv.addr()
	proxy := startSOCKS5(t, "alice", "pw")
	// Only the proxy can resolve this name.
	proxy.resolve["sshd.internal"] = "127.0.0.1"

	cfg := HostConfig{SSH: SSHAuth{
		Host: "sshd.internal", Port: port, User: "u", Auth: AuthKey, IdentityFile: keyPath,
		ProxyURL: "socks5://alice@" + proxy.ln.Addr().String(),
	}}
	cfg.Normalize()
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	sc, _, err := sshConfig(cfg, Secret{ProxyPassword: "pw"})
	if err != nil {
		t.Fatalf("build client config: %v", err)
	}
	sc.HostKeyPrompt = trustAll{}

	fingerprint, err := sshclient.InspectHostKey(context.Background(), sc)
	if err != nil {
		t.Fatalf("inspect through the proxy: %v", err)
	}
	if want := ssh.FingerprintSHA256(srv.hostKey); fingerprint != want {
		t.Fatalf("fingerprint = %q, want %q", fingerprint, want)
	}
	client := sshclient.NewClient()
	done := make(chan error, 1)
	go func() { done <- client.Connect(sc) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("connect through the proxy: %v", err)
		}
		client.Disconnect()
	case <-time.After(20 * time.Second):
		t.Fatal("connect timed out")
	}
	want := net.JoinHostPort("sshd.internal", strconv.Itoa(port))
	if got := proxy.requested(); len(got) != 2 || got[0] != want || got[1] != want {
		t.Fatalf("proxy saw %v, want two CONNECTs to %s", got, want)
	}

	// A wrong proxy password fails before sshd is reached.
	bad, _, err := sshConfig(cfg, Secret{ProxyPassword: "wrong"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sshclient.InspectHostKey(context.Background(), bad); err == nil {
		t.Fatal("a wrong proxy password should fail")
	}
}

// socks5Server is a minimal SOCKS5 server (RFC 1928 CONNECT with RFC 1929
// username/password) for the end-to-end test.
type socks5Server struct {
	ln      net.Listener
	user    string
	pass    string
	resolve map[string]string
	mu      sync.Mutex
	targets []string
}

func startSOCKS5(t *testing.T, user, pass string) *socks5Server {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &socks5Server{ln: ln, user: user, pass: pass, resolve: map[string]string{}}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			go s.serve(nc)
		}
	}()
	return s
}

func (s *socks5Server) requested() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.targets...)
}

func (s *socks5Server) serve(nc net.Conn) {
	defer nc.Close()
	b := make([]byte, 256)
	if _, err := io.ReadFull(nc, b[:2]); err != nil || b[0] != 5 {
		return
	}
	if _, err := io.ReadFull(nc, b[:b[1]]); err != nil {
		return
	}
	nc.Write([]byte{5, 2}) // username/password
	readField := func() string {
		io.ReadFull(nc, b[:1])
		f := make([]byte, b[0])
		io.ReadFull(nc, f)
		return string(f)
	}
	io.ReadFull(nc, b[:1]) // auth version
	if u, p := readField(), readField(); u != s.user || p != s.pass {
		nc.Write([]byte{1, 1})
		return
	}
	nc.Write([]byte{1, 0})
	if _, err := io.ReadFull(nc, b[:4]); err != nil || b[1] != 1 {
		return
	}
	var host string
	switch b[3] {
	case 1:
		io.ReadFull(nc, b[:4])
		host = net.IP(b[:4]).String()
	case 3:
		host = readField()
	default:
		return
	}
	io.ReadFull(nc, b[:2])
	port := strconv.Itoa(int(binary.BigEndian.Uint16(b[:2])))
	s.mu.Lock()
	s.targets = append(s.targets, net.JoinHostPort(host, port))
	s.mu.Unlock()
	if mapped, ok := s.resolve[host]; ok {
		host = mapped
	}
	up, err := net.Dial("tcp", net.JoinHostPort(host, port))
	if err != nil {
		nc.Write([]byte{5, 5, 0, 1, 0, 0, 0, 0, 0, 0})
		return
	}
	defer up.Close()
	nc.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0})
	go func() { io.Copy(up, nc); up.Close() }()
	io.Copy(nc, up)
}
