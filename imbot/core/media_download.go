package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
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

// MaxInboundMedia bounds what a downloader reads into memory for one
// attachment whose bytes must be whole before they are usable (decryption),
// so a huge file fails fast instead of being buffered before the receiver's
// own, smaller limit can refuse it.
const MaxInboundMedia int64 = 64 << 20

// ErrMediaTooLarge is a download that exceeded MaxInboundMedia.
var ErrMediaTooLarge = fmt.Errorf("file too large (over %d MB)", MaxInboundMedia>>20)

// FetchBounded GETs url (with header, if any) and returns at most
// MaxInboundMedia bytes: a larger body, announced or read, is ErrMediaTooLarge.
func FetchBounded(ctx context.Context, client *http.Client, url string, header http.Header) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	for k, v := range header {
		req.Header[k] = v
	}
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download failed: status %d", resp.StatusCode)
	}
	if resp.ContentLength > MaxInboundMedia {
		return nil, ErrMediaTooLarge
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxInboundMedia+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > MaxInboundMedia {
		return nil, ErrMediaTooLarge
	}
	return data, nil
}
