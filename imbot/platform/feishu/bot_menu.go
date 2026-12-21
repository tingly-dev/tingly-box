package feishu

import (
	"context"
	"regexp"
	"strings"
	"sync"
	"time"

	larkapplication "github.com/larksuite/oapi-sdk-go/v3/service/application/v6"
	"github.com/tingly-dev/tingly-box/imbot/core"
)

// The bot custom menu (机器人自定义菜单) is configured in the Feishu developer
// console, not by API, and exists only in the one-to-one chat with the bot.
// An item whose action is "push event" arrives as application.bot.menu_v6
// with the event_key typed in the console and the user who clicked it — no
// chat id and no message id.
//
// A key of the form "cmd:<name>" is the chat command /<name>: the click is
// emitted as that command typed in the user's one-to-one chat, so it passes
// the same authorization gate and command dispatch as a typed command. Any
// other key is ignored. The key never carries arguments.
// See .design/im-feishu-menu-and-cards.md.

// MenuCommandPrefix starts every event_key the bot acts on.
const MenuCommandPrefix = "cmd:"

// menuCommandName is the shape a command word may have in an event_key.
var menuCommandName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

// menuEventTTL is how long a menu event id is remembered, so a redelivered
// click does not run its command twice.
const menuEventTTL = 10 * time.Minute

// menuCommand returns the command word an event_key names.
func menuCommand(eventKey string) (string, bool) {
	name, ok := strings.CutPrefix(strings.TrimSpace(eventKey), MenuCommandPrefix)
	if !ok || !menuCommandName.MatchString(name) {
		return "", false
	}
	return name, true
}

// menuEventSeen remembers recent menu event ids.
type menuEventSeen struct {
	mu   sync.Mutex
	seen map[string]time.Time
}

// first reports whether id has not been seen within the TTL, and records it.
// An empty id cannot be deduplicated and always counts as first.
func (s *menuEventSeen) first(id string, now time.Time) bool {
	if id == "" {
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.seen == nil {
		s.seen = map[string]time.Time{}
	}
	for k, at := range s.seen {
		if now.Sub(at) > menuEventTTL {
			delete(s.seen, k)
		}
	}
	if _, dup := s.seen[id]; dup {
		return false
	}
	s.seen[id] = now
	return true
}

// handleBotMenu turns a bot menu click into the command it names, typed in
// the clicking user's one-to-one chat.
func (b *Bot) handleBotMenu(ctx context.Context, event *larkapplication.P2BotMenuV6) error {
	defer b.RecoverCallback("bot menu")
	if event == nil || event.Event == nil || event.Event.EventKey == nil {
		return nil
	}
	key := *event.Event.EventKey
	name, ok := menuCommand(key)
	if !ok {
		b.Logger().Debug("Bot menu event_key %q is not a command, ignoring", key)
		return nil
	}

	// The chat is the user's one-to-one chat, named the way its messages are
	// (convertLarkMessageToCore): the tenant user_id when the app may see it,
	// else the open_id.
	var userID, openID string
	if op := event.Event.Operator; op != nil && op.OperatorId != nil {
		if op.OperatorId.UserId != nil {
			userID = *op.OperatorId.UserId
		}
		if op.OperatorId.OpenId != nil {
			openID = *op.OperatorId.OpenId
		}
	}
	chatID := userID
	if chatID == "" {
		chatID = openID
	}
	if chatID == "" {
		b.Logger().Warn("Bot menu event %q arrived without an operator, dropping", key)
		return nil
	}

	var eventID string
	if event.EventV2Base != nil && event.EventV2Base.Header != nil {
		eventID = event.EventV2Base.Header.EventID
	}
	if !b.menuEvents.first(eventID, time.Now()) {
		b.Logger().Debug("Bot menu event %s already handled, dropping", eventID)
		return nil
	}

	msg := core.NewMessageBuilder(core.Platform(b.domain)).
		WithTimestamp(time.Now().Unix()).
		WithSender(chatID, "", "").
		WithRecipient(chatID, string(core.ChatTypeDirect), "").
		WithTextContent("/"+name, nil).
		WithMetadata("chat_type", core.ChatTypeDirect).
		WithMetadata("sender_user_id", userID).
		WithMetadata("via", "menu").
		WithMetadata("menu_event_key", key).
		Build()

	b.EmitMessage(*msg)
	b.UpdateLastActivity()
	return nil
}
