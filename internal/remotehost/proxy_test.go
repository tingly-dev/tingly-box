package remotehost

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// onlineHost adds a host and points it, online, at remote over plain HTTP:
// the proxy is tested without SSH (jump_e2e_test.go covers the tunnel).
func onlineHost(t *testing.T, remote *httptest.Server) (*Manager, string) {
	t.Helper()
	m := newTestManager(t)
	u, _ := url.Parse(remote.URL)
	status, err := m.Add(HostConfig{
		Name:    "dev",
		Enabled: false,
		SSH:     SSHAuth{Host: "127.0.0.1", Port: 2222, User: "u", Auth: AuthAgent},
		Remote:  Endpoint{Scheme: "http", Endpoint: u.Host},
	}, Secret{Token: "remote-token"})
	if err != nil {
		t.Fatal(err)
	}
	h, _ := m.get(status.ID)
	h.mu.Lock()
	h.state, h.httpc = StateOnline, remote.Client()
	h.mu.Unlock()
	return m, status.ID
}

// TestProxyForwardsWrites: a page's write reaches the remote as it was sent
// (method, path, query, body, content type) with the remote token, and none
// of the browser's own credentials.
func TestProxyForwardsWrites(t *testing.T) {
	type seen struct{ method, path, query, body, ctype, auth, cookie string }
	got := make(chan seen, 1)
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got <- seen{r.Method, r.URL.Path, r.URL.RawQuery, string(b), r.Header.Get("Content-Type"), r.Header.Get("Authorization"), r.Header.Get("Cookie")}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer remote.Close()
	m, id := onlineHost(t, remote)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/remote-hosts/x/proxy/api/v1/threads/t-1/messages?mode=queue", strings.NewReader(`{"content":"hi"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer local-token")
	req.Header.Set("Cookie", "session=local")
	rec := httptest.NewRecorder()
	if err := m.Proxy(rec, req, id, "/api/v1/threads/t-1/messages"); err != nil {
		t.Fatal(err)
	}
	s := <-got
	want := seen{"POST", "/api/v1/threads/t-1/messages", "mode=queue", `{"content":"hi"}`, "application/json", "Bearer remote-token", ""}
	if s != want {
		t.Fatalf("remote saw %+v, want %+v", s, want)
	}
	if rec.Code != http.StatusCreated || rec.Body.String() != `{"ok":true}` {
		t.Fatalf("response %d %q", rec.Code, rec.Body.String())
	}
}
