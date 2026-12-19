package slack

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/tingly-dev/tingly-box/imbot/core"
)

// DownloadMedia implements core.MediaDownloader: a Slack file's url_private
// answers only a request with the bot token, so it is fetched through the
// client, streamed as it arrives.
func (b *Bot) DownloadMedia(ctx context.Context, att core.MediaAttachment) (*core.MediaDownload, error) {
	if b.client == nil {
		return nil, fmt.Errorf("Slack bot is not connected")
	}
	if !strings.HasPrefix(att.URL, "https://") {
		return nil, fmt.Errorf("Slack sent no download link for this file")
	}
	pr, pw := io.Pipe()
	go func() {
		pw.CloseWithError(b.client.GetFileContext(ctx, att.URL, pw))
	}()
	return &core.MediaDownload{Body: pr, Size: att.Size}, nil
}
