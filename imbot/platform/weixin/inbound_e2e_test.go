package weixin

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tingly-dev/tingly-box/imbot/core"
)

// fakeILink is a minimal iLink bot server: getupdates hands out the queued
// inbound messages (and answers a 35 s longpolling_timeout_ms like the real
// server), sendmessage records the request and, like the real server's
// prepare step, refuses a message without a context_token (ret=-2).
type fakeILink struct {
	mu    sync.Mutex
	queue []map[string]any
	sent  []map[string]any
}

func (f *fakeILink) inject(msg map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.queue = append(f.queue, msg)
}

func (f *fakeILink) sentMessages() []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]map[string]any(nil), f.sent...)
}

func (f *fakeILink) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	var req map[string]any
	_ = json.Unmarshal(body, &req)
	w.Header().Set("Content-Type", "application/json")
	switch strings.TrimPrefix(r.URL.Path, "/") {
	case "ilink/bot/getupdates":
		deadline := time.Now().Add(300 * time.Millisecond)
		for time.Now().Before(deadline) {
			f.mu.Lock()
			if len(f.queue) > 0 {
				msgs := f.queue
				f.queue = nil
				f.mu.Unlock()
				_ = json.NewEncoder(w).Encode(map[string]any{"ret": 0, "msgs": msgs, "get_updates_buf": "buf", "longpolling_timeout_ms": 35000})
				return
			}
			f.mu.Unlock()
			time.Sleep(20 * time.Millisecond)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ret": 0, "get_updates_buf": "buf", "longpolling_timeout_ms": 35000})
	case "ilink/bot/sendmessage":
		msg, _ := req["msg"].(map[string]any)
		f.mu.Lock()
		f.sent = append(f.sent, msg)
		f.mu.Unlock()
		if token, _ := msg["context_token"].(string); token == "" {
			_ = json.NewEncoder(w).Encode(map[string]any{"ret": -2, "errmsg": "prepare failed"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ret": 0})
	default:
		_ = json.NewEncoder(w).Encode(map[string]any{"ret": 0})
	}
}

func inboundText(id int64, from, to, text, token string) map[string]any {
	return map[string]any{
		"message_id":     id,
		"from_user_id":   from,
		"to_user_id":     to,
		"create_time_ms": time.Now().UnixMilli(),
		"message_type":   1, // USER
		"message_state":  2, // FINISH
		"item_list":      []map[string]any{{"type": 1, "text_item": map[string]any{"text": text}}},
		"context_token":  token,
	}
}

func connectFakeBot(t *testing.T, server *httptest.Server, accountID string) (*Bot, <-chan core.Message) {
	t.Helper()
	t.Setenv("WEIXIN_STATE_DIR", t.TempDir())
	b, err := NewBot(&core.Config{
		UUID:     "wx-e2e",
		Platform: core.PlatformWeixin,
		Enabled:  true,
		Auth:     core.AuthConfig{Type: "qr", Token: accountID + ":secret", AccountID: accountID},
		Options:  map[string]interface{}{"base_url": server.URL},
	})
	if err != nil {
		t.Fatalf("NewBot: %v", err)
	}
	got := make(chan core.Message, 8)
	b.OnMessage(func(m core.Message) { got <- m })
	if err := b.Connect(context.Background()); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(func() { _ = b.Disconnect(context.Background()) })
	return b, got
}

func waitMessage(t *testing.T, got <-chan core.Message, within time.Duration) core.Message {
	t.Helper()
	select {
	case m := <-got:
		return m
	case <-time.After(within):
		t.Fatalf("no inbound message dispatched within %s", within)
		return core.Message{}
	}
}

// TestInbound_ReachesHandlerPromptly: a message that arrives after an empty
// poll is dispatched on the next poll, not after the server's 35 s
// longpolling_timeout_ms (that value is the next poll's timeout, not a pause
// between polls).
func TestInbound_ReachesHandlerPromptly(t *testing.T) {
	fake := &fakeILink{}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close) // registered first, so it runs after the bot disconnects
	_, got := connectFakeBot(t, server, "bot-prompt@im.bot")

	time.Sleep(500 * time.Millisecond) // the first poll comes back empty
	fake.inject(inboundText(7507094999942111241, "user-a@im.wechat", "bot-prompt@im.bot", "hello", "ctx-1"))

	m := waitMessage(t, got, 5*time.Second)
	if m.GetText() != "hello" || m.GetReplyTarget() != "user-a@im.wechat" {
		t.Fatalf("dispatched %q to %q, want hello to user-a@im.wechat", m.GetText(), m.GetReplyTarget())
	}
}

// TestInbound_LaterReplyCarriesContextToken: a reply sent later, without the
// inbound message at hand (Projects answering through the outbox), still
// echoes the chat's latest context_token, which the iLink server requires.
func TestInbound_LaterReplyCarriesContextToken(t *testing.T) {
	fake := &fakeILink{}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close) // registered first, so it runs after the bot disconnects
	fake.inject(inboundText(7507094999942111242, "user-b@im.wechat", "bot-reply@im.bot", "hi", "ctx-b"))
	b, got := connectFakeBot(t, server, "bot-reply@im.bot")

	m := waitMessage(t, got, 5*time.Second)
	if _, err := b.SendMessage(context.Background(), m.GetReplyTarget(), &core.SendMessageOptions{Text: "answer"}); err != nil {
		t.Fatalf("reply without metadata failed: %v", err)
	}
	sent := fake.sentMessages()
	if len(sent) != 1 || sent[0]["context_token"] != "ctx-b" || sent[0]["to_user_id"] != "user-b@im.wechat" {
		t.Fatalf("sent %v, want one message to user-b@im.wechat with context_token ctx-b", sent)
	}
}
