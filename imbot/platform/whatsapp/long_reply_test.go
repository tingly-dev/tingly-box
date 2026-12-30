package whatsapp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/imbot/core"
	"github.com/tingly-dev/tingly-box/imbot/core/coretest"
)

// TestSendText_LongReplyIsSplit: a reply over WhatsApp's limit goes out as
// several messages, each within the limit, instead of being refused.
func TestSendText_LongReplyIsSplit(t *testing.T) {
	for name, text := range coretest.LongReplies(t, core.PlatformWhatsApp) {
		t.Run(name, func(t *testing.T) {
			var mu sync.Mutex
			var sent []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body struct {
					Text struct {
						Body string `json:"body"`
					} `json:"text"`
				}
				_ = json.NewDecoder(r.Body).Decode(&body)
				mu.Lock()
				sent = append(sent, body.Text.Body)
				n := len(sent)
				mu.Unlock()
				_, _ = fmt.Fprintf(w, `{"messages":[{"id":"wamid.%d"}]}`, n)
			}))
			t.Cleanup(srv.Close)
			bot, err := NewWhatsAppBot(&core.Config{
				Platform: core.PlatformWhatsApp,
				Auth:     core.AuthConfig{Type: "token", Token: "test-token"},
				Options:  map[string]interface{}{"apiUrl": srv.URL, "phoneId": "123"},
			})
			require.NoError(t, err)

			if _, err := bot.sendText(context.Background(), "15551234567", &core.SendMessageOptions{Text: text}); err != nil {
				t.Fatalf("send long reply: %v", err)
			}
			coretest.AssertDelivered(t, core.PlatformWhatsApp, sent)
		})
	}
}
