package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"unicode/utf16"

	tgbot "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/tingly-dev/tingly-box/imbot/core"
	"github.com/tingly-dev/tingly-box/imbot/core/coretest"
)

// TestSendText_LongReplyIsSplit: a long markdown reply goes out as several
// sendMessage calls, each within Telegram's limit. A big code block used to
// make one chunk run up to 50% past the limit and fail validation. Entities
// must also fit inside the chunk they are sent with.
func TestSendText_LongReplyIsSplit(t *testing.T) {
	for name, text := range coretest.LongReplies(t, core.PlatformTelegram) {
		for _, mode := range []core.ParseMode{core.ParseModeMarkdown, core.ParseModeNone} {
			t.Run(fmt.Sprintf("%s/%s", name, mode), func(t *testing.T) {
				var mu sync.Mutex
				var sent []string
				var problems []string
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if err := r.ParseMultipartForm(1 << 22); err != nil {
						t.Errorf("parse form: %v", err)
					}
					msg := r.FormValue("text")
					var entities []models.MessageEntity
					if e := r.FormValue("entities"); e != "" {
						_ = json.Unmarshal([]byte(e), &entities)
					}
					units := len(utf16.Encode([]rune(msg)))
					mu.Lock()
					sent = append(sent, msg)
					for _, e := range entities {
						if e.Offset < 0 || e.Offset+e.Length > units {
							problems = append(problems, fmt.Sprintf("message %d: entity %s [%d,+%d) outside text of %d units", len(sent)-1, e.Type, e.Offset, e.Length, units))
						}
					}
					n := len(sent)
					mu.Unlock()
					w.Header().Set("Content-Type", "application/json")
					_, _ = fmt.Fprintf(w, `{"ok":true,"result":{"message_id":%d,"date":1700000000,"chat":{"id":1,"type":"private"}}}`, n)
				}))
				t.Cleanup(srv.Close)

				api, err := tgbot.New("123:test", tgbot.WithServerURL(srv.URL), tgbot.WithSkipGetMe())
				if err != nil {
					t.Fatal(err)
				}
				bot := &Bot{
					BaseBot:      core.NewBaseBot(&core.Config{Platform: core.PlatformTelegram}),
					api:          api,
					ctx:          context.Background(),
					messageIDMap: make(map[string]int),
					callbacks:    newCallbackVault(),
				}

				if _, err := bot.sendText(context.Background(), 1, &core.SendMessageOptions{Text: text, ParseMode: mode}); err != nil {
					t.Fatalf("send long reply: %v", err)
				}
				coretest.AssertDelivered(t, core.PlatformTelegram, sent)
				for _, p := range problems {
					t.Error(p)
				}
			})
		}
	}
}
