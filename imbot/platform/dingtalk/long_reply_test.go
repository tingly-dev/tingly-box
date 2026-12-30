package dingtalk

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/tingly-dev/tingly-box/imbot/core"
	"github.com/tingly-dev/tingly-box/imbot/core/coretest"
)

// TestSendText_LongReplyIsSplit: a reply over DingTalk's limit goes out as
// several session-webhook replies, each within the limit, instead of being
// refused.
func TestSendText_LongReplyIsSplit(t *testing.T) {
	for name, text := range coretest.LongReplies(t, core.PlatformDingTalk) {
		t.Run(name, func(t *testing.T) {
			var mu sync.Mutex
			var sent []string
			hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body struct {
					Text struct {
						Content string `json:"content"`
					} `json:"text"`
				}
				_ = json.NewDecoder(r.Body).Decode(&body)
				mu.Lock()
				sent = append(sent, body.Text.Content)
				mu.Unlock()
				_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
			}))
			t.Cleanup(hook.Close)

			bot := newTestBot(t, &fakeDingTalk{})
			bot.webhookMap["cid1"] = hook.URL

			if _, err := bot.sendText(context.Background(), "cid1", &core.SendMessageOptions{Text: text}); err != nil {
				t.Fatalf("send long reply: %v", err)
			}
			coretest.AssertDelivered(t, core.PlatformDingTalk, sent)
		})
	}
}
