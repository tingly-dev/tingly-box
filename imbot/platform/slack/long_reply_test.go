package slack

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/slack-go/slack"

	"github.com/tingly-dev/tingly-box/imbot/core"
	"github.com/tingly-dev/tingly-box/imbot/core/coretest"
)

// TestSendText_LongReplyIsSplit: a reply over Slack's limit goes out as
// several chat.postMessage calls, each within the limit, instead of being
// refused before chunking runs.
func TestSendText_LongReplyIsSplit(t *testing.T) {
	for name, text := range coretest.LongReplies(t, core.PlatformSlack) {
		t.Run(name, func(t *testing.T) {
			var mu sync.Mutex
			var sent []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = r.ParseForm()
				mu.Lock()
				sent = append(sent, r.PostForm.Get("text"))
				n := len(sent)
				mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				_, _ = fmt.Fprintf(w, `{"ok":true,"channel":"C1","ts":"1700000000.%06d"}`, n)
			}))
			t.Cleanup(srv.Close)
			bot := &Bot{
				BaseBot: core.NewBaseBot(&core.Config{Platform: core.PlatformSlack}),
				client:  slack.New("test-token", slack.OptionAPIURL(srv.URL+"/")),
			}

			if _, err := bot.sendText(context.Background(), "C1", &core.SendMessageOptions{Text: text, ParseMode: core.ParseModeMarkdown}); err != nil {
				t.Fatalf("send long reply: %v", err)
			}
			coretest.AssertDelivered(t, core.PlatformSlack, sent)
		})
	}
}
