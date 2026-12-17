package remotehost

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tingly-dev/tingly-ssh/pkg/sshclient"
)

// delayLine forwards TCP to target with a one-way delay each way: a link
// with a round trip of 2*delay and no bandwidth cap.
func delayLine(t *testing.T, target string, delay time.Duration) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	pipe := func(dst, src net.Conn) {
		type chunk struct {
			at   time.Time
			data []byte
		}
		q := make(chan chunk, 1024)
		go func() {
			defer close(q)
			buf := make([]byte, 32*1024)
			for {
				n, err := src.Read(buf)
				if n > 0 {
					q <- chunk{time.Now().Add(delay), append([]byte(nil), buf[:n]...)}
				}
				if err != nil {
					return
				}
			}
		}()
		for c := range q {
			time.Sleep(time.Until(c.at))
			if _, err := dst.Write(c.data); err != nil {
				break
			}
		}
		dst.Close()
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			u, err := net.Dial("tcp", target)
			if err != nil {
				c.Close()
				continue
			}
			go pipe(u, c)
			go pipe(c, u)
		}
	}()
	return ln.Addr().String()
}

// TestProxyVersusPortForward compares a page's worth of parallel reads over
// one SSH session two ways: through tb's proxy (what Remote does) and through
// a local port forwarded like `ssh -L` (the remote's own UI). Both use a
// browser-like client (6 connections per origin). Run with
// REMOTEHOST_LATENCY=1; it prints the timings. REMOTEHOST_RTT sets the link,
// REMOTEHOST_STREAMS_L / _P the event streams held open on each origin.
//
// Measured 2026-12-16 at 100 ms RTT: the two paths are equal (1.00x) with the
// same streams open; each extra stream on tb's origin costs a third (3: 1.33x,
// 4: 1.66x), since a browser gives one origin six connections. Hence a remote
// backend's project list is polled, not streamed (projectListStore).
func TestProxyVersusPortForward(t *testing.T) {
	if os.Getenv("REMOTEHOST_LATENCY") == "" {
		t.Skip("set REMOTEHOST_LATENCY=1 to measure")
	}
	rtt, _ := time.ParseDuration(os.Getenv("REMOTEHOST_RTT"))
	if rtt == 0 {
		rtt = 60 * time.Millisecond
	}
	body := strings.Repeat("x", 40*1024)
	stop := make(chan struct{})
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/events") {
			// An event stream: open until the client leaves.
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
			case <-stop:
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, body)
	}))
	defer remote.Close()
	defer close(stop) // runs first: the streams end, so Close does not wait on them
	remoteAddr := strings.TrimPrefix(remote.URL, "http://")

	dir := t.TempDir()
	keyPath, pub := writeTestKey(t, dir, "id")
	sshSrv := startSSHTestServer(t, pub, remoteAddr)
	sh, sp := sshSrv.addr()
	slow := delayLine(t, net.JoinHostPort(sh, strconv.Itoa(sp)), rtt/2)
	host, port, _ := net.SplitHostPort(slow)
	p, _ := strconv.Atoi(port)
	key, _ := os.ReadFile(keyPath)
	client := sshclient.NewClient()
	if err := client.Connect(&sshclient.Config{Host: host, Port: p, Username: "u", PrivateKeys: []string{string(key)}, HostKeyPolicy: sshclient.HostKeyPolicyInsecure}); err != nil {
		t.Fatal(err)
	}
	defer client.Disconnect()

	// ssh -L: a local port whose every connection is one channel.
	fwd, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer fwd.Close()
	go func() {
		for {
			c, err := fwd.Accept()
			if err != nil {
				return
			}
			go func() {
				u, err := client.Dial("tcp", remoteAddr)
				if err != nil {
					c.Close()
					return
				}
				go func() { _, _ = io.Copy(u, c); u.Close() }()
				_, _ = io.Copy(c, u)
				c.Close()
			}()
		}
	}()

	// tb's proxy: the manager's host online over the same session.
	m, err := NewManager(context.Background(), nil, filepath.Join(dir, "s.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	st, err := m.Add(HostConfig{Name: "r", SSH: SSHAuth{Host: "127.0.0.1", Port: 22, User: "u", Auth: AuthAgent}, Remote: Endpoint{Scheme: "http", Endpoint: remoteAddr}}, Secret{Token: "t"})
	if err != nil {
		t.Fatal(err)
	}
	h, _ := m.get(st.ID)
	h.mu.Lock()
	tr := tunnelTransport(client, remoteAddr)
	if n, _ := strconv.Atoi(os.Getenv("REMOTEHOST_IDLE")); n > 0 {
		tr.MaxIdleConnsPerHost = n // the setting before the fix was 4
	}
	h.state, h.client, h.httpc = StateOnline, client, &http.Client{Transport: tr}
	h.mu.Unlock()
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := m.Proxy(w, r, st.ID, r.URL.Path); err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
		}
	}))
	defer local.Close()

	browser := func() *http.Client {
		return &http.Client{Transport: &http.Transport{MaxConnsPerHost: 6, MaxIdleConnsPerHost: 6}}
	}
	// A page load: waves of parallel reads, as the project page issues them.
	page := func(c *http.Client, base string) time.Duration {
		start := time.Now()
		for wave := 0; wave < 4; wave++ {
			var wg sync.WaitGroup
			for i := 0; i < 10; i++ {
				wg.Add(1)
				go func(i int) {
					defer wg.Done()
					resp, err := c.Get(fmt.Sprintf("%s/api/v1/projects/p-%d", base, i))
					if err != nil {
						t.Error(err)
						return
					}
					_, _ = io.Copy(io.Discard, resp.Body)
					resp.Body.Close()
				}(i)
			}
			wg.Wait()
		}
		return time.Since(start)
	}
	// Event streams a page keeps open on the origin it talks to. Through tb
	// the remote page shares tb's origin with tb's own stream and the host's
	// sidebar stream; behind ssh -L the remote origin has only its own.
	hold := func(held context.Context, c *http.Client, base string, n int) {
		for i := 0; i < n; i++ {
			go func(i int) {
				req, _ := http.NewRequestWithContext(held, http.MethodGet, fmt.Sprintf("%s/api/v1/projects/s%d/events", base, i), nil)
				req.Header.Set("Accept", "text/event-stream")
				if resp, err := c.Do(req); err == nil {
					_, _ = io.Copy(io.Discard, resp.Body)
				}
			}(i)
		}
		time.Sleep(3 * rtt)
	}
	streamsL, _ := strconv.Atoi(os.Getenv("REMOTEHOST_STREAMS_L"))
	streamsP, _ := strconv.Atoi(os.Getenv("REMOTEHOST_STREAMS_P"))
	for _, run := range []string{"cold", "warm"} {
		fc, pc := browser(), browser()
		held, release := context.WithCancel(context.Background())
		hold(held, fc, "http://"+fwd.Addr().String(), streamsL)
		hold(held, pc, local.URL, streamsP)
		if run == "warm" {
			page(fc, "http://"+fwd.Addr().String())
			page(pc, local.URL)
		}
		f := page(fc, "http://"+fwd.Addr().String())
		px := page(pc, local.URL)
		release()
		t.Logf("rtt %v, streams -L %d / proxy %d, %s: ssh -L %v, tb proxy %v (%.2fx)", rtt, streamsL, streamsP, run, f.Round(time.Millisecond), px.Round(time.Millisecond), float64(px)/float64(f))
	}
}
