// Package wecom provides WeCom (Enterprise WeChat) platform bot implementation for ImBot.
package wecom

import (
	"context"

	"github.com/tingly-dev/tingly-box/imbot/core"
	weixinadapter "github.com/tingly-dev/tingly-box/imbot/platform/weixin"
	"github.com/tingly-dev/weixin/v2/types"
)

// Adapter converts types.Message (already translated from WeCom wire format by the SDK)
// to core.Message.
type Adapter struct {
	*weixinadapter.Adapter
}

// NewAdapter creates a new WeCom adapter.
func NewAdapter(config *core.Config) *Adapter {
	return &Adapter{
		Adapter: weixinadapter.NewAdapterForPlatform(config, nil, core.PlatformWecom),
	}
}

// AdaptMessage converts a types.Message to core.Message.
func (a *Adapter) AdaptMessage(ctx context.Context, msg *types.Message) (*core.Message, error) {
	if msg == nil {
		return nil, core.NewAdaptError(core.PlatformWecom, "adapt message", msg, context.Canceled)
	}

	// Determine recipient ID: use chatId from metadata when available (group),
	// otherwise fall back to msg.To.
	recipientID := msg.To
	chatType := mapChatType(msg.ChatType)
	if cid, ok := msg.Metadata["chatId"].(string); ok && cid != "" {
		recipientID = cid
	}

	content := weixinadapter.BuildContent(msg, mapMimeType)
	if mc, ok := content.(*core.MediaContent); ok {
		attachAESKeys(mc, msg.Metadata)
	}

	builder := core.NewMessageBuilder(a.Platform()).
		WithID(msg.MessageID).
		WithTimestamp(msg.Timestamp.Unix()).
		WithSender(msg.SenderID, "", "").
		WithRecipient(recipientID, string(chatType), "").
		WithContent(content).
		WithMetadata("context_token", msg.ContextToken)

	if msg.ReplyToID != "" {
		builder.WithThreadContext(&core.ThreadContext{
			ParentMessageID: msg.ReplyToID,
		})
	}

	return builder.Build(), nil
}

// rawAESKey is the Raw key of a WeCom attachment's decryption key.
const rawAESKey = "wecom_aes_key"

// attachAESKeys gives each attachment the key its bytes are encrypted with.
// The SDK keeps a single image's, file's or video's key in the message
// metadata; a mixed message's images carry none (see Bot.DownloadMedia).
func attachAESKeys(mc *core.MediaContent, meta map[string]interface{}) {
	if len(mc.Media) != 1 {
		return
	}
	for _, k := range []string{"image_aes_key", "file_aes_key", "video_aes_key"} {
		if key, _ := meta[k].(string); key != "" {
			if mc.Media[0].Raw == nil {
				mc.Media[0].Raw = map[string]interface{}{}
			}
			mc.Media[0].Raw[rawAESKey] = key
			mc.Media[0].Raw["platform"] = "wecom"
			return
		}
	}
}

// mapChatType maps SDK ChatType to core ChatType.
func mapChatType(ct types.ChatType) core.ChatType {
	if ct == types.ChatTypeGroup {
		return core.ChatTypeGroup
	}
	return core.ChatTypeDirect
}

// mapMimeType maps WeCom MIME/content type strings to core media type names.
func mapMimeType(mimeType string) string {
	switch mimeType {
	case "image":
		return "image"
	case "video":
		return "video"
	case "voice", "audio":
		return "audio"
	default:
		return "document"
	}
}

// GetMessageLimit returns the character limit for WeCom messages.
func (a *Adapter) GetMessageLimit() int {
	return 4000
}
