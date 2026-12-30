package wecom

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/weixin/v2/types"

	"github.com/tingly-dev/tingly-box/imbot/core"
)

func encryptWecom(t *testing.T, plain, key []byte) []byte {
	block, err := aes.NewCipher(key)
	require.NoError(t, err)
	pad := 32 - len(plain)%32
	data := append(append([]byte{}, plain...), bytes.Repeat([]byte{byte(pad)}, pad)...)
	out := make([]byte, len(data))
	cipher.NewCBCEncrypter(block, key[:aes.BlockSize]).CryptBlocks(out, data)
	return out
}

// A WeCom image's URL serves encrypted bytes; the message's key goes onto
// the attachment and DownloadMedia decrypts with it. One without a key is
// refused rather than stored as ciphertext.
func TestInboundMediaIsDecryptedWithTheMessageKey(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	png := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 40)...)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(encryptWecom(t, png, key))
	}))
	defer srv.Close()

	in := &types.Message{MessageID: "m1", SenderID: "u1", Attachments: []types.Attachment{{URL: srv.URL + "/img", MimeType: "image"}},
		Metadata: map[string]interface{}{"image_aes_key": base64.StdEncoding.EncodeToString(key)}}
	msg, err := NewAdapter(&core.Config{}).AdaptMessage(context.Background(), in)
	require.NoError(t, err)
	mc := msg.Content.(*core.MediaContent)
	require.Equal(t, "image", mc.Media[0].Type)

	bot := &Bot{}
	got, err := bot.DownloadMedia(context.Background(), mc.Media[0])
	require.NoError(t, err)
	body, _ := io.ReadAll(got.Body)
	require.Equal(t, png, body)

	_, err = bot.DownloadMedia(context.Background(), core.MediaAttachment{Type: "image", URL: srv.URL + "/img"})
	require.ErrorContains(t, err, "key")
}
