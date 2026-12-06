package remotehost_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/weixin/v2/message"
	"github.com/tingly-dev/weixin/v2/wechat/api"

	"github.com/tingly-dev/tingly-box/imbot"
	"github.com/tingly-dev/tingly-box/imbot/core"
	"github.com/tingly-dev/tingly-box/imbot/platform/weixin"
	"github.com/tingly-dev/tingly-box/internal/db"
	"github.com/tingly-dev/tingly-box/remote/access"
	"github.com/tingly-dev/tingly-box/remote/bot"
)

const weixinBotID = "bot-1@im.bot"

// weixinInbound builds the imbot message a WeChat user's text becomes, through
// the real SDK conversion and adapter.
func weixinInbound(t *testing.T, user, text string) imbot.Message {
	t.Helper()
	raw := &api.WeixinMessage{
		MessageID:  "1",
		FromUserID: user,
		ToUserID:   weixinBotID,
		ItemList:   []api.MessageItem{{Type: api.MessageItemTypeText, TextItem: &api.TextItem{Text: text}}},
	}
	msg, err := weixin.NewAdapter(&core.Config{Platform: core.PlatformWeixin}, nil).AdaptMessage(context.Background(), message.ConvertInboundMessage(raw, "acct-1", ""))
	require.NoError(t, err)
	return *msg
}

func openWeixinStores(t *testing.T, dir string) *db.StoreManager {
	t.Helper()
	sm, err := db.NewStoreManager(dir)
	require.NoError(t, err)
	sm.BotAccess().SetTransportFactsSource(authorizationOnlineTransport{})
	return sm
}

func createWeixinBot(t *testing.T, sm *db.StoreManager) db.Settings {
	t.Helper()
	setting, err := sm.ImBotSettings().CreateSettings(db.Settings{Name: "wechat", Platform: "weixin", Enabled: true})
	require.NoError(t, err)
	require.NoError(t, sm.BotAccess().PutCapability(context.Background(), access.BotCapability{BotUUID: setting.UUID, Name: access.CapabilityRemoteControl, Enabled: true}))
	return setting
}

func actorID(t *testing.T, sm *db.StoreManager, botUUID, external string) string {
	t.Helper()
	actor, err := sm.BotAccess().UpsertActor(context.Background(), access.Actor{BotUUID: botUUID, Platform: "weixin", ExternalActorID: external})
	require.NoError(t, err)
	return actor.ID
}

func directPeers(t *testing.T, sm *db.StoreManager, botUUID string) map[string]string {
	t.Helper()
	chats, err := sm.BotAccess().ListDirectChats(context.Background(), botUUID)
	require.NoError(t, err)
	peers := map[string]string{}
	for _, chat := range chats {
		peers[chat.ExternalChatID] = chat.PeerActorID
	}
	return peers
}

// TestAuthorizationGateTellsWeChatUsersApart: each WeChat user is their own
// actor, so pairing Alice does not let Bob in, and Alice's actor is not
// Bob's chat's peer.
func TestAuthorizationGateTellsWeChatUsersApart(t *testing.T) {
	sm := openWeixinStores(t, t.TempDir())
	t.Cleanup(func() { _ = sm.Close() })
	setting := createWeixinBot(t, sm)
	ctx := context.Background()
	platform := imbot.Platform(setting.Platform)
	gate := bot.AuthorizationGate(sm.BotAccess(), access.NewEvaluator(sm.BotAccess()), sm.RemoteChats(), true, nil, nil)

	alice, bob := weixinInbound(t, "alice@im.wechat", "hello"), weixinInbound(t, "bob@im.wechat", "hello")
	require.True(t, gate(alice, platform, setting.UUID), "unpaired Alice is claimed")
	require.True(t, gate(bob, platform, setting.UUID), "unpaired Bob is claimed")

	aliceChat, err := sm.BotAccess().DiscoverDirectChat(ctx, setting.UUID, "weixin", "alice@im.wechat")
	require.NoError(t, err)
	require.NoError(t, sm.BotAccess().PairDirectChat(ctx, aliceChat.ID, alice.Sender.ID, ""))

	require.False(t, gate(alice, platform, setting.UUID), "paired Alice reaches Remote Control")
	require.True(t, gate(bob, platform, setting.UUID), "Bob is still unpaired")

	aliceActor := actorID(t, sm, setting.UUID, "alice@im.wechat")
	bobActor := actorID(t, sm, setting.UUID, "bob@im.wechat")
	require.NotEqual(t, aliceActor, bobActor)
	peers := directPeers(t, sm, setting.UUID)
	require.Equal(t, aliceActor, peers["alice@im.wechat"])
	require.Empty(t, peers["bob@im.wechat"])

	bobChat, err := sm.BotAccess().DiscoverDirectChat(ctx, setting.UUID, "weixin", "bob@im.wechat")
	require.NoError(t, err)
	evaluator := access.NewEvaluator(sm.BotAccess())
	decision := evaluator.Evaluate(ctx, access.AuthorizationRequest{BotUUID: setting.UUID, Target: access.TargetRef{Kind: access.TargetDirectChat, ID: bobChat.ID}, ActorID: aliceActor, Capability: access.CapabilityRemoteControl, Action: access.ActionRemoteControlStart})
	require.False(t, decision.Allowed, "Alice's actor must not pass in Bob's chat")
}

// TestWeixinBotPeerMigration seeds what older SDKs stored (every paired
// WeChat chat's peer is the bot's own actor; legacy remote_chats rows carry
// the bot id as owner and paired sender) and checks that opening the store
// re-keys each chat to its user, so paired users keep access with the fixed
// sender and each is a distinct actor.
func TestWeixinBotPeerMigration(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	users := []string{"alice@im.wechat", "bob@im.wechat"}

	sm := openWeixinStores(t, dir)
	setting := createWeixinBot(t, sm)
	telegram, err := sm.ImBotSettings().CreateSettings(db.Settings{Name: "tg", Platform: "telegram", Enabled: true})
	require.NoError(t, err)
	for _, user := range users {
		chat, err := sm.BotAccess().DiscoverDirectChat(ctx, setting.UUID, "weixin", user)
		require.NoError(t, err)
		require.NoError(t, sm.BotAccess().PairDirectChat(ctx, chat.ID, weixinBotID, ""))
		require.NoError(t, sm.RemoteChats().SetPaired(user, "weixin", setting.UUID, weixinBotID))
		require.NoError(t, sm.RemoteChats().RememberFolder(user, "weixin", "/work/"+user, weixinBotID))
	}
	botActor := actorID(t, sm, setting.UUID, weixinBotID)
	// A non-WeChat chat whose peer differs from its chat id (a Telegram group
	// member style id) must not be touched.
	tgChat, err := sm.BotAccess().DiscoverDirectChat(ctx, telegram.UUID, "telegram", "tg-chat")
	require.NoError(t, err)
	require.NoError(t, sm.BotAccess().PairDirectChat(ctx, tgChat.ID, "tg-user", ""))
	tgPeer := directPeers(t, sm, telegram.UUID)["tg-chat"]
	before := directPeers(t, sm, setting.UUID)
	require.Equal(t, botActor, before["alice@im.wechat"])
	require.Equal(t, botActor, before["bob@im.wechat"])
	require.NoError(t, sm.Close())

	for round := 0; round < 2; round++ { // the second open proves idempotence
		sm = openWeixinStores(t, dir)
		peers := directPeers(t, sm, setting.UUID)
		require.Equal(t, actorID(t, sm, setting.UUID, "alice@im.wechat"), peers["alice@im.wechat"])
		require.Equal(t, actorID(t, sm, setting.UUID, "bob@im.wechat"), peers["bob@im.wechat"])
		require.NotEqual(t, peers["alice@im.wechat"], peers["bob@im.wechat"])
		require.Equal(t, tgPeer, directPeers(t, sm, telegram.UUID)["tg-chat"])

		for _, user := range users {
			chat, err := sm.RemoteChats().GetChat(user)
			require.NoError(t, err)
			require.Equal(t, user, chat.OwnerID)
			require.Equal(t, user, chat.PairedSenderID)
			require.True(t, chat.IsPaired)
		}

		gate := bot.AuthorizationGate(sm.BotAccess(), access.NewEvaluator(sm.BotAccess()), sm.RemoteChats(), true, nil, nil)
		for _, user := range users {
			require.False(t, gate(weixinInbound(t, user, "hello"), imbot.Platform(setting.Platform), setting.UUID), "%s keeps access after the upgrade", user)
		}
		require.NoError(t, sm.Close())
	}
}
