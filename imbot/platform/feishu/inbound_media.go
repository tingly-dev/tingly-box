package feishu

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"

	"github.com/tingly-dev/tingly-box/imbot/core"
)

// An inbound Feishu attachment is a key (image_key / file_key), not a link:
// only the message-resource API, called with the message's ID and the bot's
// tenant token, returns its bytes. These Raw keys carry what that call needs
// from the adapter to DownloadMedia.
const (
	rawMessageID    = "feishu_message_id"
	rawResourceKey  = "feishu_file_key"
	rawResourceType = "feishu_resource_type" // "image" or "file", the API's type parameter
)

// inboundContent reads a message's content (the JSON string an
// im.message.receive_v1 event carries) by its type: text is text, a picture,
// file, audio or video is a MediaContent of resource keys, and rich text
// (post) is its text plus the pictures and files inside it. A type the bot
// cannot read is unsupported, never the raw JSON as if the user had typed it.
func inboundContent(msgType, content, messageID string) core.Content {
	var m map[string]any
	if err := json.Unmarshal([]byte(content), &m); err != nil {
		if msgType == "text" {
			return core.NewTextContent(content)
		}
		return core.NewSystemContent("unsupported", map[string]any{"message_type": msgType})
	}
	str := func(key string) string { s, _ := m[key].(string); return s }
	switch msgType {
	case "text":
		return core.NewTextContent(str("text"))
	case "image":
		if key := str("image_key"); key != "" {
			return core.NewMediaContent([]core.MediaAttachment{resourceAttachment("image", key, "", messageID)}, "")
		}
	case "file":
		if key := str("file_key"); key != "" {
			return core.NewMediaContent([]core.MediaAttachment{resourceAttachment("document", key, str("file_name"), messageID)}, "")
		}
	case "audio":
		if key := str("file_key"); key != "" {
			return core.NewMediaContent([]core.MediaAttachment{resourceAttachment("audio", key, "", messageID)}, "")
		}
	case "media":
		if key := str("file_key"); key != "" {
			return core.NewMediaContent([]core.MediaAttachment{resourceAttachment("video", key, str("file_name"), messageID)}, "")
		}
	case "post":
		text, media := readPost(m, messageID)
		if len(media) > 0 {
			return core.NewMediaContent(media, text)
		}
		if text != "" {
			return core.NewTextContent(text)
		}
	}
	return core.NewSystemContent("unsupported", map[string]any{"message_type": msgType})
}

// resourceAttachment is one key-addressed attachment of message messageID.
func resourceAttachment(kind, key, name, messageID string) core.MediaAttachment {
	resType := "file"
	if kind == "image" {
		resType = "image"
	}
	return core.MediaAttachment{
		Type:     kind,
		URL:      key,
		Filename: name,
		MimeType: core.MimeTypeByFilename(name),
		Raw:      map[string]any{rawMessageID: messageID, rawResourceKey: key, rawResourceType: resType, "platform": "feishu"},
	}
}

// readPost is a rich-text message's text (title first, one line per
// paragraph) and the pictures and videos in it. A received post is
// {"title":..., "content":[[elements]]}; a sent one wraps that in a locale
// ("zh_cn"), which is read too.
func readPost(m map[string]any, messageID string) (string, []core.MediaAttachment) {
	if _, ok := m["content"]; !ok {
		for _, v := range m {
			if inner, ok := v.(map[string]any); ok {
				if _, ok := inner["content"]; ok {
					m = inner
					break
				}
			}
		}
	}
	var lines []string
	if title, _ := m["title"].(string); title != "" {
		lines = append(lines, title)
	}
	var media []core.MediaAttachment
	rows, _ := m["content"].([]any)
	for _, r := range rows {
		elems, _ := r.([]any)
		var line strings.Builder
		for _, e := range elems {
			el, _ := e.(map[string]any)
			s := func(key string) string { v, _ := el[key].(string); return v }
			switch s("tag") {
			case "text", "a", "code_block", "md":
				line.WriteString(s("text"))
			case "at":
				if name := s("user_name"); name != "" {
					line.WriteString("@" + name)
				}
			case "img":
				if key := s("image_key"); key != "" {
					media = append(media, resourceAttachment("image", key, "", messageID))
				}
			case "media":
				if key := s("file_key"); key != "" {
					media = append(media, resourceAttachment("video", key, s("file_name"), messageID))
				}
			}
		}
		if t := strings.TrimSpace(line.String()); t != "" {
			lines = append(lines, t)
		}
	}
	return strings.Join(lines, "\n"), media
}

// DownloadMedia implements core.MediaDownloader: a key-addressed attachment
// comes from GET /open-apis/im/v1/messages/:message_id/resources/:file_key.
func (b *Bot) DownloadMedia(ctx context.Context, att core.MediaAttachment) (*core.MediaDownload, error) {
	messageID, _ := att.Raw[rawMessageID].(string)
	key, _ := att.Raw[rawResourceKey].(string)
	resType, _ := att.Raw[rawResourceType].(string)
	if key == "" {
		return nil, core.ErrMediaUseURL
	}
	if messageID == "" || resType == "" {
		return nil, fmt.Errorf("%s attachment %q has no message to download it from", b.domain, key)
	}
	if b.client == nil {
		return nil, fmt.Errorf("%s bot is not connected", b.domain)
	}
	resp, err := b.client.MessageResource.Get(ctx, larkim.NewGetMessageResourceReqBuilder().
		MessageId(messageID).FileKey(key).Type(resType).Build())
	if err != nil {
		return nil, err
	}
	if !resp.Success() {
		return nil, fmt.Errorf("%s message resource: code %d: %s", b.domain, resp.Code, resp.Msg)
	}
	if resp.File == nil {
		return nil, fmt.Errorf("%s message resource: empty response", b.domain)
	}
	out := &core.MediaDownload{Body: io.NopCloser(resp.File), Filename: resp.FileName}
	if resp.ApiResp != nil {
		out.MimeType = resp.Header.Get("Content-Type")
	}
	return out, nil
}
