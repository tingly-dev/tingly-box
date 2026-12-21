// Package weixin provides Weixin platform bot implementation for ImBot.
package weixin

import (
	"context"
	"fmt"

	"github.com/tingly-dev/tingly-box/imbot/core"
	"github.com/tingly-dev/weixin/v2/types"
)

// Adapter converts Weixin channel messages to core.Message format.
type Adapter struct {
	*core.BaseAdapter
	account  *types.WeChatAccount
	platform core.Platform
}

// NewAdapter creates a new Weixin adapter with the given config and account.
func NewAdapter(config *core.Config, account *types.WeChatAccount) *Adapter {
	return &Adapter{
		BaseAdapter: core.NewBaseAdapter(config),
		account:     account,
		platform:    core.PlatformWeixin,
	}
}

func NewAdapterForPlatform(config *core.Config, account *types.WeChatAccount, platform core.Platform) *Adapter {
	adapter := NewAdapter(config, account)
	adapter.platform = platform
	return adapter
}

// Platform returns core.PlatformWeixin.
func (a *Adapter) Platform() core.Platform {
	return a.platform
}

// AdaptMessage converts a types.Message to core.Message.
func (a *Adapter) AdaptMessage(ctx context.Context, msg *types.Message) (*core.Message, error) {
	if msg == nil {
		return nil, fmt.Errorf("nil message")
	}

	// Extract message metadata
	sessionID, _ := msg.Metadata["session_id"].(string)
	messageType, _ := msg.Metadata["message_type"].(int)
	messageState, _ := msg.Metadata["message_state"].(int)

	// Build message using fluent builder
	messageBuilder := core.NewMessageBuilder(a.Platform()).
		WithID(msg.MessageID).
		WithTimestamp(msg.Timestamp.Unix()).
		WithRecipient(msg.To, string(msg.ChatType), "").
		WithSender(msg.From, "", "").
		WithContent(a.extractContent(msg)).
		WithMetadata("session_id", sessionID).
		WithMetadata("message_type", messageType).
		WithMetadata("message_state", messageState).
		WithMetadata("context_token", msg.ContextToken)

	// Add thread context if available. sessionID (WeChat's CS session) and
	// ReplyToID (the actual reply target) are independent signals — a
	// message can carry a real ReplyToID with an empty sessionID (the
	// upstream SDK itself treats msg.SessionID as sometimes-empty; see
	// message/monitor.go), so gating on sessionID alone silently dropped
	// the reply-to signal bot.ReplyToMessageID depends on.
	if sessionID != "" || msg.ReplyToID != "" {
		threadCtx := &core.ThreadContext{
			ID: sessionID,
		}
		if msg.ReplyToID != "" {
			threadCtx.ParentMessageID = msg.ReplyToID
		}
		messageBuilder.WithThreadContext(threadCtx)
	}

	return messageBuilder.Build(), nil
}

// extractContent extracts the content from a types.Message.
func (a *Adapter) extractContent(msg *types.Message) core.Content {
	return BuildContent(msg, a.mapContentType)
}

func BuildContent(msg *types.Message, mapType func(string) string) core.Content {
	if msg.Text != "" {
		if len(msg.Attachments) > 0 {
			return core.NewMediaContent(buildMediaAttachments(msg.Attachments, mapType), msg.Text)
		}
		return core.NewTextContent(msg.Text)
	}
	if len(msg.Attachments) > 0 {
		return core.NewMediaContent(buildMediaAttachments(msg.Attachments, mapType), "")
	}
	return core.NewSystemContent("unknown", nil)
}

func buildMediaAttachments(attachments []types.Attachment, mapType func(string) string) []core.MediaAttachment {
	media := make([]core.MediaAttachment, 0, len(attachments))
	for _, att := range attachments {
		m := core.MediaAttachment{
			Type:     mapType(resolveAttachmentType(att)),
			URL:      att.URL,
			Filename: att.FileName,
			MimeType: core.MimeTypeByFilename(att.FileName),
			Size:     att.Size,
		}
		// WeChat media lives encrypted on its CDN: the bytes need the
		// reference and the per-message AES key (Bot.DownloadMedia).
		if att.EncryptQueryParam != "" || att.AESKey != "" {
			m.Raw = map[string]interface{}{
				RawEncryptQueryParam: att.EncryptQueryParam,
				RawAESKey:            att.AESKey,
				RawCDNBaseURL:        att.CDNBaseURL,
				"platform":           "weixin",
			}
		}
		media = append(media, m)
	}
	return media
}

// The Raw keys of an encrypted CDN attachment (see Bot.DownloadMedia).
const (
	RawEncryptQueryParam = "weixin_encrypt_query_param"
	RawAESKey            = "weixin_aes_key"
	RawCDNBaseURL        = "weixin_cdn_base_url"
)

func resolveAttachmentType(att types.Attachment) string {
	if att.ContentType != "" {
		return att.ContentType
	}
	return att.MimeType
}

// mapContentType maps Weixin content type to core media type.
func (a *Adapter) mapContentType(contentType string) string {
	switch contentType {
	case "image":
		return "image"
	case "video":
		return "video"
	case "audio":
		return "audio"
	case "file":
		return "document"
	case "voice":
		return "audio"
	default:
		return "document"
	}
}

// BuildReplyTarget builds the reply target from sender/recipient info.
//
// For Weixin, we use the other party's ID as the reply target:
// - If we're the sender (bot), reply to the recipient
// - If we're the recipient, reply to the sender
func (a *Adapter) BuildReplyTarget(senderID, recipientID, sessionID string) string {
	// Check if the sender is the bot (matches our account ID)
	if a.account != nil && senderID == a.account.UserID {
		return recipientID
	}

	return senderID
}

// GetMessageLimit returns the message length limit for Weixin (2048 bytes).
func (a *Adapter) GetMessageLimit() int {
	return 2048
}

// ShouldChunkText reports whether text should be chunked.
func (a *Adapter) ShouldChunkText(text string) bool {
	return len([]rune(text)) > a.GetMessageLimit()
}
