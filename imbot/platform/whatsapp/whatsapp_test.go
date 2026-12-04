package whatsapp

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/imbot/core"
	"github.com/tingly-dev/tingly-box/imbot/core/coretest"
)

func newTestBot(t *testing.T) *Bot {
	t.Helper()
	bot, err := NewWhatsAppBot(&core.Config{
		Platform: core.PlatformWhatsApp,
		Auth:     core.AuthConfig{Type: "token", Token: "test-token"},
	})
	require.NoError(t, err)
	return bot
}

// TestHandleWebhook_CapturesReplyToContext guards inbound reply-to matching
// (.design/imbot-output.md §8): a WhatsApp quoted-reply webhook carries the
// replied-to message's ID in `messages[].context.id`. This must land on the
// emitted core.Message's ThreadContext.ParentMessageID, the same field every
// other platform's adapter populates, so bot.ReplyToMessageID reads it
// uniformly regardless of platform.
func TestHandleWebhook_CapturesReplyToContext(t *testing.T) {
	bot := newTestBot(t)

	ch := make(chan core.Message, 1)
	bot.OnMessage(func(msg core.Message) { ch <- msg })

	payload := []byte(`{
		"object": "whatsapp_business_account",
		"entry": [{
			"id": "entry-1",
			"changes": [{
				"field": "messages",
				"value": {
					"messaging_product": "whatsapp",
					"messages": [{
						"from": "15551234567",
						"id": "wamid.reply-1",
						"timestamp": "1700000000",
						"type": "text",
						"text": {"body": "y"},
						"context": {"id": "wamid.original-prompt"}
					}]
				}
			}]
		}]
	}`)

	require.NoError(t, bot.HandleWebhook(payload))
	got := coretest.WaitForMessage(t, ch)
	require.NotNil(t, got.ThreadContext, "reply-to context must produce a ThreadContext")
	assert.Equal(t, "wamid.original-prompt", got.ThreadContext.ParentMessageID)
}

// TestHandleWebhook_NoContextMeansNotAReply covers the non-reply case: a
// plain message (no "context" object) must not synthesize a ThreadContext,
// so bot.ReplyToMessageID correctly reads it as "not a reply".
func TestHandleWebhook_NoContextMeansNotAReply(t *testing.T) {
	bot := newTestBot(t)

	ch := make(chan core.Message, 1)
	bot.OnMessage(func(msg core.Message) { ch <- msg })

	payload := []byte(`{
		"object": "whatsapp_business_account",
		"entry": [{
			"id": "entry-1",
			"changes": [{
				"field": "messages",
				"value": {
					"messaging_product": "whatsapp",
					"messages": [{
						"from": "15551234567",
						"id": "wamid.fresh-1",
						"timestamp": "1700000000",
						"type": "text",
						"text": {"body": "hello"}
					}]
				}
			}]
		}]
	}`)

	require.NoError(t, bot.HandleWebhook(payload))
	got := coretest.WaitForMessage(t, ch)
	assert.Nil(t, got.ThreadContext, "a plain message must not get a synthesized ThreadContext")
}

// webhookText builds a Cloud API text webhook. groupID empty means a
// one-to-one message; non-empty adds the group_id field the Groups API puts on
// a group message.
func webhookText(from, groupID, body string) []byte {
	groupField := ""
	if groupID != "" {
		groupField = fmt.Sprintf(`, "group_id": %q`, groupID)
	}
	return []byte(fmt.Sprintf(`{
		"object": "whatsapp_business_account",
		"entry": [{
			"id": "entry-1",
			"changes": [{
				"field": "messages",
				"value": {
					"messaging_product": "whatsapp",
					"messages": [{
						"from": %q,
						"id": "wamid.group-test",
						"timestamp": "1700000000",
						"type": "text",
						"text": {"body": %q}%s
					}]
				}
			}]
		}]
	}`, from, body, groupField))
}

// A group message carries group_id, and the participant in `from`. The group
// is the chat resource, so the emitted message must be typed Group with the
// group id as the reply target and the participant as the sender. Before this,
// every inbound text was typed Direct, so a group member was authorized as the
// bot's one-to-one peer (and auto-paired with pairing off).
func TestHandleWebhook_GroupMessageCarriesGroupIdentity(t *testing.T) {
	bot := newTestBot(t)
	ch := make(chan core.Message, 1)
	bot.OnMessage(func(msg core.Message) { ch <- msg })

	require.NoError(t, bot.HandleWebhook(webhookText("15551234567", "group-abc", "hi all")))
	got := coretest.WaitForMessage(t, ch)

	assert.Equal(t, core.ChatTypeGroup, got.ChatType)
	assert.True(t, got.IsGroupMessage())
	assert.False(t, got.IsDirectMessage())
	assert.Equal(t, "group-abc", got.GetReplyTarget(), "the group id, not the sender, is the chat target")
	assert.Equal(t, "15551234567", got.Sender.ID, "the sender is the participant")
	assert.Equal(t, "hi all", got.GetText())
}

// Without group_id the message is a one-to-one chat: it stays Direct and the
// sender is also the reply target.
func TestHandleWebhook_DirectMessageStaysDirect(t *testing.T) {
	bot := newTestBot(t)
	ch := make(chan core.Message, 1)
	bot.OnMessage(func(msg core.Message) { ch <- msg })

	require.NoError(t, bot.HandleWebhook(webhookText("15551234567", "", "hello")))
	got := coretest.WaitForMessage(t, ch)

	assert.Equal(t, core.ChatTypeDirect, got.ChatType)
	assert.True(t, got.IsDirectMessage())
	assert.Equal(t, "15551234567", got.GetReplyTarget())
	assert.Equal(t, "15551234567", got.Sender.ID)
}

// Regression guard: a group message must never be emitted as Direct. This is
// the shape of the original defect (a hardcoded ChatTypeDirect), kept separate
// so it fails loudly if someone reintroduces that shortcut.
func TestHandleWebhook_GroupMessageIsNotDirect(t *testing.T) {
	bot := newTestBot(t)
	ch := make(chan core.Message, 1)
	bot.OnMessage(func(msg core.Message) { ch <- msg })

	require.NoError(t, bot.HandleWebhook(webhookText("15551234567", "group-xyz", "yo")))
	got := coretest.WaitForMessage(t, ch)
	assert.NotEqual(t, core.ChatTypeDirect, got.ChatType, "a group must not be typed direct")
}
