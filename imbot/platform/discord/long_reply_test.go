package discord

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"

	"github.com/bwmarrin/discordgo"

	"github.com/tingly-dev/tingly-box/imbot/core"
	"github.com/tingly-dev/tingly-box/imbot/core/coretest"
)

// redirectTransport sends every request to a local stub server instead of
// discord.com, keeping the path.
type redirectTransport struct{ target *url.URL }

func (rt redirectTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.URL.Scheme, r.URL.Host = rt.target.Scheme, rt.target.Host
	r.Host = rt.target.Host
	return http.DefaultTransport.RoundTrip(r)
}

// TestSendText_LongReplyIsSplit: a reply over Discord's 2000-character limit
// goes out as several messages, each within the limit, instead of being
// refused before chunking runs.
func TestSendText_LongReplyIsSplit(t *testing.T) {
	for name, text := range coretest.LongReplies(t, core.PlatformDiscord) {
		t.Run(name, func(t *testing.T) {
			var mu sync.Mutex
			var sent []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body struct {
					Content string `json:"content"`
				}
				_ = json.NewDecoder(r.Body).Decode(&body)
				mu.Lock()
				sent = append(sent, body.Content)
				n := len(sent)
				mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				_, _ = fmt.Fprintf(w, `{"id":"%d","channel_id":"C1","timestamp":"2026-12-24T00:00:00Z"}`, n)
			}))
			t.Cleanup(srv.Close)
			target, _ := url.Parse(srv.URL)

			session, err := discordgo.New("Bot test-token")
			if err != nil {
				t.Fatal(err)
			}
			session.Client = &http.Client{Transport: redirectTransport{target}}
			bot := &Bot{
				BaseBot: core.NewBaseBot(&core.Config{Platform: core.PlatformDiscord}),
				session: session,
			}

			if _, err := bot.sendText(context.Background(), "C1", &core.SendMessageOptions{Text: text, ParseMode: core.ParseModeMarkdown}); err != nil {
				t.Fatalf("send long reply: %v", err)
			}
			coretest.AssertDelivered(t, core.PlatformDiscord, sent)
		})
	}
}
