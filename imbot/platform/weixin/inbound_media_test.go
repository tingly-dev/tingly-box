package weixin

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/weixin/v2/message"
	"github.com/tingly-dev/weixin/v2/wechat/api"

	"github.com/tingly-dev/tingly-box/imbot/core"
)

// WeChat images and files arrive as encrypted CDN references. The adapter
// keeps the reference and key on the attachment (it used to drop both, so
// the file could not be fetched at all), and DownloadMedia fetches and
// decrypts the bytes.
func TestInboundCDNMediaIsDownloadedAndDecrypted(t *testing.T) {
	key := []byte("0123456789abcdef")
	files := map[string][]byte{"img-param": append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 24)...), "file-param": []byte("%PDF-1.4 report")}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		plain, ok := files[r.URL.Query().Get("encrypted_query_param")]
		if r.URL.Path != "/download" || !ok {
			http.NotFound(w, r)
			return
		}
		enc, err := api.EncryptAesEcb(plain, key)
		require.NoError(t, err)
		_, _ = w.Write(enc)
	}))
	defer srv.Close()

	// The image's key is base64 of the raw bytes; a file's is base64 of
	// their hex, as the iLink server sends them.
	wire := &api.WeixinMessage{MessageID: "1", FromUserID: "u@im.wechat", ItemList: []api.MessageItem{
		{Type: api.MessageItemTypeImage, ImageItem: &api.ImageItem{Media: &api.CDNMedia{EncryptQueryParam: "img-param", AESKey: base64.StdEncoding.EncodeToString(key)}}},
		{Type: api.MessageItemTypeFile, FileItem: &api.FileItem{FileName: "report.pdf", Media: &api.CDNMedia{EncryptQueryParam: "file-param", AESKey: base64.StdEncoding.EncodeToString([]byte(hex.EncodeToString(key)))}}},
	}}
	msg, err := NewAdapter(&core.Config{}, nil).AdaptMessage(context.Background(), message.ConvertInboundMessage(wire, "bot", srv.URL))
	require.NoError(t, err)
	mc, ok := msg.Content.(*core.MediaContent)
	require.True(t, ok, "%#v", msg.Content)
	require.Len(t, mc.Media, 2)
	require.Equal(t, "image", mc.Media[0].Type)
	require.Equal(t, "document", mc.Media[1].Type)
	require.Equal(t, "report.pdf", mc.Media[1].Filename)
	require.Equal(t, "application/pdf", mc.Media[1].MimeType)

	bot := &Bot{}
	for i, want := range [][]byte{files["img-param"], files["file-param"]} {
		got, err := bot.DownloadMedia(context.Background(), mc.Media[i])
		require.NoError(t, err)
		body, _ := io.ReadAll(got.Body)
		require.Equal(t, want, body)
	}

	gone := mc.Media[1]
	gone.Raw = map[string]interface{}{RawEncryptQueryParam: "gone", RawAESKey: gone.Raw[RawAESKey], RawCDNBaseURL: srv.URL}
	_, err = bot.DownloadMedia(context.Background(), gone)
	require.Error(t, err)

	_, err = bot.DownloadMedia(context.Background(), core.MediaAttachment{Type: "image"})
	require.ErrorContains(t, err, "no download reference")
}
