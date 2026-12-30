package discord

import (
	"context"
	"fmt"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/tingly-dev/tingly-box/imbot/core"
)

// Adapter adapts Discord events to core.Message
type Adapter struct {
	*core.BaseAdapter
	session *discordgo.Session
}

// NewAdapter creates a new Discord adapter
func NewAdapter(config *core.Config, session *discordgo.Session) *Adapter {
	return &Adapter{
		BaseAdapter: core.NewBaseAdapter(config),
		session:     session,
	}
}

// Platform returns core.PlatformDiscord
func (a *Adapter) Platform() core.Platform {
	return core.PlatformDiscord
}

// AdaptMessage converts a Discord message create event to core.Message
func (a *Adapter) AdaptMessage(ctx context.Context, m *discordgo.MessageCreate) (*core.Message, error) {
	if m == nil || m.Message == nil {
		return nil, fmt.Errorf("nil message")
	}

	msg := m.Message

	// Ignore messages from bots
	if msg.Author.Bot {
		return nil, fmt.Errorf("ignoring bot message")
	}

	// Determine chat type. GuildID is the event's own signal that this is a
	// guild (multi-person) chat; the channel lookup refines it to a channel or
	// thread. It must never silently fall back to Direct: that would authorize
	// a guild message as a one-to-one peer.
	chatType := a.getChatType(msg.ChannelID, msg.GuildID)

	// Build message using fluent builder
	messageBuilder := core.NewMessageBuilder(core.PlatformDiscord).
		WithID(msg.ID).
		WithTimestamp(msg.Timestamp.Unix()).
		WithRecipient(msg.ChannelID, string(chatType), a.getChannelName(msg.ChannelID)).
		WithSenderFrom(a.extractSender(msg.Author)).
		WithContent(a.extractContent(msg)).
		WithMetadata("raw_message", msg) // Store raw for platform-specific access

	// Add thread context if reply. msg.MessageReference (not the
	// Reference() method, which builds a reference TO this message for
	// others to reply with) is what the gateway populates when THIS
	// message is itself a reply — its MessageID is the replied-to
	// message's ID.
	if ref := msg.MessageReference; ref != nil && ref.MessageID != "" {
		messageBuilder.WithReplyTo(ref.MessageID, ref.MessageID)
	}

	return messageBuilder.Build(), nil
}

// AdaptReaction converts a Discord reaction to core.Message.
//
// A reaction carries the same ChannelID/GuildID as a message, so it must be
// typed the same way. Hardcoding "direct" here made a reaction in a guild
// look like a one-to-one peer: with pairing off its first reactor would be
// auto-paired into a phantom DirectChat instead of being checked against the
// group's GroupActor rules.
//
// The bot does not currently subscribe to MessageReactionAdd (discord.go
// registers only MessageCreate and Ready, and the reaction intents are not in
// the default set), so this path is latent; keeping it truthful means wiring
// reactions later cannot silently reopen the group/direct split.
func (a *Adapter) AdaptReaction(ctx context.Context, emoji *discordgo.MessageReactionAdd) (*core.Message, error) {
	if emoji == nil || emoji.MessageReaction == nil {
		return nil, fmt.Errorf("nil reaction")
	}

	// Get user info
	var sender core.Sender
	if emoji.Member != nil {
		sender = a.extractSender(emoji.Member.User)
	}

	// Get message info
	channelID := emoji.ChannelID
	messageID := emoji.MessageID
	chatType := a.getChatType(channelID, emoji.GuildID)

	messageBuilder := core.NewMessageBuilder(core.PlatformDiscord).
		WithID(messageID).
		WithTimestamp(time.Now().Unix()).
		WithRecipient(channelID, string(chatType), a.getChannelName(channelID)).
		WithSenderFrom(sender).
		WithReactionContent(core.Reaction{
			MessageID: messageID,
			Emoji:     emoji.Emoji.Name,
			Action:    "add",
			UserID:    sender.ID,
		})

	return messageBuilder.Build(), nil
}

// extractSender extracts sender info from Discord User
func (a *Adapter) extractSender(user *discordgo.User) core.Sender {
	if user == nil {
		return core.Sender{ID: "unknown"}
	}

	displayName := user.GlobalName
	if displayName == "" {
		displayName = user.Username
	}
	if user.Discriminator != "" && user.Discriminator != "0000" {
		displayName += "#" + user.Discriminator
	}

	return core.Sender{
		ID:          user.ID,
		Username:    user.Username,
		DisplayName: displayName,
		Avatar:      user.AvatarURL(""),
		Raw:         make(map[string]interface{}),
	}
}

// extractContent extracts content from a Discord message
func (a *Adapter) extractContent(msg *discordgo.Message) core.Content {
	// Create content registry
	registry := core.NewRegistry[*discordgo.Message]()

	// Register handlers in priority order
	registry.Register(core.NewTextHandler(func(m *discordgo.Message) (string, []core.Entity, bool) {
		// With attachments the text is their caption (below); reading it as
		// the message's text dropped the files.
		if m.Content != "" && len(m.Attachments) == 0 {
			// Discord uses markdown by default, extract it as text
			return m.Content, nil, true
		}
		return "", nil, false
	}))

	registry.Register(core.NewMediaHandler("attachment", func(m *discordgo.Message) ([]core.MediaAttachment, string, bool) {
		if len(m.Attachments) > 0 {
			media := make([]core.MediaAttachment, len(m.Attachments))
			for i, att := range m.Attachments {
				media[i] = a.convertAttachment(att)
			}
			// The message's text is the files' caption. (A file's name is
			// on the attachment, not repeated as text.)
			return media, m.Content, true
		}
		return nil, "", false
	}))

	registry.Register(core.NewMediaHandler("embed", func(m *discordgo.Message) ([]core.MediaAttachment, string, bool) {
		if len(m.Embeds) > 0 {
			// Convert embeds to text representation
			text := a.formatEmbeds(m.Embeds)
			return []core.MediaAttachment{{
				Type:  "embed",
				URL:   "",
				Title: m.Embeds[0].Title,
				Raw:   map[string]interface{}{"embeds": m.Embeds},
			}}, text, true
		}
		return nil, "", false
	}))

	// Set default for unknown content
	registry.SetDefault(core.NewSystemHandler("unknown", func(m *discordgo.Message) (string, map[string]interface{}, bool) {
		return "unknown", map[string]interface{}{"message_type": "unsupported"}, true
	}))

	// Handle content
	result, err := registry.Handle(context.Background(), msg)
	if err != nil {
		a.Logger().Error("Failed to extract content: %v", err)
		return core.NewSystemContent("error", map[string]interface{}{"error": err.Error()})
	}

	return result
}

// convertAttachment converts a Discord attachment to core MediaAttachment
func (a *Adapter) convertAttachment(att *discordgo.MessageAttachment) core.MediaAttachment {
	mediaType := "document"

	switch att.ContentType {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		mediaType = "image"
	case "video/mp4", "video/webm", "video/quicktime":
		mediaType = "video"
	case "audio/mpeg", "audio/ogg":
		mediaType = "audio"
	}

	return core.MediaAttachment{
		Type:     mediaType,
		URL:      att.URL,
		MimeType: att.ContentType,
		Filename: att.Filename,
		Size:     int64(att.Size),
		Width:    att.Width,
		Height:   att.Height,
		Raw:      map[string]interface{}{"platform": "discord"},
	}
}

// formatEmbeds converts Discord embeds to text representation
func (a *Adapter) formatEmbeds(embeds []*discordgo.MessageEmbed) string {
	if len(embeds) == 0 {
		return ""
	}

	var text string
	embed := embeds[0]

	if embed.Title != "" {
		text += "**" + embed.Title + "**\n"
	}

	if embed.Description != "" {
		text += embed.Description + "\n"
	}

	for _, field := range embed.Fields {
		text += "\n**" + field.Name + "**\n" + field.Value + "\n"
	}

	if embed.Footer != nil && embed.Footer.Text != "" {
		text += "_" + embed.Footer.Text + "_"
	}

	return text
}

// getChannelName gets the channel name from ID (for display)
func (a *Adapter) getChannelName(channelID string) string {
	// Try to get channel from session state
	if a.session == nil {
		return ""
	}

	channel, err := a.session.State.Channel(channelID)
	if err != nil {
		return ""
	}

	if channel != nil && channel.Name != "" {
		return channel.Name
	}

	return ""
}

// getChatType maps a Discord channel (and the event's guild id) to core
// ChatType. It is deliberately fail-closed: when neither the cached channel
// type nor a guild id establishes what kind of chat this is, it returns
// ChatTypeUnknown rather than Direct, because Direct would let authorization
// treat the sender as a one-to-one peer. A guild id alone still proves a
// multi-person guild chat, so that case is Group even before channel state is
// synchronized.
func (a *Adapter) getChatType(channelID, guildID string) core.ChatType {
	if channelID == "" {
		return core.ChatTypeUnknown
	}

	if a.session != nil && a.session.State != nil {
		if channel, err := a.session.State.Channel(channelID); err == nil && channel != nil {
			switch channel.Type {
			case discordgo.ChannelTypeDM:
				return core.ChatTypeDirect
			case discordgo.ChannelTypeGroupDM:
				// A group DM has several participants, so it is a group, not a
				// one-to-one peer.
				return core.ChatTypeGroup
			case discordgo.ChannelTypeGuildCategory:
				return core.ChatTypeChannel
			default:
				if channel.IsThread() {
					return core.ChatTypeThread
				}
				return core.ChatTypeGroup
			}
		}
	}

	// Channel state is unavailable (for example it has not synced yet). A
	// guild event is still a guild chat; without a guild we cannot tell a DM
	// from a group DM, so do not guess Direct.
	if guildID != "" {
		return core.ChatTypeGroup
	}
	return core.ChatTypeUnknown
}
