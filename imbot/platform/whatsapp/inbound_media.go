package whatsapp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/tingly-dev/tingly-box/imbot/core"
)

// rawMediaID is the Raw key of an inbound attachment's Graph API media id.
const rawMediaID = "whatsapp_media_id"

func mediaAttachment(kind string, m *whatsappInboundMedia) core.MediaAttachment {
	return core.MediaAttachment{
		Type:     kind,
		URL:      m.ID,
		MimeType: m.MimeType,
		Filename: m.Filename,
		Raw:      map[string]interface{}{rawMediaID: m.ID, "platform": "whatsapp"},
	}
}

// DownloadMedia implements core.MediaDownloader: an inbound file is a media
// id. GET /{media-id} returns a short-lived URL, which also needs the token.
func (b *Bot) DownloadMedia(ctx context.Context, att core.MediaAttachment) (*core.MediaDownload, error) {
	id, _ := att.Raw[rawMediaID].(string)
	if id == "" {
		return nil, core.ErrMediaUseURL
	}
	var info struct {
		URL      string `json:"url"`
		MimeType string `json:"mime_type"`
		FileSize int64  `json:"file_size"`
	}
	resp, err := b.authedGet(ctx, strings.TrimRight(b.apiURL, "/")+"/"+id)
	if err != nil {
		return nil, err
	}
	err = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&info)
	resp.Body.Close()
	if err != nil || info.URL == "" {
		return nil, fmt.Errorf("WhatsApp media %s: no download URL", id)
	}
	// The token goes only to an https URL, never to a plain-http one.
	if !strings.HasPrefix(info.URL, "https://") && !strings.HasPrefix(info.URL, strings.TrimRight(b.apiURL, "/")+"/") {
		return nil, fmt.Errorf("WhatsApp media %s: refusing a non-https download URL", id)
	}
	file, err := b.authedGet(ctx, info.URL)
	if err != nil {
		return nil, err
	}
	return &core.MediaDownload{Body: file.Body, MimeType: info.MimeType, Size: info.FileSize}, nil
}

// authedGet GETs url with the bot token; a non-200 answer is an error.
func (b *Bot) authedGet(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+b.apiKey)
	client := b.client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("WhatsApp media download failed: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("WhatsApp media download failed: status %d", resp.StatusCode)
	}
	return resp, nil
}
