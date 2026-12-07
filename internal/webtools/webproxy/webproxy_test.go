package webproxy

import (
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestModeDefaultsToNone(t *testing.T) {
	require.Equal(t, ModeNone, Mode(nil))
	require.Equal(t, ModeNone, Mode(map[string]string{EnvMode: "bogus"}))
	require.Equal(t, ModeGlobal, Mode(map[string]string{EnvMode: " Global "}))
	require.Equal(t, ModeCustom, Mode(map[string]string{EnvMode: "custom"}))
}

func TestParse(t *testing.T) {
	for _, ok := range []string{
		"http://127.0.0.1:7890", "https://proxy.corp:443", "socks5://localhost:1080",
		"socks5h://u:p@host:1080", "http://alice:s3cr%40t@proxy:8080/", "http://proxy",
	} {
		_, err := Parse(ok)
		require.NoError(t, err, ok)
	}
	for _, bad := range []string{
		"", "127.0.0.1:7890", "ftp://proxy:21", "http://", "http://proxy:99999",
		"http://proxy:8080/path", "http://proxy:8080?x=1", "socks4://proxy:1080",
	} {
		_, err := Parse(bad)
		require.Error(t, err, bad)
	}
}

func TestNormalizeNoProxy(t *testing.T) {
	got, err := NormalizeNoProxy(" localhost, .corp.example\n10.0.0.0/8  *.internal ,")
	require.NoError(t, err)
	require.Equal(t, "localhost,.corp.example,10.0.0.0/8,*.internal", got)
	_, err = NormalizeNoProxy("bad;host")
	require.Error(t, err)
}

func TestSelected(t *testing.T) {
	custom := "http://u:p@custom:3128"
	global := "socks5://global:1080"
	cases := []struct {
		name    string
		env     map[string]string
		want    string
		wantErr string
	}{
		{"unset is none", map[string]string{EnvURL: custom}, "", ""},
		{"none ignores stored url", map[string]string{EnvMode: ModeNone, EnvURL: custom, EnvGlobalURL: global}, "", ""},
		{"custom", map[string]string{EnvMode: ModeCustom, EnvURL: custom, EnvGlobalURL: global}, custom, ""},
		{"global", map[string]string{EnvMode: ModeGlobal, EnvURL: custom, EnvGlobalURL: global}, global, ""},
		{"global unset fails", map[string]string{EnvMode: ModeGlobal, EnvURL: custom}, "", "no global proxy"},
		{"custom empty fails", map[string]string{EnvMode: ModeCustom}, "", "no proxy URL"},
		{"custom invalid fails", map[string]string{EnvMode: ModeCustom, EnvURL: "ftp://x"}, "", "must start with"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, _, err := Selected(tc.env)
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestTransportHonoursNoProxy(t *testing.T) {
	tr, err := Transport(map[string]string{EnvMode: ModeNone})
	require.NoError(t, err)
	require.Nil(t, tr, "none keeps the caller's default client")

	env := map[string]string{EnvMode: ModeCustom, EnvURL: "http://proxy.test:3128", EnvNoProxy: "internal.test,.corp.test"}
	rt, err := Transport(env)
	require.NoError(t, err)
	again, err := Transport(env)
	require.NoError(t, err)
	require.Same(t, rt, again, "transports are cached per proxy")

	pick := rt.(*http.Transport).Proxy
	for target, want := range map[string]string{
		"https://api.deepseek.com/v1/tools/search": "http://proxy.test:3128",
		"http://example.org/":                      "http://proxy.test:3128",
		"https://internal.test/x":                  "",
		"https://a.corp.test/x":                    "",
		"http://127.0.0.1:9/x":                     "", // loopback always goes direct
	} {
		u, _ := url.Parse(target)
		got, err := pick(&http.Request{URL: u})
		require.NoError(t, err)
		if want == "" {
			require.Nil(t, got, target)
		} else {
			require.Equal(t, want, got.String(), target)
		}
	}
}

func TestRedactKeepPasswordScrub(t *testing.T) {
	require.Equal(t, "http://alice:***@proxy:8080", Redact("http://alice:s3cret@proxy:8080"))
	require.Equal(t, "http://proxy:8080", Redact("http://proxy:8080"))
	require.Equal(t, "", Redact(""))
	require.True(t, HasPassword("socks5://a:b@h:1"))
	require.False(t, HasPassword("socks5://h:1"))

	stored := "http://alice:s3cret@proxy:8080"
	require.Equal(t, "http://alice:s3cret@proxy2:9090", KeepPassword(stored, "http://alice:***@proxy2:9090"))
	require.Equal(t, "http://alice:new@proxy:8080", KeepPassword(stored, "http://alice:new@proxy:8080"))
	require.Equal(t, "http://bob:***@proxy:8080", KeepPassword("http://proxy:8080", "http://bob:***@proxy:8080"))

	msg := Scrub("proxyconnect tcp: http://alice:s3cret@proxy:8080 refused", map[string]string{EnvURL: stored})
	require.NotContains(t, msg, "s3cret")
}

// TestSOCKS5ProxyCarriesRequest sends a request through a local SOCKS5 proxy
// with user:pass auth; the target host only resolves inside the proxy.
func TestSOCKS5ProxyCarriesRequest(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "via socks: "+r.Host)
	}))
	defer target.Close()
	seen := make(chan string, 1)
	proxyAddr := socks5Server(t, "alice", "s3cret", target.Listener.Addr().String(), seen)

	rt, err := Transport(map[string]string{EnvMode: ModeCustom, EnvURL: "socks5h://alice:s3cret@" + proxyAddr})
	require.NoError(t, err)
	resp, err := (&http.Client{Transport: rt}).Get("http://only-in-proxy.invalid/page")
	require.NoError(t, err)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	require.Equal(t, "via socks: only-in-proxy.invalid", string(body))
	require.Equal(t, "only-in-proxy.invalid:80", <-seen)

	// Wrong password: the proxy refuses and the request fails.
	rt, err = Transport(map[string]string{EnvMode: ModeCustom, EnvURL: "socks5h://alice:wrong@" + proxyAddr})
	require.NoError(t, err)
	_, err = (&http.Client{Transport: rt}).Get("http://only-in-proxy.invalid/page")
	require.Error(t, err)
}

// socks5Server is a minimal RFC 1928/1929 server: username/password auth,
// CONNECT only, every destination dialled at upstream.
func socks5Server(t *testing.T, user, pass, upstream string, seen chan<- string) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				buf := make([]byte, 512)
				// greeting: ver, nmethods, methods
				if _, err := io.ReadFull(c, buf[:2]); err != nil {
					return
				}
				if _, err := io.ReadFull(c, buf[:buf[1]]); err != nil {
					return
				}
				c.Write([]byte{5, 2}) // username/password
				// auth: ver, ulen, user, plen, pass
				io.ReadFull(c, buf[:2])
				u := make([]byte, buf[1])
				io.ReadFull(c, u)
				io.ReadFull(c, buf[:1])
				p := make([]byte, buf[0])
				io.ReadFull(c, p)
				if string(u) != user || string(p) != pass {
					c.Write([]byte{1, 1})
					return
				}
				c.Write([]byte{1, 0})
				// request: ver, cmd, rsv, atyp, addr, port
				io.ReadFull(c, buf[:4])
				var host string
				switch buf[3] {
				case 1:
					io.ReadFull(c, buf[:4])
					host = net.IP(buf[:4]).String()
				case 3:
					io.ReadFull(c, buf[:1])
					name := make([]byte, buf[0])
					io.ReadFull(c, name)
					host = string(name)
				default:
					return
				}
				io.ReadFull(c, buf[:2])
				seen <- net.JoinHostPort(host, strconv.Itoa(int(binary.BigEndian.Uint16(buf[:2]))))
				up, err := net.Dial("tcp", upstream)
				if err != nil {
					c.Write([]byte{5, 1, 0, 1, 0, 0, 0, 0, 0, 0})
					return
				}
				defer up.Close()
				c.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0})
				go io.Copy(up, c)
				io.Copy(c, up)
			}(conn)
		}
	}()
	return ln.Addr().String()
}
