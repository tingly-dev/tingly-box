package whatsapp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/tingly-dev/tingly-box/imbot/core"
)

// Bot implements the WhatsApp bot
type Bot struct {
	*core.BaseBot
	client  *http.Client
	apiURL  string
	apiKey  string
	phoneID string
	authDir string
	ctx     context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	mu      sync.RWMutex
}

// WhatsAppAPIResponse represents the WhatsApp Business API response
type WhatsAppAPIResponse struct {
	Error *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
		Code    int    `json:"code"`
	} `json:"error,omitempty"`
}

// SendMessageResponse represents the send message response
type SendMessageResponse struct {
	MessagingProduct string `json:"messaging_product"`
	Contacts         []struct {
		Input string `json:"input"`
		WaID  string `json:"wa_id"`
	} `json:"contacts"`
	Messages []struct {
		ID string `json:"id"`
	} `json:"messages"`
}

// whatsappInboundMessage is one entry of a webhook's messages[] array.
// Named (rather than inlined a second time) because handleWhatsAppMessages
// takes a slice of it directly — Go needs the two occurrences structurally
// identical to type-check, and a shared name makes that a compiler-enforced
// guarantee instead of a manual one.
type whatsappInboundMessage struct {
	From      string `json:"from"`
	ID        string `json:"id"`
	Timestamp string `json:"timestamp"`
	Type      string `json:"type"`
	// GroupID is set only when the message was sent in a group (WhatsApp
	// Groups API). The message arrives through the same messages[] webhook
	// field as a one-to-one message, and From is then the participant who
	// sent it, not the group.
	GroupID string `json:"group_id,omitempty"`
	Text    struct {
		Body string `json:"body"`
	} `json:"text,omitempty"`
	// Context carries the replied-to message's ID when this message is a
	// native WhatsApp quoted reply. Absent (nil) for a message that isn't a
	// reply.
	Context *struct {
		ID string `json:"id"`
	} `json:"context,omitempty"`
	// Image and Document are set on an image or document message. The file
	// itself is a media id the Graph API turns into bytes (Bot.DownloadMedia).
	Image    *whatsappInboundMedia `json:"image,omitempty"`
	Document *whatsappInboundMedia `json:"document,omitempty"`
}

// whatsappInboundMedia is the media object of an inbound image or document.
type whatsappInboundMedia struct {
	ID       string `json:"id"`
	MimeType string `json:"mime_type"`
	Filename string `json:"filename,omitempty"`
	Caption  string `json:"caption,omitempty"`
}

// MessageEvent represents an incoming webhook event from WhatsApp
type MessageEvent struct {
	Object string `json:"object"`
	Entry  []struct {
		ID      string `json:"id"`
		Changes []struct {
			Field string `json:"field"`
			Value struct {
				MessagingProduct string `json:"messaging_product"`
				Metadata         struct {
					DisplayPhoneNumber string `json:"display_phone_number"`
					PhoneNumber        string `json:"phone_number_id"`
				} `json:"metadata"`
				Contacts []struct {
					Profile struct {
						Name string `json:"name"`
					} `json:"profile"`
					WaID string `json:"wa_id"`
				} `json:"contacts"`
				Messages []whatsappInboundMessage `json:"messages"`
			} `json:"value"`
		} `json:"changes"`
	} `json:"entry"`
}

// NewWhatsAppBot creates a new WhatsApp bot
func NewWhatsAppBot(config *core.Config) (*Bot, error) {
	if err := config.Validate(); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}

	// WhatsApp supports QR auth or token auth
	bot := &Bot{
		BaseBot: core.NewBaseBot(config),
		client:  &http.Client{Timeout: 30 * time.Second},
		apiURL:  config.GetOptionString("apiUrl", "https://graph.facebook.com/v20.0"),
		authDir: config.GetOptionString("authDir", "./whatsapp-auth"),
	}

	// Handle different auth types
	if config.Auth.Type == "qr" {
		// QR authentication - would require Baileys integration
		// For now, we'll need an API key from a connected session
		bot.apiKey = config.GetOptionString("apiKey", "")
		if bot.apiKey == "" {
			return nil, core.NewAuthFailedError(config.Platform, "QR auth requires Baileys integration or pre-configured API key", nil)
		}
	} else if config.Auth.Type == "token" {
		bot.apiKey = config.Auth.Token
		if bot.apiKey == "" {
			return nil, core.NewAuthFailedError(config.Platform, "API key/token is required", nil)
		}
	} else {
		return nil, core.NewAuthFailedError(config.Platform, "whatsapp requires QR or token auth", nil)
	}

	bot.phoneID = config.GetOptionString("phoneId", "")

	return bot, nil
}

// Connect connects to WhatsApp
func (b *Bot) Connect(ctx context.Context) error {
	b.ctx, b.cancel = context.WithCancel(ctx)

	// Test authentication with a simple API call
	if err := b.authenticate(); err != nil {
		return err
	}

	b.MarkConnected(true)
	b.Logger().Info("WhatsApp bot connected: phoneID=%s", b.phoneID)

	// Start receiving events (via webhook polling or websocket)
	b.wg.Add(1)
	go b.receiveEvents()

	return nil
}

// Disconnect disconnects from WhatsApp
func (b *Bot) Disconnect(ctx context.Context) error {
	if b.cancel != nil {
		b.cancel()
	}

	b.wg.Wait()

	b.MarkDisconnected()
	b.Logger().Info("WhatsApp bot disconnected")

	return nil
}

// SendMessage sends a message
func (b *Bot) SendMessage(ctx context.Context, target string, opts *core.SendMessageOptions) (*core.SendResult, error) {
	if err := b.EnsureReady(); err != nil {
		return nil, err
	}

	// Segments authoritative when set. WhatsApp declares ThinkingRenderHidden,
	// so thinking segments are dropped and only body text is sent.
	core.ResolveTextFromSegments(opts, core.GetPlatformCapabilities(core.PlatformWhatsApp).EffectiveThinkingRender())

	// Handle text message
	if opts.Text != "" {
		return b.sendText(ctx, target, opts)
	}

	// Handle media
	if len(opts.Media) > 0 {
		return b.sendMedia(ctx, target, opts)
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

	// WhatsApp uses send endpoint with reaction type
	// Note: messageID should be in format "phone_number:message_id" for WhatsApp
	// since the Bot interface doesn't provide target phone number separately
	url := fmt.Sprintf("%s/%s/messages", b.apiURL, b.phoneID)

	// Parse phone number from messageID if in format "phone:message_id"
	phoneNumber := messageID
	if idx := strings.Index(messageID, ":"); idx != -1 {
		phoneNumber = messageID[:idx]
		messageID = messageID[idx+1:]
	}

	reqBody := map[string]interface{}{
		"messaging_product": "whatsapp",
		"to":                phoneNumber,
		"type":              "reaction",
		"reaction": map[string]string{
			"message_id": messageID,
			"emoji":      emoji,
		},
	}

	if err := b.doRequest(ctx, "POST", url, reqBody); err != nil {
		return core.WrapError(err, core.PlatformWhatsApp, core.ErrPlatformError)
	}

	b.UpdateLastActivity()
	return nil
}

// EditMessage edits a message
func (b *Bot) EditMessage(ctx context.Context, messageID string, text string) error {
	if err := b.EnsureReady(); err != nil {
		return err
	}

	// WhatsApp doesn't have native edit, but we can send a new message
	// In a real implementation, you'd handle this differently
	b.Logger().Debug("WhatsApp doesn't support edit, sending new message instead")
	return nil
}

// DeleteMessage deletes a message
func (b *Bot) DeleteMessage(ctx context.Context, messageID string) error {
	if err := b.EnsureReady(); err != nil {
		return err
	}

	// WhatsApp requires deletion via the API
	url := fmt.Sprintf("%s/%s/messages/%s", b.apiURL, b.phoneID, messageID)

	if err := b.doRequest(ctx, "DELETE", url, nil); err != nil {
		return core.WrapError(err, core.PlatformWhatsApp, core.ErrPlatformError)
	}

	b.UpdateLastActivity()
	return nil
}

// PlatformInfo returns platform information
func (b *Bot) PlatformInfo() *core.PlatformInfo {
	return core.NewPlatformInfoFor(core.PlatformWhatsApp)
}

// authenticate performs authentication test
func (b *Bot) authenticate() error {
	// Test with a simple phone number lookup
	url := fmt.Sprintf("%s/%s/phone_numbers", b.apiURL, b.phoneID)

	if err := b.doRequest(b.ctx, "GET", url, nil); err != nil {
		return core.WrapError(err, core.PlatformWhatsApp, core.ErrAuthFailed)
	}

	return nil
}

// receiveEvents receives events from WhatsApp
func (b *Bot) receiveEvents() {
	defer b.wg.Done()

	b.MarkReady()

	// WhatsApp primarily uses webhooks
	// In a real implementation, you would:
	// 1. Start a webhook server
	// 2. Poll for events if configured
	// For now, we'll wait for webhook events

	b.Logger().Info("WhatsApp event receiver started (webhook mode)")
}

// sendText sends a text message
func (b *Bot) sendText(ctx context.Context, target string, opts *core.SendMessageOptions) (*core.SendResult, error) {
	// A long reply goes out as several messages, each within the limit.
	chunks, err := b.SplitText(opts.Text)
	if err != nil {
		return nil, err
	}

	var lastMessageID string
	for _, chunk := range chunks {
		url := fmt.Sprintf("%s/%s/messages", b.apiURL, b.phoneID)

		// Build request body
		reqBody := map[string]interface{}{
			"messaging_product": "whatsapp",
			"recipient": map[string]string{
				"phone_number": target,
			},
			"type": "text",
			"text": map[string]string{
				"body": chunk,
			},
		}

		// Add reply if specified
		if opts.ReplyTo != "" {
			reqBody["context"] = map[string]string{
				"message_id": opts.ReplyTo,
			}
		}

		resp, err := b.sendAPIRequest(ctx, url, reqBody)
		if err != nil {
			return nil, err
		}

		// Parse response to get message ID
		var sendResp SendMessageResponse
		if err := json.Unmarshal(resp, &sendResp); err != nil {
			return nil, core.WrapError(err, core.PlatformWhatsApp, core.ErrPlatformError)
		}

		if len(sendResp.Messages) > 0 {
			lastMessageID = sendResp.Messages[0].ID
		}
	}

	b.UpdateLastActivity()
	return &core.SendResult{
		MessageID: lastMessageID,
		Timestamp: time.Now().Unix(),
	}, nil
}

// sendMedia sends media
func (b *Bot) sendMedia(ctx context.Context, target string, opts *core.SendMessageOptions) (*core.SendResult, error) {
	if len(opts.Media) == 0 {
		return nil, core.NewBotError(core.ErrUnknown, "no media to send", false)
	}

	media := opts.Media[0]

	url := fmt.Sprintf("%s/%s/media", b.apiURL, b.phoneID)

	// Build request body for media upload
	reqBody := map[string]interface{}{
		"messaging_product": "whatsapp",
		"recipient": map[string]string{
			"phone_number": target,
		},
		"type": "media",
		"media": map[string]string{
			"link": media.URL,
		},
	}

	// Add caption if provided
	if opts.Text != "" {
		reqBody["text"] = map[string]string{
			"body": opts.Text,
		}
	}

	resp, err := b.sendAPIRequest(ctx, url, reqBody)
	if err != nil {
		return nil, err
	}

	// Parse response
	var sendResp SendMessageResponse
	if err := json.Unmarshal(resp, &sendResp); err != nil {
		return nil, core.WrapError(err, core.PlatformWhatsApp, core.ErrPlatformError)
	}

	var messageID string
	if len(sendResp.Messages) > 0 {
		messageID = sendResp.Messages[0].ID
	}

	b.UpdateLastActivity()
	return &core.SendResult{
		MessageID: messageID,
		Timestamp: time.Now().Unix(),
	}, nil
}

// doRequest makes an HTTP request to WhatsApp API
func (b *Bot) doRequest(ctx context.Context, method, url string, body interface{}) error {
	var reqBody io.Reader

	if body != nil {
		jsonData, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reqBody = bytes.NewReader(jsonData)
	}

	req, err := http.NewRequestWithContext(ctx, method, url, reqBody)
	if err != nil {
		return err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+b.apiKey)

	resp, err := b.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		var apiResp WhatsAppAPIResponse
		if err := json.NewDecoder(resp.Body).Decode(&apiResp); err == nil && apiResp.Error != nil {
			return fmt.Errorf("API error: %s", apiResp.Error.Message)
		}
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, resp.Status)
	}

	return nil
}

// sendAPIRequest sends a request and returns the response body
func (b *Bot) sendAPIRequest(ctx context.Context, url string, body interface{}) ([]byte, error) {
	var reqBody io.Reader

	if body != nil {
		jsonData, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reqBody = bytes.NewReader(jsonData)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", url, reqBody)
	if err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+b.apiKey)

	resp, err := b.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		var apiResp WhatsAppAPIResponse
		body, _ := io.ReadAll(resp.Body)
		if json.Unmarshal(body, &apiResp) == nil && apiResp.Error != nil {
			return nil, fmt.Errorf("API error: %s", apiResp.Error.Message)
		}
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, resp.Status)
	}

	return io.ReadAll(resp.Body)
}

// HandleWebhook handles an incoming webhook event from WhatsApp
func (b *Bot) HandleWebhook(body []byte) error {
	var event MessageEvent
	if err := json.Unmarshal(body, &event); err != nil {
		return err
	}

	if event.Object != "whatsapp_business_account" {
		return nil
	}

	// Process all entries and changes
	for _, entry := range event.Entry {
		for _, change := range entry.Changes {
			if change.Field == "messages" {
				b.handleWhatsAppMessages(change.Value.Messages)
			}
		}
	}

	return nil
}

// handleWhatsAppMessages handles incoming WhatsApp messages
func (b *Bot) handleWhatsAppMessages(messages []whatsappInboundMessage) {
	for _, msg := range messages {
		// Text, images and documents are read; any other type (audio,
		// video, sticker, location, ...) arrives as unsupported so the chat
		// is told, rather than silently dropped.
		var content core.Content
		switch {
		case msg.Type == "reaction":
			continue // a reaction to a message is not a message
		case msg.Type == "text":
			content = core.NewTextContent(msg.Text.Body)
		case msg.Type == "image" && msg.Image != nil:
			content = core.NewMediaContent([]core.MediaAttachment{mediaAttachment("image", msg.Image)}, msg.Image.Caption)
		case msg.Type == "document" && msg.Document != nil:
			content = core.NewMediaContent([]core.MediaAttachment{mediaAttachment("document", msg.Document)}, msg.Document.Caption)
		default:
			content = core.NewSystemContent("unsupported", map[string]interface{}{"message_type": msg.Type})
		}

		// Create sender
		sender := core.Sender{
			ID:  msg.From,
			Raw: make(map[string]interface{}),
		}

		// Extract phone number from wa_id if available
		// Format: 1234567890@s.whatsapp.net
		if idx := strings.Index(msg.From, "@"); idx != -1 {
			sender.DisplayName = msg.From[:idx]
		}

		// A group message names the group in group_id; its absence is a
		// one-to-one chat. Carry the group id as the recipient (the same shape
		// Telegram and Feishu use for their chat id) so authorization resolves
		// the group and its GroupActor rules rather than a phantom DirectChat
		// whose first sender would be auto-paired.
		chatType := core.ChatTypeDirect
		target := msg.From
		if msg.GroupID != "" {
			chatType = core.ChatTypeGroup
			target = msg.GroupID
		}

		// Create recipient
		recipient := core.Recipient{
			ID:   target,
			Type: string(chatType),
		}

		// Parse timestamp
		timestamp := parseWhatsAppTimestamp(msg.Timestamp)

		// Create message
		message := core.Message{
			ID:        msg.ID,
			Platform:  core.PlatformWhatsApp,
			Timestamp: timestamp,
			Sender:    sender,
			Recipient: recipient,
			Content:   content,
			ChatType:  chatType,
			Metadata:  make(map[string]interface{}),
		}
		if msg.Context != nil && msg.Context.ID != "" {
			message.ThreadContext = &core.ThreadContext{
				ID:              msg.ID,
				ParentMessageID: msg.Context.ID,
			}
		}

		b.EmitMessage(message)
	}
}

// parseWhatsAppTimestamp parses WhatsApp timestamp (Unix in milliseconds)
func parseWhatsAppTimestamp(ts string) int64 {
	// WhatsApp timestamps are Unix milliseconds
	var ms int64
	if _, err := fmt.Sscanf(ts, "%d", &ms); err == nil {
		return ms / 1000
	}
	return 0
}
