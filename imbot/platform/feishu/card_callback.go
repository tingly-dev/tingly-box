package feishu

import (
	"context"
	"strings"
	"time"

	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher/callback"
	"github.com/tingly-dev/tingly-box/imbot/core"
)

// Card button presses arrive as their own callback event, separate from the
// message stream. Until this file existed the bot subscribed only to message
// receipt, so every card button it rendered was inert: the click produced a
// spinner on the user's side and nothing at all on ours.
//
// That is worse than having no buttons. Phase 2a fixed Feishu cards rendering
// without buttons; a button that renders and then does nothing looks to the
// user like a broken bot rather than a missing feature.

// handleCardActionTrigger converts a card button press into a core.Message and
// emits it on the same channel as ordinary messages, so consumers dispatch
// callbacks identically on every platform.
//
// The returned response is what Feishu shows the user immediately. An empty
// response means "leave the card alone", which is right here: the handler
// downstream decides whether to restate the card, and guessing a toast would
// pre-empt it.
//
// It must be an empty value rather than a nil pointer. The SDK returns this
// through an interface{} and tests it against nil, so a typed nil pointer
// still reads as non-nil and gets marshalled — sending Feishu a literal
// "null" body instead of no body at all.
func (b *Bot) handleCardActionTrigger(ctx context.Context, event *callback.CardActionTriggerEvent) (*callback.CardActionTriggerResponse, error) {
	defer b.RecoverCallback("card action")
	noReply := &callback.CardActionTriggerResponse{}

	if event == nil || event.Event == nil || event.Event.Action == nil {
		return noReply, nil
	}

	payload := payloadFromButtonValue(event.Event.Action.Value)
	if payload.IsEmpty() {
		b.Logger().Debug("Card action carried no recognisable payload: %v", event.Event.Action.Value)
		return noReply, nil
	}

	var openChatID, messageID string
	if event.Event.Context != nil {
		openChatID = event.Event.Context.OpenChatID
		messageID = event.Event.Context.OpenMessageID
	}
	if openChatID == "" {
		// Without a chat there is nowhere to reply. Emitting anyway would be
		// worse than dropping: the message builder substitutes "unknown" for a
		// missing recipient, and the handler would then address a chat that
		// does not exist.
		b.Logger().Warn("Card action arrived without a chat ID, dropping: %v", payload)
		return noReply, nil
	}

	senderID, openID := "", ""
	if op := event.Event.Operator; op != nil {
		// Prefer the tenant-global user_id when the app is scoped to see it,
		// matching what convertLarkMessageToCore does for ordinary messages so
		// a chat's sender identity does not change between the two paths.
		openID = op.OpenID
		if op.UserID != nil && *op.UserID != "" {
			senderID = *op.UserID
		} else {
			senderID = op.OpenID
		}
	}
	chatID := pressChat(event.Event.Action.Value, openChatID, senderID, openID)

	msg := core.NewMessageBuilder(core.Platform(b.domain)).
		WithID(messageID).
		WithTimestamp(time.Now().Unix()).
		WithSender(senderID, "", "").
		WithRecipient(chatID, string(callbackChatType(chatID)), "").
		WithTextContent("", nil).
		WithPayload(payload).
		WithMetadata("callback_query_id", messageID).
		WithMetadata("message_id", messageID).
		WithMetadata("original_chat_id", openChatID).
		Build()

	b.EmitMessage(*msg)
	b.UpdateLastActivity()
	return noReply, nil
}

// pressChat is the chat a card press comes from, under the id that chat's
// messages carry (convertLarkMessageToCore): for a one-to-one chat that is
// the user's id, not the open_chat_id Feishu names the press's chat by. The
// card says which chat it was sent to (buttonChatKey); that is believed only
// when it is the chat the press is in, or the user pressing it is that chat's
// user, so a card forwarded elsewhere speaks for where it is pressed. A card
// that does not say comes from the open_chat_id.
func pressChat(value map[string]interface{}, openChatID, userID, openID string) string {
	chat, _ := value[buttonChatKey].(string)
	if chat != "" && (chat == openChatID || chat == userID || chat == openID) {
		return chat
	}
	return openChatID
}

// callbackChatType infers the chat kind from the id a press names. Feishu
// group chat ids start with "oc_"; a one-to-one chat is named by the user's
// id, which never does. A card callback event carries no chat type, so this is
// the signal available without an extra API call — and getting it wrong would
// make a group press authorize as a one-to-one peer.
func callbackChatType(chatID string) core.ChatType {
	if strings.HasPrefix(chatID, "oc_") {
		return core.ChatTypeGroup
	}
	return core.ChatTypeDirect
}
