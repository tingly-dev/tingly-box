package wecom

import (
	"bytes"
	"context"
	"fmt"
	"io"

	"github.com/tingly-dev/tingly-box/imbot/core"
	sdk "github.com/tingly-dev/weixin/v2/wecom"
)

// DownloadMedia implements core.MediaDownloader: a WeCom attachment's URL
// serves AES-encrypted bytes, decrypted with the key its message carried. One
// without a key (an image inside a mixed message, whose key the SDK does not
// keep) cannot be decrypted, and says so rather than storing ciphertext.
func (b *Bot) DownloadMedia(ctx context.Context, att core.MediaAttachment) (*core.MediaDownload, error) {
	key, _ := att.Raw[rawAESKey].(string)
	if key == "" {
		return nil, fmt.Errorf("WeCom did not send the key to decrypt this file")
	}
	if att.URL == "" {
		return nil, fmt.Errorf("WeCom sent no download link for this file")
	}
	got, err := sdk.NewDownloader().DownloadFile(ctx, att.URL, key)
	if err != nil {
		return nil, err
	}
	return &core.MediaDownload{Body: io.NopCloser(bytes.NewReader(got.Buffer)), Filename: got.FileName, Size: int64(len(got.Buffer))}, nil
}
