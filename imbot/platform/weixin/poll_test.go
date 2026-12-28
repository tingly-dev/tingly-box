package weixin

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tingly-dev/tingly-box/imbot/core"
	"github.com/tingly-dev/weixin/v2/message"
)

// mockILink serves ilink/bot/getupdates from a script: the n-th poll gets
// script[n], and polls past the end hang until the client gives up.
type mockILink struct {
	t      *testing.T
	mu     sync.Mutex
	script []func(w http.ResponseWriter, r *http.Request)
	polls  chan time.Time
}

func newMockILink(t *testing.T, script ...func(w http.ResponseWriter, r *http.Request)) (*mockILink, string) {
	t.Helper()
	m := &mockILink{t: t, script: script, polls: make(chan time.Time, 64)}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/ilink/bot/getupdates") {
			http.NotFound(w, r)
			return
		}
		// Drain the body so the server notices when the client drops a
		// hanging poll.
		_, _ = io.Copy(io.Discard, r.Body)
		m.polls <- time.Now()
		m.mu.Lock()
		var step func(http.ResponseWriter, *http.Request)
		if len(m.script) > 0 {
			step, m.script = m.script[0], m.script[1:]
		}
		m.mu.Unlock()
		if step == nil {
			<-r.Context().Done()
			return
		}
		step(w, r)
	}))
	t.Cleanup(srv.Close)
	return m, srv.URL
}

func reply(body string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) }
}

// hang holds the poll open until the client drops it, as a long-poll with
// nothing to deliver does.
func hang(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }

func (m *mockILink) nextPoll(within time.Duration) time.Time {
	m.t.Helper()
	select {
	case at := <-m.polls:
		return at
	case <-time.After(within):
		m.t.Fatalf("no poll within %v", within)
		return time.Time{}
	}
}

func (m *mockILink) noPoll(during time.Duration) {
	m.t.Helper()
	select {
	case <-m.polls:
		m.t.Fatalf("polled during the pause")
	case <-time.After(during):
	}
}

func newPollingBot(t *testing.T, accountID, baseURL string, options map[string]interface{}) *Bot {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("WEIXIN_STATE_DIR", t.TempDir())
	opts := map[string]interface{}{"baseUrl": baseURL}
	for k, v := range options {
		opts[k] = v
	}
	b, err := NewBot(&core.Config{
		Platform: core.PlatformWeixin,
		Auth:     core.AuthConfig{Type: "qr", Token: "token", AccountID: accountID, AuthDir: "user"},
		Options:  opts,
	})
	if err != nil {
		t.Fatalf("NewBot: %v", err)
	}
	t.Cleanup(func() { message.ResumeSession(accountID) })
	return b
}

const inboundHello = `{"ret":0,"get_updates_buf":"buf-2","msgs":[{"message_type":1,"from_user_id":"u1","to_user_id":"bot","context_token":"ctx","item_list":[{"type":1,"text_item":{"text":"hello again"}}]}]}`

func TestSessionExpiredPausesThenResumesPolling(t *testing.T) {
	mock, url := newMockILink(t,
		reply(`{"ret":-14,"errcode":-14,"errmsg":"session timeout"}`),
		reply(inboundHello),
	)
	b := newPollingBot(t, "expired-bot", url, nil)
	b.sessionPause = 600 * time.Millisecond

	errs := make(chan error, 4)
	b.OnError(func(err error) { errs <- err })
	msgs := make(chan core.Message, 4)
	b.OnMessage(func(m core.Message) { msgs <- m })

	if err := b.Connect(context.Background()); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(func() { _ = b.Disconnect(context.Background()) })

	expiredAt := mock.nextPoll(5 * time.Second)

	select {
	case err := <-errs:
		if !strings.Contains(err.Error(), "session expired, retrying at") {
			t.Fatalf("error event = %q", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no error event for the expired session")
	}
	st := b.Status()
	if !b.IsConnected() || st.Error != "session expired" || st.PausedUntil == 0 {
		t.Fatalf("status during pause = %+v (connected=%v)", st, b.IsConnected())
	}
	if !message.IsSessionPaused("expired-bot") {
		t.Fatal("SDK guard should hold the account during the pause")
	}

	mock.noPoll(300 * time.Millisecond)
	resumedAt := mock.nextPoll(5 * time.Second)
	if gap := resumedAt.Sub(expiredAt); gap < 500*time.Millisecond {
		t.Fatalf("polled again after %v, want the 600ms pause", gap)
	}

	select {
	case m := <-msgs:
		if m.GetText() != "hello again" {
			t.Fatalf("message text = %q", m.GetText())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no message delivered after the pause")
	}
	if st := b.Status(); st.Error != "" || st.PausedUntil != 0 {
		t.Fatalf("status after resume = %+v, want the pause cleared", st)
	}
}

func TestConnectRetriesAnAccountTheSDKStillHolds(t *testing.T) {
	mock, url := newMockILink(t, reply(inboundHello))
	b := newPollingBot(t, "held-bot", url, nil)
	// An earlier run of the account hit -14 an hour ago in SDK terms.
	message.PauseSession("held-bot")

	if err := b.Connect(context.Background()); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(func() { _ = b.Disconnect(context.Background()) })

	mock.nextPoll(5 * time.Second)
}

func TestSessionPauseOption(t *testing.T) {
	_, url := newMockILink(t)
	if got := newPollingBot(t, "opt-default", url, nil).sessionPause; got != time.Hour {
		t.Fatalf("default sessionPause = %v, want 1h", got)
	}
	if got := newPollingBot(t, "opt-set", url, map[string]interface{}{"sessionPauseSeconds": 90}).sessionPause; got != 90*time.Second {
		t.Fatalf("sessionPause = %v, want 90s", got)
	}
}

func TestServerLongPollTimeoutBoundsTheNextPoll(t *testing.T) {
	mock, url := newMockILink(t,
		reply(`{"ret":0,"get_updates_buf":"buf-1","longpolling_timeout_ms":300}`),
		hang,
	)
	b := newPollingBot(t, "timeout-bot", url, nil)
	if err := b.Connect(context.Background()); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(func() { _ = b.Disconnect(context.Background()) })

	mock.nextPoll(5 * time.Second)
	hungAt := mock.nextPoll(5 * time.Second)
	// The hung poll is dropped after the server's 300ms, not the SDK's
	// default 35s, and the next one goes out right away.
	afterAt := mock.nextPoll(5 * time.Second)
	if gap := afterAt.Sub(hungAt); gap < 250*time.Millisecond || gap > 3*time.Second {
		t.Fatalf("hung poll lasted %v, want about 300ms", gap)
	}
}

// reset answers the poll with a TCP RST, the way the user's log shows iLink
// (or a middlebox on the path) dropping a long-poll: "read: connection reset
// by peer".
func reset(w http.ResponseWriter, _ *http.Request) {
	conn, _, err := w.(http.Hijacker).Hijack()
	if err != nil {
		panic(err)
	}
	if tc, ok := conn.(*net.TCPConn); ok {
		_ = tc.SetLinger(0)
	}
	_ = conn.Close()
}

func TestPollRetriesAfterResetsAndReportsPersistentFailure(t *testing.T) {
	mock, url := newMockILink(t, reset, reset, reset, reset, reply(inboundHello))
	b := newPollingBot(t, "reset-bot", url, nil)
	b.pollRetryBase = 40 * time.Millisecond
	b.pollRetryMax = 200 * time.Millisecond

	var flushes atomic.Int32
	orig := closeIdleConnections
	closeIdleConnections = func() { flushes.Add(1); orig() }
	t.Cleanup(func() { closeIdleConnections = orig })

	msgs := make(chan core.Message, 4)
	b.OnMessage(func(m core.Message) { msgs <- m })
	errs := make(chan error, 8)
	b.OnError(func(err error) { errs <- err })
	if err := b.Connect(context.Background()); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(func() { _ = b.Disconnect(context.Background()) })

	start := mock.nextPoll(5 * time.Second)
	for i := 0; i < 4; i++ {
		mock.nextPoll(5 * time.Second)
	}
	// Four failures with 40ms doubling up to 200ms, jittered: well under a
	// second in total, where the old fixed 5s wait took 20s.
	if took := time.Since(start); took > 2*time.Second {
		t.Fatalf("five polls took %v, want the short backoff", took)
	}

	select {
	case err := <-errs:
		if !strings.Contains(err.Error(), "cannot reach Weixin: 3 failed polls") {
			t.Fatalf("error event = %q", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no error event after 3 failed polls in a row")
	}
	select {
	case err := <-errs:
		t.Fatalf("want one error event per outage, got another: %v", err)
	default:
	}

	select {
	case m := <-msgs:
		if m.GetText() != "hello again" {
			t.Fatalf("message text = %q", m.GetText())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no message delivered after the resets")
	}
	if st := b.Status(); st.Error != "" || !st.Connected || !st.Ready {
		t.Fatalf("status after recovery = %+v, want connected with the error cleared", st)
	}
	if n := flushes.Load(); n != 4 {
		t.Fatalf("idle connections flushed %d times, want once per reset (4)", n)
	}
}

func TestPollStatusShowsFailureWhileItLasts(t *testing.T) {
	apiErr := reply(`{"ret":-1,"errcode":-1,"errmsg":"busy"}`)
	mock, url := newMockILink(t, apiErr, apiErr, apiErr, apiErr, apiErr, apiErr)
	b := newPollingBot(t, "down-bot", url, nil)
	b.pollRetryBase = 20 * time.Millisecond
	b.pollRetryMax = 20 * time.Millisecond

	var flushes atomic.Int32
	orig := closeIdleConnections
	closeIdleConnections = func() { flushes.Add(1) }
	t.Cleanup(func() { closeIdleConnections = orig })

	if err := b.Connect(context.Background()); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(func() { _ = b.Disconnect(context.Background()) })
	for i := 0; i < 5; i++ {
		mock.nextPoll(5 * time.Second)
	}
	st := b.Status()
	if !st.Connected || !strings.Contains(st.Error, "cannot reach Weixin") || !strings.Contains(st.Error, "errcode=-1") {
		t.Fatalf("status during the outage = %+v", st)
	}
	// An iLink answer is not a broken connection: keep the pool.
	if n := flushes.Load(); n != 0 {
		t.Fatalf("flushed idle connections %d times on API errors", n)
	}
}

func TestPollRetryDelay(t *testing.T) {
	base, max := time.Second, 30*time.Second
	for _, tc := range []struct {
		failures int
		want     time.Duration // before jitter
	}{{0, time.Second}, {1, time.Second}, {2, 2 * time.Second}, {3, 4 * time.Second}, {5, 16 * time.Second}, {6, 30 * time.Second}, {100, 30 * time.Second}} {
		for i := 0; i < 50; i++ {
			got := pollRetryDelay(tc.failures, base, max)
			if got < tc.want/2 || got > tc.want {
				t.Fatalf("pollRetryDelay(%d) = %v, want in [%v, %v]", tc.failures, got, tc.want/2, tc.want)
			}
		}
	}
}

// TestCloseIdleConnectionsDropsReusableConn shows what the flush buys: the
// SDK's next request (a reply, say) dials afresh instead of reusing a pooled
// connection that went over the path that just reset.
func TestCloseIdleConnectionsDropsReusableConn(t *testing.T) {
	var mu sync.Mutex
	conns := map[string]bool{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		conns[r.RemoteAddr] = true
		mu.Unlock()
		_, _ = w.Write([]byte("{}"))
	}))
	t.Cleanup(srv.Close)
	get := func() {
		resp, err := http.Post(srv.URL, "application/json", strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
	}
	get()
	get()
	mu.Lock()
	if len(conns) != 1 {
		t.Fatalf("keep-alive not reused: %d conns", len(conns))
	}
	mu.Unlock()
	closeIdleConnections()
	get()
	mu.Lock()
	defer mu.Unlock()
	if len(conns) != 2 {
		t.Fatalf("after the flush the pooled conn was reused (%d conns)", len(conns))
	}
}
