package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	tgbot "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"github.com/tingly-dev/tingly-box/imbot/core"
	"github.com/tingly-dev/tingly-box/imbot/markdown"
	"golang.org/x/net/proxy"
)

// Bot implements the Telegram bot
type Bot struct {
	*core.BaseBot
	api          *tgbot.Bot
	adapter      *Adapter // Local adapter for message conversion
	ctx          context.Context
	cancel       context.CancelFunc
	wg           sync.WaitGroup
	mu           sync.RWMutex
	messageIDMap map[string]int // chatID -> last message ID
	// callbacks encodes outbound action payloads into callback_data and
	// resolves them again on the way back. See callback_codec.go.
	callbacks *callbackVault
	// username is the bot's own @name, read when it connects; empty until then.
	username string
}

type MenuButtonType string

const (
	MenuButtonTypeDefault  MenuButtonType = "default"
	MenuButtonTypeCommands MenuButtonType = "commands"
	MenuButtonTypeWebApp   MenuButtonType = "web_app"
)

type MenuButtonConfig struct {
	Type MenuButtonType
	Text string
	URL  string
}

// NewTelegramBot creates a new Telegram bot
func NewTelegramBot(config *core.Config) (*Bot, error) {
	if err := config.Validate(); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}

	if config.Auth.Type != "token" {
		return nil, core.NewAuthFailedError(config.Platform, "telegram requires token auth", nil)
	}

	token, err := config.Auth.GetToken()
	if err != nil {
		return nil, core.NewAuthFailedError(config.Platform, "failed to get token", err)
	}

	proxyURL := config.GetOptionString("proxy", "")
	debug := config.GetOptionBool("debug", false)

	opts := []tgbot.Option{}

	if proxyURL != "" {
		parsed, err := url.Parse(proxyURL)
		if err != nil {
			return nil, core.NewAuthFailedError(core.PlatformTelegram, "invalid proxy url", err)
		}
		switch strings.ToLower(parsed.Scheme) {
		case "socks5", "socks5h":
			dialer, err := proxy.FromURL(parsed, proxy.Direct)
			if err != nil {
				return nil, core.NewAuthFailedError(core.PlatformTelegram, "invalid socks5 proxy", err)
			}
			client := &http.Client{
				Transport: &http.Transport{
					DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
						return dialer.Dial(network, addr)
					},
				},
			}
			opts = append(opts, tgbot.WithHTTPClient(time.Second*30, client))
		case "http", "https":
			client := &http.Client{
				Transport: &http.Transport{
					Proxy: http.ProxyURL(parsed),
				},
			}
			opts = append(opts, tgbot.WithHTTPClient(time.Second*30, client))
		default:
			return nil, core.NewAuthFailedError(core.PlatformTelegram, "unsupported proxy scheme", fmt.Errorf("%s", parsed.Scheme))
		}
	}

	if debug {
		opts = append(opts, tgbot.WithDebug())
	}

	api, err := tgbot.New(token, opts...)
	if err != nil {
		return nil, core.NewAuthFailedError(core.PlatformTelegram, "failed to create telegram bot", err)
	}

	bot := &Bot{
		BaseBot:      core.NewBaseBot(config),
		api:          api,
		messageIDMap: make(map[string]int),
		callbacks:    newCallbackVault(),
	}

	return bot, nil
}

// Connect connects to Telegram
func (b *Bot) Connect(ctx context.Context) error {
	b.ctx, b.cancel = context.WithCancel(ctx)

	// Initialize adapter for message conversion
	b.adapter = NewAdapter(b.Config(), b.api)

	// Register handlers - use MatchTypePrefix with empty pattern to match all messages
	b.api.RegisterHandler(tgbot.HandlerTypeMessageText, "", tgbot.MatchTypePrefix, b.handleMessageUpdate)
	b.api.RegisterHandler(tgbot.HandlerTypeCallbackQueryData, "", tgbot.MatchTypePrefix, b.handleCallbackQueryUpdate)

	b.MarkConnected(true)

	// Get bot info
	me, err := b.api.GetMe(b.ctx)
	if err != nil {
		b.Logger().Error("Failed to get bot info: %v", err)
	} else {
		b.mu.Lock()
		b.username = me.Username
		b.mu.Unlock()
		b.Logger().Info("Telegram bot connected: @%s", me.Username)
		if me.Username != "" {
			b.SetAccountName("@" + me.Username)
		}
	}

	b.MarkReady()

	// Start receiving messages
	b.wg.Add(1)
	go func() {
		defer b.wg.Done()
		defer b.RecoverLoop("update loop")
		b.api.Start(b.ctx)
	}()

	return nil
}

// handleMessageUpdate handles incoming message updates
func (b *Bot) handleMessageUpdate(ctx context.Context, api *tgbot.Bot, update *models.Update) {
	defer b.RecoverCallback("message")
	if update.Message == nil {
		return
	}

	// Store chat ID for reaction
	b.mu.Lock()
	b.messageIDMap[strconv.FormatInt(update.Message.Chat.ID, 10)] = update.Message.ID
	b.mu.Unlock()

	coreMessage, err := b.adapter.AdaptMessage(b.ctx, update.Message)
	if err != nil {
		b.Logger().Error("Failed to adapt message: %v", err)
		return
	}

	// With several bots in one group a command is addressed by name
	// ("/new@otherbot"); it is not this bot's to run or answer.
	b.mu.RLock()
	own := b.username
	b.mu.RUnlock()
	if coreMessage.IsGroupMessage() && addressedToOtherBot(coreMessage.GetText(), own) {
		return
	}

	b.EmitMessage(*coreMessage)
}

// addressedToOtherBot reports whether text is a command with another bot's
// name on it. own is this bot's @name; while it is unknown nothing is filtered.
func addressedToOtherBot(text, own string) bool {
	head, _, _ := strings.Cut(strings.TrimSpace(text), " ")
	if own == "" || !strings.HasPrefix(head, "/") {
		return false
	}
	_, target, found := strings.Cut(head, "@")
	return found && target != "" && !strings.EqualFold(target, own)
}

// handleCallbackQueryUpdate handles incoming callback query updates
func (b *Bot) handleCallbackQueryUpdate(ctx context.Context, api *tgbot.Bot, update *models.Update) {
	defer b.RecoverCallback("callback query")
	if update.CallbackQuery == nil {
		return
	}

	query := update.CallbackQuery
	b.Logger().Debug("Received callback query from %d: %s", query.From.ID, query.Data)

	// Resolve the wire encoding back into payload segments before anyone
	// downstream sees it. A token that no longer resolves is reported to the
	// user rather than emitted as a message nothing will match: an inert
	// button is indistinguishable from a broken bot.
	payload, ok := b.callbacks.decodeCallbackData(query.Data)
	if !ok {
		b.Logger().Debug("Callback token %s no longer resolves", query.Data)
		b.answerCallbackQuery(query.ID, expiredButtonNotice)
		return
	}

	coreMessage, err := b.adapter.AdaptCallback(b.ctx, query)
	if err != nil {
		b.Logger().Error("Failed to adapt callback: %v", err)
		return
	}
	coreMessage.Payload = payload
	// Consumers still reading the flat form get the resolved payload, not the
	// token that stood in for it on the wire.
	if coreMessage.Metadata != nil {
		coreMessage.Metadata["callback_data"] = payload.FlatCallbackData()
	}

	b.EmitMessage(*coreMessage)

	// Answer the callback query to remove loading state
	b.answerCallbackQuery(query.ID, "")
}

// answerCallbackQuery clears the button's loading spinner, optionally showing
// the user a notice. Telegram requires this within roughly 15 seconds or the
// button spins on the client.
func (b *Bot) answerCallbackQuery(queryID, text string) {
	_, _ = b.api.AnswerCallbackQuery(b.ctx, &tgbot.AnswerCallbackQueryParams{
		CallbackQueryID: queryID,
		Text:            text,
	})
}

// Disconnect disconnects from Telegram
func (b *Bot) Disconnect(ctx context.Context) error {
	if b.cancel != nil {
		b.cancel()
	}

	b.wg.Wait()

	b.MarkDisconnected()
	b.Logger().Info("Telegram bot disconnected")

	return nil
}

// SendMessage sends a message
func (b *Bot) SendMessage(ctx context.Context, target string, opts *core.SendMessageOptions) (*core.SendResult, error) {
	if err := b.EnsureReady(); err != nil {
		return nil, err
	}

	// Segments (e.g. interleaved body + thinking) authoritative when set:
	// flatten to Text/ParseMode so the existing text path renders them.
	// Thinking segments render as a quoted block (Dimmed) — Telegram's native
	// collapsible RichBlock is a future enhancement.
	core.ResolveTextFromSegments(opts, core.GetPlatformCapabilities(core.PlatformTelegram).EffectiveThinkingRender())

	// Parse target as chat ID
	chatID, err := strconv.ParseInt(target, 10, 64)
	if err != nil {
		return nil, core.NewInvalidTargetError(core.PlatformTelegram, target, "invalid chat ID")
	}

	// Handle text message
	if opts.Text != "" {
		return b.sendText(ctx, chatID, opts)
	}

	// Handle media
	if len(opts.Media) > 0 {
		return b.sendMedia(ctx, chatID, opts)
	}

	return nil, core.NewBotError(core.ErrUnknown, "no content to send", false)
}

// SendText sends a text message
func (b *Bot) SendText(ctx context.Context, target string, text string) (*core.SendResult, error) {
	return b.SendMessage(ctx, target, &core.SendMessageOptions{
		Text: text,
	})
}

// SendMedia sends media
func (b *Bot) SendMedia(ctx context.Context, target string, media []core.MediaAttachment) (*core.SendResult, error) {
	return b.SendMessage(ctx, target, &core.SendMessageOptions{
		Media: media,
	})
}

// React reacts to a message
func (b *Bot) React(ctx context.Context, messageID string, emoji string) error {
	if err := b.EnsureReady(); err != nil {
		return err
	}

	// Get chat ID from context
	b.mu.RLock()
	var chatID int64
	for k, v := range b.messageIDMap {
		id, _ := strconv.ParseInt(k, 10, 64)
		if v != 0 {
			chatID = id
			break
		}
	}
	b.mu.RUnlock()

	if chatID == 0 {
		return core.NewBotError(core.ErrInvalidTarget, "chat ID not found", false)
	}

	msgID, err := strconv.Atoi(messageID)
	if err != nil {
		return core.NewBotError(core.ErrInvalidTarget, "invalid message ID", false)
	}

	_, err = b.api.SetMessageReaction(b.ctx, &tgbot.SetMessageReactionParams{
		ChatID:    chatID,
		MessageID: msgID,
		Reaction: []models.ReactionType{
			{
				Type: models.ReactionTypeTypeEmoji,
				ReactionTypeEmoji: &models.ReactionTypeEmoji{
					Type:  models.ReactionTypeTypeEmoji,
					Emoji: emoji,
				},
			},
		},
	})
	return err
}

// EditMessage edits a message
func (b *Bot) EditMessage(ctx context.Context, messageID string, text string) error {
	if err := b.EnsureReady(); err != nil {
		return err
	}

	b.Logger().Debug("Edit message: %s", messageID)
	return nil
}

// EditMessageWithKeyboard edits a message with text and inline keyboard
func (b *Bot) EditMessageWithKeyboard(ctx interface{}, chatID string, messageID string, text string, keyboard *models.InlineKeyboardMarkup) error {
	// The ctx parameter is a historical any-typed placeholder that was never
	// used; the bot's own context is what drives the call. Kept for the
	// existing interface — new code goes through Restate.
	return b.editMessageText(b.ctx, chatID, messageID, text, keyboard)
}

// editMessageText replaces a message's body and inline keyboard. A nil
// keyboard removes the controls, which is how Telegram's editMessageText
// behaves when no reply markup is supplied.
func (b *Bot) editMessageText(ctx context.Context, chatID string, messageID string, text string, keyboard *models.InlineKeyboardMarkup) error {
	if err := b.EnsureReady(); err != nil {
		return err
	}

	chatIDInt, err := strconv.ParseInt(chatID, 10, 64)
	if err != nil {
		return core.NewInvalidTargetError(core.PlatformTelegram, chatID, "invalid chat ID")
	}
	msgIDInt, err := strconv.Atoi(messageID)
	if err != nil {
		return core.NewInvalidTargetError(core.PlatformTelegram, messageID, "invalid message ID")
	}

	_, err = b.api.EditMessageText(ctx, &tgbot.EditMessageTextParams{
		ChatID:      chatIDInt,
		MessageID:   msgIDInt,
		Text:        escapeMarkdownV2(text),   // Apply MarkdownV2 escaping
		ParseMode:   models.ParseModeMarkdown, // Use this for MarkdownV2
		ReplyMarkup: keyboard,
	})
	if err != nil {
		return core.WrapError(err, core.PlatformTelegram, core.ErrPlatformError)
	}

	b.UpdateLastActivity()
	return nil
}

// RemoveMessageKeyboard removes the inline keyboard from a message
func (b *Bot) RemoveMessageKeyboard(ctx interface{}, chatID string, messageID string) error {
	// An empty inline keyboard is how Telegram expresses "no controls".
	return b.editReplyMarkup(b.ctx, chatID, messageID, &models.InlineKeyboardMarkup{
		InlineKeyboard: [][]models.InlineKeyboardButton{},
	})
}

// editReplyMarkup swaps a message's inline keyboard without touching its body.
func (b *Bot) editReplyMarkup(ctx context.Context, chatID string, messageID string, markup *models.InlineKeyboardMarkup) error {
	if err := b.EnsureReady(); err != nil {
		return err
	}

	chatIDInt, err := strconv.ParseInt(chatID, 10, 64)
	if err != nil {
		return core.NewInvalidTargetError(core.PlatformTelegram, chatID, "invalid chat ID")
	}
	msgIDInt, err := strconv.Atoi(messageID)
	if err != nil {
		return core.NewInvalidTargetError(core.PlatformTelegram, messageID, "invalid message ID")
	}

	_, err = b.api.EditMessageReplyMarkup(ctx, &tgbot.EditMessageReplyMarkupParams{
		ChatID:      chatIDInt,
		MessageID:   msgIDInt,
		ReplyMarkup: markup,
	})
	if err != nil {
		return core.WrapError(err, core.PlatformTelegram, core.ErrPlatformError)
	}

	b.UpdateLastActivity()
	return nil
}

// DeleteMessage deletes a message
func (b *Bot) DeleteMessage(ctx context.Context, messageID string) error {
	if err := b.EnsureReady(); err != nil {
		return err
	}

	// Need chat ID and message ID - for now this is a placeholder
	b.Logger().Debug("Delete message: %s", messageID)
	return nil
}

// PlatformInfo returns platform information
func (b *Bot) PlatformInfo() *core.PlatformInfo {
	return core.NewPlatformInfoFor(core.PlatformTelegram)
}

// textChunk is one outgoing message of a split text send.
type textChunk struct {
	text      string
	parseMode models.ParseMode
	entities  []models.MessageEntity
}

// telegramTextChunks formats opts and splits the result into messages of at
// most limit characters.
//
//   - With entities (markdown converted to entities, or caller-supplied), the
//     formatted text is split and each entity is clipped to the chunks it
//     overlaps, with offsets rebased; a code block cut in two stays a code
//     block in both messages.
//   - The MarkdownV2 escape fallback splits the source before escaping, with
//     half the budget, since escaping can at most double the length and a
//     split must not separate a backslash from the character it escapes.
//   - Otherwise the text is split by core.ChunkText.
func telegramTextChunks(opts *core.SendMessageOptions, limit int) []textChunk {
	text, parseMode, entities := telegramFormattedText(opts)
	if len(entities) > 0 {
		return splitWithEntities(text, entities, limit)
	}
	if opts.ParseMode == core.ParseModeMarkdown && parseMode == models.ParseModeMarkdown {
		var out []textChunk
		for _, c := range core.ChunkText(opts.Text, limit/2) {
			out = append(out, textChunk{text: escapeMarkdownV2(c), parseMode: parseMode})
		}
		return out
	}
	var out []textChunk
	for _, c := range core.ChunkText(text, limit) {
		out = append(out, textChunk{text: c, parseMode: parseMode})
	}
	return out
}

// splitWithEntities splits text and its entities with markdown.SplitEntities,
// which works in UTF-16 units like Telegram's entity offsets. SplitEntities
// only rewrites Offset and Length, so each entity's index rides in Type and
// the original entity (URL, language, custom emoji) is restored from it.
func splitWithEntities(text string, entities []models.MessageEntity, limit int) []textChunk {
	carriers := make([]markdown.MessageEntity, len(entities))
	for i, e := range entities {
		carriers[i] = markdown.MessageEntity{Type: strconv.Itoa(i), Offset: e.Offset, Length: e.Length}
	}
	parts := markdown.SplitEntities(text, carriers, limit)
	out := make([]textChunk, 0, len(parts))
	for _, p := range parts {
		chunk := textChunk{text: p.Text}
		for _, c := range p.Entities {
			idx, err := strconv.Atoi(c.Type)
			if err != nil || idx < 0 || idx >= len(entities) {
				continue
			}
			e := entities[idx]
			e.Offset, e.Length = c.Offset, c.Length
			chunk.entities = append(chunk.entities, e)
		}
		out = append(out, chunk)
	}
	return out
}

// telegramFormattedText applies the same formatting to messages and captions.
func telegramFormattedText(opts *core.SendMessageOptions) (string, models.ParseMode, []models.MessageEntity) {
	var parseMode models.ParseMode
	var text string = opts.Text
	var entities []models.MessageEntity

	// Priority: Entities > ParseMode
	// If entities are provided, use them directly (no parse_mode)
	if len(opts.Entities) > 0 {
		// Convert core.Entity to Telegram MessageEntity
		entities = convertEntitiesToTelegram(opts.Entities)
	} else if opts.ParseMode != "" {
		// Fall back to parse_mode
		switch opts.ParseMode {
		case core.ParseModeMarkdown:
			// 内部迁移：使用新的 markdown entity 模块
			// 如果转换失败，降级到 MarkdownV2 escape
			if result, err := markdown.Convert(text); err == nil {
				text = result.Text
				entities = convertEntitiesToTelegram(markdown.ToIMBotEntities(result.Entities))
			} else {
				// 转换失败，降级到 MarkdownV2 escape
				parseMode = models.ParseModeMarkdown
				text = escapeMarkdownV2(text)
			}
		case core.ParseModeMarkdownLegacy:
			// Legacy: Use MarkdownV1 (backward compatibility)
			parseMode = models.ParseModeMarkdownV1
		case core.ParseModeHTML:
			parseMode = models.ParseModeHTML
		}
	}

	return text, parseMode, entities
}

// sendText sends a text message.
func (b *Bot) sendText(ctx context.Context, chatID int64, opts *core.SendMessageOptions) (*core.SendResult, error) {
	// A long reply goes out as several messages, each within the limit and
	// each carrying only its own entities.
	chunks := telegramTextChunks(opts, b.GetMessageLimit())
	for _, chunk := range chunks {
		if err := b.ValidateTextLength(chunk.text); err != nil {
			return nil, err
		}
	}

	var lastResult *core.SendResult
	for i, chunk := range chunks {
		params := &tgbot.SendMessageParams{
			ChatID: chatID,
			Text:   chunk.text,
		}

		// Set entities (if provided)
		if len(chunk.entities) > 0 {
			params.Entities = chunk.entities
		} else if chunk.parseMode != "" {
			// Otherwise use parse_mode
			params.ParseMode = chunk.parseMode
		}

		// Set reply to only on first chunk
		if opts.ReplyTo != "" && i == 0 {
			if replyToID, err := strconv.Atoi(opts.ReplyTo); err == nil {
				params.ReplyParameters = &models.ReplyParameters{
					MessageID: replyToID,
				}
			}
		}

		// Disable notification if silent
		if opts.Silent {
			params.DisableNotification = true
		}

		// Set reply markup (inline keyboard) only on last chunk
		if i == len(chunks)-1 {
			if markup := b.resolveReplyMarkup(opts); markup != nil {
				params.ReplyMarkup = markup
			}
		}

		sentMsg, err := b.api.SendMessage(b.ctx, params)
		if err != nil {
			return nil, core.WrapError(err, core.PlatformTelegram, core.ErrPlatformError)
		}

		lastResult = &core.SendResult{
			MessageID: strconv.Itoa(sentMsg.ID),
			Timestamp: int64(sentMsg.Date),
		}
	}

	b.UpdateLastActivity()
	return lastResult, nil
}

// sendMedia sends media
func (b *Bot) sendMedia(ctx context.Context, chatID int64, opts *core.SendMessageOptions) (*core.SendResult, error) {
	// For now, just send the first media item as a photo/document
	if len(opts.Media) == 0 {
		return nil, core.NewBotError(core.ErrUnknown, "no media to send", false)
	}

	media := opts.Media[0]
	var input models.InputFile = &models.InputFileString{Data: media.URL}
	if parsed, parseErr := url.Parse(media.URL); parseErr == nil && parsed.Scheme == "file" {
		if parsed.Host != "" || !strings.HasPrefix(parsed.Path, "/") {
			return nil, fmt.Errorf("invalid local file URL")
		}
		file, openErr := os.Open(parsed.Path)
		if openErr != nil {
			return nil, openErr
		}
		defer file.Close()
		name := media.Filename
		if name == "" {
			name = filepath.Base(parsed.Path)
		}
		input = &models.InputFileUpload{Filename: name, Data: file}
	}

	var sentMsg *models.Message
	var err error
	caption, parseMode, entities := telegramFormattedText(opts)

	if media.Type == "image" || media.Type == "sticker" {
		// Send as photo
		params := &tgbot.SendPhotoParams{
			ChatID: chatID,
			Photo:  input,
		}
		params.Caption = caption
		params.ParseMode = parseMode
		params.CaptionEntities = entities
		sentMsg, err = b.api.SendPhoto(b.ctx, params)
	} else {
		// Send as document
		params := &tgbot.SendDocumentParams{
			ChatID:   chatID,
			Document: input,
		}
		params.Caption = caption
		params.ParseMode = parseMode
		params.CaptionEntities = entities
		sentMsg, err = b.api.SendDocument(b.ctx, params)
	}

	if err != nil {
		return nil, core.WrapError(err, core.PlatformTelegram, core.ErrPlatformError)
	}

	b.UpdateLastActivity()
	return &core.SendResult{
		MessageID: strconv.Itoa(sentMsg.ID),
		Timestamp: int64(sentMsg.Date),
	}, nil
}

// ResolveChatID resolves a chat ID from invite link, username, or direct ID
// Returns the chat ID if successful
func (b *Bot) ResolveChatID(input string) (string, error) {
	if err := b.EnsureReady(); err != nil {
		return "", err
	}

	input = strings.TrimSpace(input)

	// Try to parse as direct chat ID (numeric)
	if chatID, err := strconv.ParseInt(input, 10, 64); err == nil {
		return strconv.FormatInt(chatID, 10), nil
	}

	// Handle @username format
	if strings.HasPrefix(input, "@") {
		username := input[1:]
		chat, err := b.api.GetChat(b.ctx, &tgbot.GetChatParams{
			ChatID: username,
		})
		if err != nil {
			return "", fmt.Errorf("failed to get chat by username @%s: %w", username, err)
		}
		return strconv.FormatInt(chat.ID, 10), nil
	}

	// Handle invite links: https://t.me/+hash or https://t.me/joinchat/hash
	// Note: Bot must already be a member of the chat to get its info
	if strings.Contains(input, "t.me/") {
		// Extract the chat identifier from the link
		// For public groups: https://t.me/groupname
		// For private groups: https://t.me/+hash or https://t.me/joinchat/hash

		// Try to extract username from public link
		if !strings.Contains(input, "+") && !strings.Contains(input, "joinchat") {
			// Public link format: https://t.me/username
			parts := strings.Split(input, "t.me/")
			if len(parts) == 2 {
				username := strings.TrimSuffix(parts[1], "/")
				chat, err := b.api.GetChat(b.ctx, &tgbot.GetChatParams{
					ChatID: username,
				})
				if err != nil {
					return "", fmt.Errorf("failed to get chat from link %s: %w", input, err)
				}
				return strconv.FormatInt(chat.ID, 10), nil
			}
		}

		// For private invite links, we need to use the raw API
		// Try to extract the hash and use joinChat API (if bot has permission)
		inviteHash := ""
		if strings.Contains(input, "+") {
			parts := strings.Split(input, "+")
			if len(parts) == 2 {
				inviteHash = strings.TrimSuffix(parts[1], "/")
			}
		} else if strings.Contains(input, "joinchat/") {
			parts := strings.Split(input, "joinchat/")
			if len(parts) == 2 {
				inviteHash = strings.TrimSuffix(parts[1], "/")
			}
		}

		if inviteHash != "" {
			// Note: joinChat requires raw API, skip for now
			// A production implementation would need to use reflection or a wrapper
			return "", fmt.Errorf("private invite links not supported: %s", input)
		}

		return "", fmt.Errorf("could not parse invite link: %s", input)
	}

	return "", fmt.Errorf("invalid input format: %s (expected chat ID, @username, or invite link)", input)
}

// SetCommandList sets the bot's command list (shown in the menu button).
func (b *Bot) SetCommandList(commands []models.BotCommand) error {
	if err := b.EnsureReady(); err != nil {
		return err
	}

	_, err := b.api.SetMyCommands(b.ctx, &tgbot.SetMyCommandsParams{
		Commands: commands,
	})
	return err
}

// SetMenuButton sets the menu button for the bot.
func (b *Bot) SetMenuButton(config MenuButtonConfig) error {
	if err := b.EnsureReady(); err != nil {
		return err
	}

	var menuButton models.InputMenuButton

	switch config.Type {
	case MenuButtonTypeCommands:
		menuButton = &models.MenuButtonCommands{Type: models.MenuButtonTypeCommands}
	case MenuButtonTypeWebApp:
		menuButton = &models.MenuButtonWebApp{
			Type:   models.MenuButtonTypeWebApp,
			Text:   config.Text,
			WebApp: models.WebAppInfo{URL: config.URL},
		}
	default:
		menuButton = &models.MenuButtonDefault{Type: models.MenuButtonTypeDefault}
	}

	_, err := b.api.SetChatMenuButton(b.ctx, &tgbot.SetChatMenuButtonParams{
		MenuButton: menuButton,
	})
	return err
}

// GetMenuButton gets the current menu button configuration
func (b *Bot) GetMenuButton() (map[string]interface{}, error) {
	if err := b.EnsureReady(); err != nil {
		return nil, err
	}

	resp, err := b.api.GetChatMenuButton(b.ctx, &tgbot.GetChatMenuButtonParams{})
	if err != nil {
		return nil, err
	}

	// Convert to map
	data, err := json.Marshal(resp)
	if err != nil {
		return nil, err
	}

	var menuButton map[string]interface{}
	if err := json.Unmarshal(data, &menuButton); err != nil {
		return nil, err
	}

	return menuButton, nil
}

// escapeMarkdownV2 escapes special characters for Telegram MarkdownV2
// MarkdownV2 requires escaping: _ * [ ] ( ) ~ ` > # + - = | { } . !
func escapeMarkdownV2(text string) string {
	// Use the library's built-in escape function
	return tgbot.EscapeMarkdown(text)
}

// convertEntitiesToTelegram converts core.Entity to Telegram MessageEntity
func convertEntitiesToTelegram(entities []core.Entity) []models.MessageEntity {
	result := make([]models.MessageEntity, len(entities))
	for i, ent := range entities {
		msgEntity := models.MessageEntity{
			Type:   models.MessageEntityType(ent.Type),
			Offset: ent.Offset,
			Length: ent.Length,
		}

		// Extract optional fields from Data map
		if ent.Data != nil {
			if url, ok := ent.Data["url"].(string); ok {
				msgEntity.URL = url
			}
			if lang, ok := ent.Data["language"].(string); ok {
				msgEntity.Language = lang
			}
			if emojiID, ok := ent.Data["custom_emoji_id"].(string); ok {
				msgEntity.CustomEmojiID = emojiID
			}
		}

		result[i] = msgEntity
	}
	return result
}
