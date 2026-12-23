package weixin

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/weixin/v2/message"
	"github.com/tingly-dev/weixin/v2/wechat/api"
)

// TestAdaptMessage_SenderIsTheWeChatUser runs an inbound WeChat message
// through the SDK conversion and the adapter: the sender is the WeChat user
// (from_user_id), not the bot (to_user_id), so two users writing to one bot
// are two senders, each in their own chat.
func TestAdaptMessage_SenderIsTheWeChatUser(t *testing.T) {
	a := newTestAdapter()
	senders := map[string]bool{}
	for _, user := range []string{"alice@im.wechat", "bob@im.wechat"} {
		raw := &api.WeixinMessage{
			MessageID:    "1",
			FromUserID:   user,
			ToUserID:     "bot-1@im.bot",
			ContextToken: "ctx-" + user,
			ItemList: []api.MessageItem{
				{Type: api.MessageItemTypeText, TextItem: &api.TextItem{Text: "hi"}},
			},
		}
		got, err := a.AdaptMessage(context.Background(), message.ConvertInboundMessage(raw, "acct-1", ""))
		require.NoError(t, err)
		require.Equal(t, user, got.Sender.ID, "sender must be from_user_id")
		require.Equal(t, user, got.GetReplyTarget(), "the chat is the user")
		require.True(t, got.IsDirectMessage())
		senders[got.Sender.ID] = true
	}
	require.Len(t, senders, 2, "two WeChat users must be two senders")
}
