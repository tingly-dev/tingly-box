package core

import (
	"context"
	"errors"
	"io"
)

// ErrMediaUseURL is what DownloadMedia returns for an attachment that is a
// plain link the receiver can GET itself (an http(s) or tgfile:// URL that
// needs no credentials); the receiver then downloads its URL.
var ErrMediaUseURL = errors.New("imbot: download the attachment's URL")

// MediaDownloader is implemented by a bot whose inbound attachments cannot be
// fetched with a plain GET of their URL: the platform hands out a key that
// only its API turns into bytes (Feishu's image_key / file_key), a link that
// needs the bot's token (Slack's url_private, WhatsApp's media id), or
// encrypted bytes that need a per-message key (WeChat and WeCom CDN media).
//
// The receiver of an inbound MediaContent calls DownloadMedia for each
// attachment when the bot implements it, and GETs the URL itself otherwise
// (or when DownloadMedia returns ErrMediaUseURL).
// What a download needs travels in the attachment (URL and Raw), so the
// adapter that built the attachment is the only place that knows it.
type MediaDownloader interface {
	DownloadMedia(ctx context.Context, att MediaAttachment) (*MediaDownload, error)
}

// MediaDownload is an attachment's content. The caller reads and closes Body.
// MimeType and Filename are what the platform said about the bytes when the
// attachment did not; either may be empty, and the caller then names and
// types the file from its bytes.
type MediaDownload struct {
	Body     io.ReadCloser
	MimeType string
	Filename string
	// Size is the length the platform announced, or 0 when unknown. The
	// caller enforces its own limit on the bytes it reads either way.
	Size int64
}
