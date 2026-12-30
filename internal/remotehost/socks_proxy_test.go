package remotehost

import (
	"context"
	"encoding/binary"
	"fmt"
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
		in      string
		want    string // after Normalize
		wantErr string
	}{
		{in: "", want: ""},
		{in: "socks5://127.0.0.1:1080", want: "socks5://127.0.0.1:1080"},
		{in: "socks5h://proxy.corp:1080", want: "socks5h://proxy.corp:1080"},
		{in: "  127.0.0.1:1080  ", want: "socks5://127.0.0.1:1080"},
		{in: "proxy.corp", want: "socks5://proxy.corp"},
		{in: "http://proxy.corp:3128", wantErr: "socks5"},
		{in: "https://proxy.corp:3128", wantErr: "socks5"},
		{in: "socks5://:1080", wantErr: "host"},
		{in: "socks5://alice@proxy.corp:1080", wantErr: "authentication"},
		{in: "socks5://alice:pw@proxy.corp:1080", wantErr: "authentication"},
		{in: "socks5://bob:p%zz@proxy:1080", wantErr: "authentication"},
	}
	for _, tc := range cases {
		cfg := base
		cfg.SSH.ProxyURL = tc.in
		cfg.Normalize()
		err := cfg.Validate()
		if tc.wantErr == "" {
			if err != nil || cfg.SSH.ProxyURL != tc.want {
				t.Errorf("%q: got %q, err %v; want %q", tc.in, cfg.SSH.ProxyURL, err, tc.want)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), "proxy") || !strings.Contains(err.Error(), tc.wantErr) {
			t.Errorf("%q: got %v, want a proxy error mentioning %q", tc.in, err, tc.wantErr)
		}
	}
}

func TestStatusShowsProxy(t *testing.T) {
	m := newTestManager(t)
	status, err := m.Add(HostConfig{
		Name: "dev",
		SSH:  SSHAuth{Host: "127.0.0.1", Port: 2222, User: "u", Auth: AuthAgent, ProxyURL: "127.0.0.1:1080"},
	}, Secret{Token: "t"})
	if err != nil {
		t.Fatal(err)
	}
	if status.ProxyURL != "socks5://127.0.0.1:1080" {
		t.Fatalf("proxy_url = %q", status.ProxyURL)
	}
}

// TestConnectThroughSOCKS5Proxy is the real path: a host with a proxy reaches
// sshd only through it, for both the host-key inspection (Test) and the
// connection, and the proxy resolves the host name.
func TestConnectThroughSOCKS5Proxy(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SSH_AUTH_SOCK", "")
	keyPath, key := writeTestKey(t, home, "id_ed25519")
	srv := startSSHTestServer(t, key, "")
	_, port := srv.addr()
	proxy := startSOCKS5(t)
	// Only the proxy can resolve this name.
	proxy.resolve["sshd.internal"] = "127.0.0.1"

	cfg := HostConfig{SSH: SSHAuth{
		Host: "sshd.internal", Port: port, User: "u", Auth: AuthKey, IdentityFile: keyPath,
		ProxyURL: proxy.ln.Addr().String(),
	}}
	cfg.Normalize()
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	sc, _, err := sshConfig(cfg, Secret{})
	if err != nil {
		t.Fatalf("build client config: %v", err)
	}
	sc.HostKeyPrompt = trustAll{}
	inspectAndConnect(t, sc, srv)

	want := net.JoinHostPort("sshd.internal", strconv.Itoa(port))
	if got := proxy.requested(); len(got) != 2 || got[0] != want || got[1] != want {
		t.Fatalf("proxy saw %v, want two CONNECTs to %s", got, want)
	}
}

// TestSOCKS5ProxyCarriesOnlyTheFirstHop: this machine → proxy → jump host →
// target. The proxy only ever sees the jump host; the target is reached
// through the jump host, however the alias chains them.
func TestSOCKS5ProxyCarriesOnlyTheFirstHop(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SSH_AUTH_SOCK", "")
	dir := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	keyPath, key := writeTestKey(t, dir, "id_ed25519")
	target := startSSHTestServer(t, key, "")
	tHost, tPort := target.addr()
	jump := startSSHTestServer(t, key, net.JoinHostPort(tHost, strconv.Itoa(tPort)))
	jHost, jPort := jump.addr()
	config := fmt.Sprintf("Host bastion\n\tHostName %s\n\tPort %d\n\tUser jump\n\nHost work\n\tHostName %s\n\tPort %d\n\tUser target\n\tProxyJump bastion\n\tIdentityFile %s\n",
		jHost, jPort, tHost, tPort, keyPath)
	if err := os.WriteFile(filepath.Join(dir, "config"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	proxy := startSOCKS5(t)

	cfg := HostConfig{SSH: SSHAuth{SSHConfigHost: "work", Auth: AuthKey, ProxyURL: "socks5://" + proxy.ln.Addr().String()}}
	cfg.Normalize()
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	sc, _, err := sshConfig(cfg, Secret{})
	if err != nil {
		t.Fatalf("build client config: %v", err)
	}
	sc.HostKeyPrompt = trustAll{}
	inspectAndConnect(t, sc, target)

	want := net.JoinHostPort(jHost, strconv.Itoa(jPort))
	got := proxy.requested()
	if len(got) == 0 {
		t.Fatal("the proxy was not used")
	}
	for _, g := range got {
		if g != want {
			t.Fatalf("proxy saw %v, want only the jump host %s", got, want)
		}
	}
}

func inspectAndConnect(t *testing.T, sc *sshclient.Config, target *sshTestServer) {
	t.Helper()
	fingerprint, err := sshclient.InspectHostKey(context.Background(), sc)
	if err != nil {
		t.Fatalf("inspect through the proxy: %v", err)
	}
	if want := ssh.FingerprintSHA256(target.hostKey); fingerprint != want {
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
}

// socks5Server is a minimal SOCKS5 server (RFC 1928 CONNECT, no auth) for
// the end-to-end tests.
type socks5Server struct {
	ln      net.Listener
	resolve map[string]string
	mu      sync.Mutex
	targets []string
}

func startSOCKS5(t *testing.T) *socks5Server {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &socks5Server{ln: ln, resolve: map[string]string{}}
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
	nc.Write([]byte{5, 0}) // no authentication
	readField := func() string {
		io.ReadFull(nc, b[:1])
		f := make([]byte, b[0])
		io.ReadFull(nc, f)
		return string(f)
	}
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
