package weixin

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"strings"

	"github.com/tingly-dev/tingly-box/imbot/core"
	"github.com/tingly-dev/weixin/v2/message/cdn"
	"github.com/tingly-dev/weixin/v2/wechat/api"
)

// parseAESKey reads a CDN key as the SDK does: base64 of the 16 raw bytes
// (images) or of their 32-character hex (files, voice, video).
func parseAESKey(s string) ([]byte, error) {
	decoded, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("decode AES key: %w", err)
	}
	if len(decoded) == 16 {
		return decoded, nil
	}
	if len(decoded) == 32 {
		if raw, err := hex.DecodeString(string(decoded)); err == nil {
			return raw, nil
		}
	}
	return nil, fmt.Errorf("AES key must be 16 raw bytes or 32 hex characters, got %d bytes", len(decoded))
}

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
	var url string
	switch {
	case fullURL != "":
		url = fullURL
	case param != "":
		url = cdn.BuildDownloadURL(param, base)
	default:
		return nil, fmt.Errorf("the message carried no download reference for this file")
	}
	if key == "" && param == "" {
		return nil, core.ErrMediaUseURL // a plain link
	}
	// Fetched here rather than with cdn.DownloadAndDecryptBuffer, which reads
	// any size into memory before the receiver's limit could refuse it.
	data, err := core.FetchBounded(ctx, nil, url, nil)
	if err != nil {
		return nil, err
	}
	if key != "" {
		aesKey, err := parseAESKey(key)
		if err != nil {
			return nil, err
		}
		if data, err = api.DecryptAesEcb(data, aesKey); err != nil {
			return nil, fmt.Errorf("decrypt: %w", err)
		}
	}
	return &core.MediaDownload{Body: io.NopCloser(bytes.NewReader(data)), Size: int64(len(data))}, nil
}
