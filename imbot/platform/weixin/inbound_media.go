package weixin

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/tingly-dev/tingly-box/imbot/core"
	"github.com/tingly-dev/weixin/v2/message/cdn"
)

// DownloadMedia implements core.MediaDownloader: WeChat media is encrypted on
// its CDN, so it is fetched by its reference and decrypted with the key the
// message carried. An attachment with neither is a plain link.
func (b *Bot) DownloadMedia(ctx context.Context, att core.MediaAttachment) (*core.MediaDownload, error) {
	return DownloadCDNMedia(ctx, att)
}

// DownloadCDNMedia fetches and decrypts a WeChat CDN attachment built by
// BuildContent; core.ErrMediaUseURL for one that is a plain http(s) link.
func DownloadCDNMedia(ctx context.Context, att core.MediaAttachment) (*core.MediaDownload, error) {
	param, _ := att.Raw[RawEncryptQueryParam].(string)
	key, _ := att.Raw[RawAESKey].(string)
	base, _ := att.Raw[RawCDNBaseURL].(string)
	fullURL := ""
	if strings.HasPrefix(att.URL, "http://") || strings.HasPrefix(att.URL, "https://") {
		fullURL = att.URL
	}
	var data []byte
	var err error
	switch {
	case key != "" && (param != "" || fullURL != ""):
		data, err = cdn.DownloadAndDecryptBuffer(ctx, param, key, base, fullURL)
	case param != "":
		data, err = cdn.DownloadPlainBuffer(ctx, param, base, fullURL)
	case fullURL != "":
		return nil, core.ErrMediaUseURL
	default:
		return nil, fmt.Errorf("the message carried no download reference for this file")
	}
	if err != nil {
		return nil, err
	}
	return &core.MediaDownload{Body: io.NopCloser(bytes.NewReader(data)), Size: int64(len(data))}, nil
}
