package weixin

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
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
