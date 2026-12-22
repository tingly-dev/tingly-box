package remotehost

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/tingly-dev/tingly-ssh/pkg/sshclient"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

// trustAll accepts any host key: these tests are about authentication and the
// jump chain, not host keys (those are covered in manager_test.go).
type trustAll struct{}

func (trustAll) ConfirmHostKey(string, string) error { return nil }

// sshTestServer is one in-process SSH server. It accepts public-key auth with
// one key and, when forwardTo is set, proxies direct-tcpip channels to it
// (the jump host).
type sshTestServer struct {
	ln        net.Listener
	forwardTo string
	hostKey   ssh.PublicKey
}

func startSSHTestServer(t *testing.T, authorized ssh.PublicKey, forwardTo string) *sshTestServer {
	t.Helper()
	_, hostKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	hostSigner, err := ssh.NewSignerFromKey(hostKey)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{
		PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if !bytes.Equal(key.Marshal(), authorized.Marshal()) {
				return nil, fmt.Errorf("unknown key %s", key.Type())
			}
			return &ssh.Permissions{}, nil
		},
	}
	cfg.AddHostKey(hostSigner)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &sshTestServer{ln: ln, forwardTo: forwardTo, hostKey: hostSigner.PublicKey()}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go s.serve(conn, cfg)
		}
	}()
	return s
}

func (s *sshTestServer) addr() (string, int) {
	host, port, _ := net.SplitHostPort(s.ln.Addr().String())
	n, _ := strconv.Atoi(port)
	return host, n
}

func (s *sshTestServer) serve(conn net.Conn, cfg *ssh.ServerConfig) {
	sc, chans, reqs, err := ssh.NewServerConn(conn, cfg)
	if err != nil {
		conn.Close()
		return
	}
	defer sc.Close()
	go ssh.DiscardRequests(reqs)
	for ch := range chans {
		if ch.ChannelType() != "direct-tcpip" || s.forwardTo == "" {
			ch.Reject(ssh.UnknownChannelType, "only direct-tcpip is served")
			continue
		}
		var dest struct {
			Host       string
			Port       uint32
			OriginHost string
			OriginPort uint32
		}
		if err := ssh.Unmarshal(ch.ExtraData(), &dest); err != nil {
			ch.Reject(ssh.ConnectionFailed, "bad destination")
			continue
		}
		if net.JoinHostPort(dest.Host, strconv.Itoa(int(dest.Port))) != s.forwardTo {
			ch.Reject(ssh.ConnectionFailed, "destination not served here")
			continue
		}
		go func(ch ssh.NewChannel) {
			upstream, err := net.Dial("tcp", s.forwardTo)
			if err != nil {
				ch.Reject(ssh.ConnectionFailed, err.Error())
				return
			}
			ch2, reqs, err := ch.Accept()
			if err != nil {
				upstream.Close()
				return
			}
			go ssh.DiscardRequests(reqs)
			go io.Copy(upstream, ch2)
			io.Copy(ch2, upstream)
			upstream.Close()
			ch2.Close()
		}(ch)
	}
}

// writeTestKey writes an ed25519 private key in PEM and returns its path and
// the matching public key.
func writeTestKey(t *testing.T, dir, name string) (string, ssh.PublicKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(priv, "")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, pem.EncodeToMemory(block), 0o600); err != nil {
		t.Fatal(err)
	}
	public, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	_ = signer
	return path, public
}

// TestJumpFromSSHConfigAuthenticatesBothHops exercises the real path: a Host
// alias resolved from ~/.ssh/config whose target lists a key the server
// rejects before the right one, behind a jump host that names no IdentityFile
// (ssh's ~/.ssh/id_ed25519 default). ssh tries every key; the client must
// too, or the handshake fails with "no supported methods remain".
func TestJumpFromSSHConfigAuthenticatesBothHops(t *testing.T) {
	t.Run("no agent", func(t *testing.T) { testJumpFromSSHConfig(t, false) })
	// An ssh-agent holding some other key (a forwarded or desktop agent) must
	// not hide the IdentityFiles: that was "attempted methods [none
	// publickey], no supported methods remain" with the agent running.
	t.Run("agent with another key", func(t *testing.T) { testJumpFromSSHConfig(t, true) })
}

func testJumpFromSSHConfig(t *testing.T, withAgent bool) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SSH_AUTH_SOCK", "")
	if withAgent {
		t.Setenv("SSH_AUTH_SOCK", startAgentWithOtherKey(t))
	}
	dir := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	// The jump key sits at ssh's default path and bastion names no
	// IdentityFile: ssh falls back to ~/.ssh/id_ed25519, so must tb.
	jumpKeyPath, jumpKey := writeTestKey(t, dir, "id_ed25519")
	targetKeyPath, targetKey := writeTestKey(t, dir, "target_key")
	decoyKeyPath, _ := writeTestKey(t, dir, "decoy_key")

	target := startSSHTestServer(t, targetKey, "")
	tHost, tPort := target.addr()
	jump := startSSHTestServer(t, jumpKey, net.JoinHostPort(tHost, strconv.Itoa(tPort)))
	jHost, jPort := jump.addr()

	config := fmt.Sprintf(`Host bastion
	HostName %s
	Port %d
	User jump

Host work
	HostName %s
	Port %d
	User target
	ProxyJump bastion
	IdentityFile %s
	IdentityFile %s
`, jHost, jPort, tHost, tPort, decoyKeyPath, targetKeyPath)
	_ = jumpKeyPath
	if err := os.WriteFile(filepath.Join(dir, "config"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := HostConfig{SSH: SSHAuth{SSHConfigHost: "work", Auth: AuthKey}}
	cfg.Normalize()
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	sc, resolved, err := sshConfig(cfg, Secret{})
	if err != nil {
		t.Fatalf("build client config: %v", err)
	}
	if resolved == nil || resolved.Jump == nil {
		t.Fatalf("resolution lost the jump host: %+v", resolved)
	}
	sc.HostKeyPrompt = trustAll{}

	// Test connection inspects the target's key first; through a jump that
	// means authenticating the jump and reading the key over direct-tcpip.
	fingerprint, err := sshclient.InspectHostKey(context.Background(), sc)
	if err != nil {
		t.Fatalf("inspect through the jump host: %v", err)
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
			t.Fatalf("connect through the jump host: %v", err)
		}
		client.Disconnect()
	case <-time.After(20 * time.Second):
		t.Fatal("connect timed out")
	}
}

// startAgentWithOtherKey serves an ssh-agent holding one key neither server
// accepts, and returns its socket.
func startAgentWithOtherKey(t *testing.T) string {
	t.Helper()
	// A short directory: t.TempDir carries the test name, and unix socket
	// paths are limited to about 100 bytes.
	sockDir, err := os.MkdirTemp("", "ag")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(sockDir) })
	sock := filepath.Join(sockDir, "s")
	if len(sock) >= 100 {
		t.Skipf("unix socket path too long: %s", sock)
	}
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	keyring := agent.NewKeyring()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if err := keyring.Add(agent.AddedKey{PrivateKey: priv}); err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go agent.ServeAgent(keyring, conn)
		}
	}()
	t.Cleanup(func() { ln.Close() })
	return sock
}
