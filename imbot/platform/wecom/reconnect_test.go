package wecom

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/tingly-dev/tingly-box/imbot/core"
	sdk "github.com/tingly-dev/weixin/v2/wecom"
)

// wsServer is a minimal WeCom endpoint: script decides per connection (1-based)
// whether to authenticate it ("ok"), refuse it ("refuse") or authenticate and
// drop it ("drop"); connections past the script stay up.
type wsServer struct {
	url    string
	conns  atomic.Int32
	script []string
}

func newWsServer(t *testing.T, script ...string) *wsServer {
	t.Helper()
	s := &wsServer{script: script}
	up := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := int(s.conns.Add(1))
		step := "ok"
		if n <= len(s.script) {
			step = s.script[n-1]
		}
		if step == "refuse" {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		conn, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		for {
			var f sdk.WsFrame
			if err := conn.ReadJSON(&f); err != nil {
				return
			}
			if f.Cmd == sdk.CmdSubscribe || f.Cmd == sdk.CmdHeartbeat {
				_ = conn.WriteJSON(sdk.WsFrame{Headers: sdk.WsFrameHeaders{ReqID: f.Headers.ReqID}})
			}
			if f.Cmd == sdk.CmdSubscribe && step == "drop" {
				return
			}
		}
	}))
	t.Cleanup(srv.Close)
	s.url = "ws" + strings.TrimPrefix(srv.URL, "http")
	return s
}

func newWsBot(t *testing.T, url string) *Bot {
	t.Helper()
	b, err := NewBot(&core.Config{
		Platform: core.PlatformWecom,
		Auth:     core.AuthConfig{Type: "oauth", ClientID: "bot", ClientSecret: "secret"},
		Options:  map[string]interface{}{"wsUrl": url, "reconnectBaseDelayMs": 30, "reconnectMaxDelayMs": 60},
	})
	if err != nil {
		t.Fatalf("NewBot: %v", err)
	}
	return b
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// A drop is the SDK's to fix: the bot is not ready while it reconnects, is
// ready again after, and never reports Disconnected (which made the imbot
// manager call Connect and start a second client).
func TestDropIsReconnectedBySDKWithoutManager(t *testing.T) {
	srv := newWsServer(t, "drop", "refuse")
	b := newWsBot(t, srv.url)
	var disconnected atomic.Int32
	b.OnDisconnected(func() { disconnected.Add(1) })
	if err := b.Connect(context.Background()); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(func() { _ = b.Disconnect(context.Background()) })

	eventually(t, "the reconnect", func() bool { return srv.conns.Load() >= 3 && b.IsReady() && b.IsConnected() })
	if n := disconnected.Load(); n != 0 {
		t.Fatalf("Disconnected reported %d times during an SDK reconnect", n)
	}
	if err := b.EnsureReady(); err != nil {
		t.Fatalf("not ready after reconnect: %v", err)
	}
}

func TestPersistentFailureShowsInStatusAndClears(t *testing.T) {
	srv := newWsServer(t, "drop", "refuse", "refuse", "refuse", "refuse")
	b := newWsBot(t, srv.url)
	errs := make(chan error, 8)
	b.OnError(func(err error) { errs <- err })
	if err := b.Connect(context.Background()); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(func() { _ = b.Disconnect(context.Background()) })

	select {
	case err := <-errs:
		if !strings.Contains(err.Error(), "cannot reach WeCom: 3 failed attempts") {
			t.Fatalf("error event = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no error event after 3 failed reconnects")
	}
	eventually(t, "recovery", func() bool { return b.IsReady() && b.Status().Error == "" })
	select {
	case err := <-errs:
		t.Fatalf("want one error event per outage, got another: %v", err)
	default:
	}
}

// Connect twice (the manager's fallback) must not leave a run behind that
// Disconnect waits on forever.
func TestConnectTwiceThenDisconnectReturns(t *testing.T) {
	srv := newWsServer(t)
	b := newWsBot(t, srv.url)
	for i := 0; i < 2; i++ {
		if err := b.Connect(context.Background()); err != nil {
			t.Fatalf("Connect %d: %v", i+1, err)
		}
		// Let the first run settle into waiting on its context.
		eventually(t, "ready", b.IsReady)
		time.Sleep(50 * time.Millisecond)
	}
	done := make(chan struct{})
	go func() { _ = b.Disconnect(context.Background()); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Disconnect hung after a second Connect")
	}
}
