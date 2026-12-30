package slack

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/slack-go/slack"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/imbot/core"
)

// url_private answers only with the bot token: DownloadMedia sends it, and a
// refusal surfaces as a read error, never as an empty file.
func TestDownloadMediaSendsTheBotToken(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer xoxb-test" || r.URL.Path != "/files/report.pdf" {
			http.Error(w, "no", http.StatusForbidden)
			return
		}
		_, _ = w.Write([]byte("%PDF-1.4"))
	}))
	defer srv.Close()
	bot := &Bot{BaseBot: core.NewBaseBot(&core.Config{}), client: slack.New("xoxb-test", slack.OptionHTTPClient(srv.Client()), slack.OptionAPIURL(srv.URL+"/"))}

	got, err := bot.DownloadMedia(context.Background(), core.MediaAttachment{URL: srv.URL + "/files/report.pdf"})
	require.NoError(t, err)
	body, err := io.ReadAll(got.Body)
	require.NoError(t, err)
	require.Equal(t, "%PDF-1.4", string(body))

	got, err = bot.DownloadMedia(context.Background(), core.MediaAttachment{URL: srv.URL + "/files/other"})
	require.NoError(t, err)
	_, err = io.ReadAll(got.Body)
	require.Error(t, err)
}
