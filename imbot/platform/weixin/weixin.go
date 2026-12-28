// Package weixin provides Weixin platform bot implementation for ImBot.
//
// This package implements the core.Bot interface for Weixin messaging,
// bridging the ImBot platform layer with the Weixin channel plugin.
package weixin

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/tingly-dev/tingly-box/imbot/core"
	"github.com/tingly-dev/weixin/v2/message"
	"github.com/tingly-dev/weixin/v2/message/media"
	"github.com/tingly-dev/weixin/v2/types"
	"github.com/tingly-dev/weixin/v2/wechat"
)

// DefaultSessionPause is how long a bot whose session expired waits before
// polling again, matching openclaw-weixin. Override it per bot with the
// "sessionPauseSeconds" option.
const DefaultSessionPause = time.Hour

// Bot implements the Weixin platform bot.
type Bot struct {
	*core.BaseBot
	*wechat.WechatBot
	accountID string
	account   *wechat.Account
	// sessionPause is how long polling stops after the session expires
	// (errcode -14) before it is tried again.
	sessionPause time.Duration
	// pollRetryBase and pollRetryMax bound the backoff between failed
	// getupdates (see pollRetryDelay).
	pollRetryBase time.Duration
	pollRetryMax  time.Duration
	adapter       *Adapter
	ctx           context.Context
	cancel        context.CancelFunc
	wg            sync.WaitGroup
	mu            sync.RWMutex
}

// NewBot creates a new Weixin bot.
func NewBot(config *core.Config) (*Bot, error) {
	if err := config.Validate(); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}

	// Get Weixin credentials from AuthConfig
	// Token format: "bot_id:token_key" (combined)
	token := config.Auth.Token
	botID := config.Auth.AccountID // This contains bot_id
	userID := config.Auth.AuthDir  // We're reusing AuthDir to store user_id

	// Get base_url from options
	baseURL := config.GetOptionString("baseUrl", "")
	if baseURL == "" {
		baseURL = config.GetOptionString("base_url", "")
	}

	// Use account ID from bot_id if available, otherwise use default
	accountID := botID
	if accountID == "" {
		accountID = "default"
	}

	// Create WeChat account from auth config
	// Note: BaseURL and CDNBaseURL will be set to defaults if empty by wechat.NewAccount
	wcAccount := &types.WeChatAccount{
		ID:          accountID,
		Name:        fmt.Sprintf("Weixin Account %s", accountID),
		BotID:       botID,
		UserID:      userID,
		BotToken:    token,
		BaseURL:     baseURL, // Will be set to DefaultBaseURL if empty by NewAccount
		Enabled:     true,
		Configured:  token != "" && botID != "", // Consider configured if we have credentials
		CreatedAt:   time.Now(),
		LastLoginAt: time.Now(),
	}

	// Build wechat bot options
	opts := []wechat.Option{
		wechat.WithAccount(wcAccount),
	}
	if baseURL != "" {
		opts = append(opts, wechat.WithBaseURL(baseURL))
	}

	// Initialize plugin with account directly (no store needed for basic operations)
	weixinBot, err := wechat.NewWechatBot(opts...)
	if err != nil {
		return nil, fmt.Errorf("failed to create weixin bot: %w", err)
	}

	// Get the account from plugin
	account := weixinBot.Account()

	bot := &Bot{
		BaseBot:       core.NewBaseBot(config),
		WechatBot:     weixinBot,
		accountID:     accountID,
		account:       account,
		sessionPause:  time.Duration(config.GetOptionInt("sessionPauseSeconds", int(DefaultSessionPause/time.Second))) * time.Second,
		pollRetryBase: DefaultPollRetryBase,
		pollRetryMax:  DefaultPollRetryMax,
	}
	if bot.sessionPause <= 0 {
		bot.sessionPause = DefaultSessionPause
	}

	// Set platform info
	// Platform info is set in base bot via config.Platform

	return bot, nil
}

// Connect establishes a connection to Weixin.
func (b *Bot) Connect(ctx context.Context) error {
	b.ctx, b.cancel = context.WithCancel(ctx)

	// Account is already set in NewBot, just validate it
	if b.account == nil {
		return core.NewAuthFailedError(core.PlatformWeixin, "account not initialized", nil)
	}

	// Check if account is configured
	if !b.account.IsConfigured() {
		return core.NewAuthFailedError(core.PlatformWeixin, "account not configured, please pair first", nil)
	}

	// Check if account is enabled
	if !b.account.IsEnabled() {
		return fmt.Errorf("account is disabled")
	}

	// Initialize adapter for message conversion
	wcAccount := b.account.WeChatAccount()
	b.adapter = NewAdapter(b.BaseBot.Config(), wcAccount)

	// A (re)connect is the way to retry an expired session now: drop any
	// pause an earlier run of this account left in the SDK.
	message.ResumeSession(b.account.ID())
	b.ClearPause()

	// Mark as connected and start receiving messages
	b.MarkConnected(true)
	b.Logger().Info("Weixin bot connected: account=%s", b.account.ID())

	b.wg.Add(1)
	go b.receiveMessages()

	return nil
}

// Disconnect closes the connection to Weixin.
func (b *Bot) Disconnect(ctx context.Context) error {
	if b.cancel != nil {
		b.cancel()
	}

	b.wg.Wait()

	// Disconnect from plugin
	_ = b.WechatBot.Disconnect()

	b.MarkDisconnected()
	b.Logger().Info("Weixin bot disconnected")

	return nil
}

// IsConnected reports whether the bot is connected.
func (b *Bot) IsConnected() bool {
	return b.account != nil && b.BaseBot.IsConnected()
}

// SendMessage sends a message to the specified target.
func (b *Bot) SendMessage(ctx context.Context, target string, opts *core.SendMessageOptions) (*core.SendResult, error) {
	if err := b.EnsureReady(); err != nil {
		return nil, err
	}

	// Ensure we have an account
	if b.account == nil {
		return nil, core.NewBotError(core.ErrConnectionFailed, "not connected", false)
	}

	// Segments authoritative when set: flatten to Text/ParseMode. Thinking
	// segments render as a quoted block (Dimmed, the default for this basic
	// platform — see core.PlatformWeixin capabilities).
	core.ResolveTextFromSegments(opts, core.GetPlatformCapabilities(core.PlatformWeixin).EffectiveThinkingRender())

	// Handle text message
	if opts.Text != "" && len(opts.Media) == 0 {
		return b.sendText(ctx, target, opts)
	}

	// Handle media (with optional caption)
	if len(opts.Media) > 0 {
		return b.sendMedia(ctx, target, opts)
	}

	return nil, core.NewBotError(core.ErrUnknown, "no content to send", false)
}

// SendText sends a text message.
func (b *Bot) SendText(ctx context.Context, target string, text string) (*core.SendResult, error) {
	return b.SendMessage(ctx, target, &core.SendMessageOptions{
		Text: text,
	})
}

// SendMedia sends media attachments.
func (b *Bot) SendMedia(ctx context.Context, target string, media []core.MediaAttachment) (*core.SendResult, error) {
	return b.SendMessage(ctx, target, &core.SendMessageOptions{
		Media: media,
	})
}

// React adds a reaction to a message (not supported on Weixin).
func (b *Bot) React(ctx context.Context, messageID string, emoji string) error {
	if err := b.EnsureReady(); err != nil {
		return err
	}
	return core.NewBotError(core.ErrPlatformError, "reactions not supported on Weixin", false)
}

// EditMessage edits a message (not supported on Weixin).
func (b *Bot) EditMessage(ctx context.Context, messageID string, text string) error {
	if err := b.EnsureReady(); err != nil {
		return err
	}
	return core.NewBotError(core.ErrPlatformError, "editing messages not supported on Weixin", false)
}

// DeleteMessage deletes a message (not supported on Weixin).
func (b *Bot) DeleteMessage(ctx context.Context, messageID string) error {
	if err := b.EnsureReady(); err != nil {
		return err
	}
	return core.NewBotError(core.ErrPlatformError, "deleting messages not supported on Weixin", false)
}

// PlatformInfo returns platform information.
func (b *Bot) PlatformInfo() *core.PlatformInfo {
	return core.NewPlatformInfoFor(core.PlatformWeixin)
}

// GetInteractionHandler returns the interaction handler for this bot.
func (b *Bot) GetInteractionHandler() *InteractionHandler {
	return NewInteractionHandler(b)
}

// GetAccount returns the current account.
func (b *Bot) GetAccount() *wechat.Account {
	return b.account
}

// getContextToken gets the context token for a reply.
//
// The iLink server refuses a message without one (ret=-2 "prepare failed"),
// so a send that does not carry it (a later reply through the Projects
// outbox, a notification) falls back to the latest token the target sent us.
// GetUpdates caches it per account and user; WechatBot.Send does not look it
// up on its own.
func (b *Bot) getContextToken(target string, metadata map[string]interface{}) string {
	if metadata != nil {
		if ct, ok := metadata["context_token"].(string); ok && ct != "" {
			return ct
		}
	}
	if b.account != nil {
		if ct := message.GetContextToken(b.account.ID(), target); ct != "" {
			return ct
		}
	}
	b.Logger().Warn("Weixin send to %s has no context_token: no message from this chat since the bot started; the server may refuse it", target)
	return ""
}

// sendText sends a text message using WechatBot.Send().
func (b *Bot) sendText(ctx context.Context, target string, opts *core.SendMessageOptions) (*core.SendResult, error) {
	// Validate text length
	if err := b.ValidateTextLength(opts.Text); err != nil {
		return nil, err
	}

	// Build outbound message
	msg := &types.OutboundMessage{
		To:           target,
		Text:         opts.Text,
		ContextToken: b.getContextToken(target, opts.Metadata),
	}

	// Send via WechatBot
	result, err := b.Send(ctx, msg)
	if err != nil {
		return nil, core.WrapError(err, core.PlatformWeixin, core.ErrPlatformError)
	}

	if !result.OK {
		return nil, core.NewBotError(core.ErrPlatformError, result.Error, false)
	}

	b.UpdateLastActivity()
	now := time.Now().Unix()
	return &core.SendResult{
		MessageID: result.MessageID,
		Timestamp: now,
	}, nil
}

// sendMedia sends media messages using WechatBot.SendMedia().
func (b *Bot) sendMedia(ctx context.Context, target string, opts *core.SendMessageOptions) (*core.SendResult, error) {
	if len(opts.Media) == 0 {
		return nil, core.NewBotError(core.ErrUnknown, "no media to send", false)
	}

	// Process the first media item
	mediaItem := opts.Media[0]

	// Normalize the URL to handle file:// URLs
	filePath, err := core.NormalizeMediaURL(mediaItem.URL)
	if err != nil {
		return nil, core.NewBotError(core.ErrMediaNotSupported, fmt.Sprintf("invalid media URL: %v", err), false)
	}

	if filePath == "" {
		return nil, core.NewBotError(core.ErrMediaNotSupported, "media URL is required", false)
	}

	// Check if file exists locally, if not, try to download it
	localPath := filePath
	cleanupNeeded := false
	if _, err := os.Stat(filePath); err != nil {
		if !strings.HasPrefix(filePath, "http://") && !strings.HasPrefix(filePath, "https://") {
			return nil, core.NewBotError(core.ErrMediaNotSupported, fmt.Sprintf("media file not readable: %v", err), false)
		}
		// Remote URL: download it first
		tempDir := filepath.Join(os.TempDir(), "tingly-box-weixin")
		downloadedPath, err := media.DownloadRemoteMediaToTemp(ctx, filePath, tempDir)
		if err != nil {
			return nil, sendMediaError(err)
		}
		localPath = downloadedPath
		cleanupNeeded = true
	}

	// Determine content type
	contentType := mediaItem.Type
	if contentType == "" {
		// Try to detect from file extension
		switch {
		case isImageFile(localPath):
			contentType = "image"
		case isVideoFile(localPath):
			contentType = "video"
		case isAudioFile(localPath):
			contentType = "audio"
		default:
			contentType = "file"
		}
	}

	// Get filename
	fileName := mediaItem.Filename
	if fileName == "" {
		fileName = filepath.Base(localPath)
	}

	// Build outbound message with media
	msg := &types.OutboundMessage{
		To:           target,
		Text:         opts.Text,
		FilePath:     localPath,
		FileName:     fileName,
		ContentType:  contentType,
		ContextToken: b.getContextToken(target, opts.Metadata),
	}

	// Send via WechatBot.SendMedia
	result, err := b.WechatBot.SendMedia(ctx, msg)
	if err != nil {
		if cleanupNeeded {
			_ = os.Remove(localPath)
		}
		return nil, sendMediaError(err)
	}

	// Clean up temp file
	if cleanupNeeded {
		_ = os.Remove(localPath)
	}

	if !result.OK {
		return nil, core.NewBotError(core.ErrPlatformError, result.Error, false)
	}

	// WechatBot.SendMedia carries only the attachment: msg.Text is dropped, so
	// the caption goes out as its own message after it.
	if opts.Text != "" {
		textOpts := *opts
		textOpts.Media = nil
		if _, err := b.sendText(ctx, target, &textOpts); err != nil {
			return nil, fmt.Errorf("attachment sent but description failed: %w", err)
		}
	}

	b.UpdateLastActivity()
	now := time.Now().Unix()
	return &core.SendResult{
		MessageID: result.MessageID,
		Timestamp: now,
	}, nil
}

// Helper functions to detect media type from file extension.

// isImageFile reports whether the file is an image based on extension.
// sendMediaError classifies a failed media send. Everything past local
// validation is a network or server failure, never an unsupported media type:
// a deadline or a network timeout (a slow or stalled CDN upload) is a
// recoverable TIMEOUT, a transport failure CONNECTION_FAILED, the rest a
// PLATFORM_ERROR. The cause stays wrapped for errors.Is.
func sendMediaError(err error) *core.BotError {
	var netErr net.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &netErr) && netErr.Timeout():
		be := core.WrapError(err, core.PlatformWeixin, core.ErrTimeout)
		be.Recoverable = true
		return be
	case errors.Is(err, context.Canceled):
		return core.WrapError(err, core.PlatformWeixin, core.ErrPlatformError)
	case errors.As(err, &netErr):
		be := core.WrapError(err, core.PlatformWeixin, core.ErrConnectionFailed)
		be.Recoverable = true
		return be
	}
	return core.WrapError(err, core.PlatformWeixin, core.ErrPlatformError)
}

func isImageFile(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".jpg" || ext == ".jpeg" || ext == ".png" || ext == ".gif" || ext == ".webp"
}

// isVideoFile reports whether the file is a video based on extension.
func isVideoFile(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".mp4" || ext == ".mov" || ext == ".avi" || ext == ".mkv" || ext == ".webm"
}

// isAudioFile reports whether the file is an audio file based on extension.
func isAudioFile(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".mp3" || ext == ".wav" || ext == ".m4a" || ext == ".aac" || ext == ".ogg"
}

// receiveMessages receives messages via long-polling.
func (b *Bot) receiveMessages() {
	defer b.wg.Done()
	defer b.RecoverLoop("poll loop")

	// Mark as ready
	b.MarkReady()
	b.Logger().Info("Weixin bot ready: account=%s", b.accountID)

	var syncBuf string
	// The server says how long the next long-poll may hang
	// (longpolling_timeout_ms); zero keeps the SDK default.
	var pollTimeout time.Duration
	// A failed poll never ends the loop: it waits out a capped, jittered
	// backoff and polls again with the same sync buffer, so nothing the
	// server queued meanwhile is skipped.
	var health pollHealth

	for b.ctx.Err() == nil {
		result, err := b.GetUpdates(b.ctx, syncBuf, wechat.WithPollTimeout(pollTimeout))
		if err != nil {
			if b.ctx.Err() != nil {
				return
			}
			timer := time.NewTimer(b.pollFailed(&health, err))
			select {
			case <-timer.C:
			case <-b.ctx.Done():
				timer.Stop()
				return
			}
			continue
		}
		b.pollSucceeded(&health)

		b.Logger().Debug("GetUpdates result: ErrCode=%d, Messages=%d", result.ErrCode, len(result.Messages))

		if result.ErrCode == message.StaleTokenErrCode {
			if !b.pauseExpiredSession() {
				return
			}
			continue
		}

		// Update sync buffer for next request
		syncBuf = result.SyncBuf
		if result.LongPollingTimeout > 0 {
			pollTimeout = time.Duration(result.LongPollingTimeout) * time.Millisecond
		}

		// Process messages
		if len(result.Messages) > 0 {
			b.Logger().Info("Processing %d messages from Weixin", len(result.Messages))
		}
		for _, msg := range result.Messages {
			b.Logger().Info("Handling message: ID=%s, From=%s, To=%s, Text=%s", msg.MessageID, msg.From, msg.To, msg.Text)
			b.handleMessage(msg)
		}
	}
}

// pauseExpiredSession handles errcode -14 the way openclaw-weixin does: hold
// off every call to the account for sessionPause, then poll again. The bot
// stays connected meanwhile and its status says when it retries. It returns
// false when the bot is shut down during the pause.
func (b *Bot) pauseExpiredSession() bool {
	until := time.Now().Add(b.sessionPause)
	// The SDK has already paused the account for its own fixed hour; line
	// its guard up with ours so sends and polls resume together.
	message.PauseSessionFor(b.accountID, b.sessionPause)
	b.MarkPaused("session expired", until)
	b.Logger().Error("Weixin session expired: account=%s, retrying at %s", b.accountID, until.Format(time.RFC3339))
	b.EmitError(core.NewAuthFailedError(core.PlatformWeixin,
		fmt.Sprintf("session expired, retrying at %s", until.Format(time.RFC3339)), nil))

	timer := time.NewTimer(b.sessionPause)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-b.ctx.Done():
		return false
	}

	message.ResumeSession(b.accountID)
	b.ClearPause()
	b.Logger().Info("Weixin session pause over, polling again: account=%s", b.accountID)
	return true
}

// handleMessage processes an incoming message.
func (b *Bot) handleMessage(msg *types.Message) {
	if msg == nil {
		b.Logger().Warn("Dropping nil Weixin message")
		return
	}

	// Use adapter to convert types message to core message
	coreMsg, err := b.adapter.AdaptMessage(b.ctx, msg)
	if err != nil {
		b.Logger().Error("Dropping Weixin message %s: adapt failed: %v", msg.MessageID, err)
		return
	}

	b.EmitMessage(*coreMsg)
}

// Close cleans up resources.
func (b *Bot) Close() error {
	if b.cancel != nil {
		b.cancel()
	}
	b.wg.Wait()
	return nil
}
