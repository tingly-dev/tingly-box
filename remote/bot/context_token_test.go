package bot_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/imbot"
	"github.com/tingly-dev/tingly-box/remote/bot"
)

// TestPersistWeixinContextToken_CreatesMissingChat: a WeChat chat that talks
// to Projects has a DirectChat but often no chat row. The token must still be
// kept, or every later send through the channel (the Projects reply, a
// notification) goes out without it and the iLink server refuses it.
func TestPersistWeixinContextToken_CreatesMissingChat(t *testing.T) {
	store := bot.NewMemoryChatStore()
	msg := imbot.Message{
		ChatType:  imbot.ChatTypeDirect,
		Recipient: imbot.Recipient{ID: "user@im.wechat", Type: "direct"},
		Sender:    imbot.Sender{ID: "bot@im.bot"},
		Content:   imbot.NewTextContent("hi"),
		Metadata:  map[string]interface{}{"context_token": "ctx-1"},
	}

	claimed := bot.PersistWeixinContextToken(store)(msg, imbot.PlatformWeixin, "bot-uuid")
	assert.False(t, claimed, "persisting never claims the message")

	chat, err := store.GetChat("user@im.wechat")
	require.NoError(t, err)
	require.NotNil(t, chat, "the chat row is created")
	assert.Equal(t, "ctx-1", chat.ContextToken)
	assert.Equal(t, string(imbot.PlatformWeixin), chat.Platform)
}
