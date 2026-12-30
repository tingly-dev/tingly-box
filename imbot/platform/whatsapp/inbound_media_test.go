package whatsapp

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/imbot/core"
	"github.com/tingly-dev/tingly-box/imbot/core/coretest"
)

// An image or document message arrives as an attachment naming its media id,
// which DownloadMedia trades for the file with the token; other types arrive
// as unsupported instead of being dropped.
func TestInboundMediaIsDownloadedByMediaID(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "Bearer test-token", r.Header.Get("Authorization"))
		switch r.URL.Path {
		case "/media-1":
			fmt.Fprintf(w, `{"url":"%s/blob/1","mime_type":"application/pdf","file_size":8}`, srv.URL)
		case "/blob/1":
			fmt.Fprint(w, "%PDF-1.4")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	bot := newTestBot(t)
	bot.apiURL = srv.URL
	ch := make(chan core.Message, 2)
	bot.OnMessage(func(msg core.Message) { ch <- msg })

	payload := `{"object":"whatsapp_business_account","entry":[{"changes":[{"field":"messages","value":{"messages":[
		{"from":"1555","id":"w1","timestamp":"1700000000","type":"document","document":{"id":"media-1","mime_type":"application/pdf","filename":"report.pdf","caption":"read this"}}
	]}}]}]}`
	require.NoError(t, bot.HandleWebhook([]byte(payload)))
	got := coretest.WaitForMessage(t, ch)
	mc, ok := got.Content.(*core.MediaContent)
	require.True(t, ok, "%#v", got.Content)
	require.Equal(t, "read this", mc.Caption)
	require.Equal(t, "report.pdf", mc.Media[0].Filename)

	dl, err := bot.DownloadMedia(context.Background(), mc.Media[0])
	require.NoError(t, err)
	body, _ := io.ReadAll(dl.Body)
	dl.Body.Close()
	require.Equal(t, "%PDF-1.4", string(body))
	require.Equal(t, "application/pdf", dl.MimeType)

	_, err = bot.DownloadMedia(context.Background(), mediaAttachment("image", &whatsappInboundMedia{ID: "gone"}))
	require.ErrorContains(t, err, "status 404")

	audio := `{"object":"whatsapp_business_account","entry":[{"changes":[{"field":"messages","value":{"messages":[
		{"from":"1555","id":"w2","timestamp":"1700000000","type":"audio","audio":{"id":"media-2"}}]}}]}]}`
	require.NoError(t, bot.HandleWebhook([]byte(audio)))
	got = coretest.WaitForMessage(t, ch)
	require.Equal(t, "system", got.Content.ContentType(), "an audio message is reported unsupported")
}
