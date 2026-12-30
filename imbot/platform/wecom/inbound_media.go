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
	// Fetched here, bounded, rather than with the SDK's Downloader, which
	// reads any size into memory before the receiver's limit could refuse it.
	enc, err := core.FetchBounded(ctx, nil, att.URL, nil)
	if err != nil {
		return nil, err
	}
	data, err := sdk.DecryptFile(enc, key)
	if err != nil {
		return nil, fmt.Errorf("decrypt: %w", err)
	}
	return &core.MediaDownload{Body: io.NopCloser(bytes.NewReader(data)), Size: int64(len(data))}, nil
}
