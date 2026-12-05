package remotehost_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/imbot"
	"github.com/tingly-dev/tingly-box/internal/db"
	"github.com/tingly-dev/tingly-box/remote/access"
	"github.com/tingly-dev/tingly-box/remote/bot"
)

func chatTypeFixture(t *testing.T, platform string) (*db.StoreManager, db.Settings) {
	t.Helper()
	sm, err := db.NewStoreManager(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { _ = sm.Close() })
	setting, err := sm.ImBotSettings().CreateSettings(db.Settings{Name: "chat-type", Platform: platform, Enabled: true})
	require.NoError(t, err)
	require.NoError(t, sm.BotAccess().PutCapability(context.Background(), access.BotCapability{BotUUID: setting.UUID, Name: access.CapabilityRemoteControl, Enabled: true}))
	sm.BotAccess().SetTransportFactsSource(authorizationOnlineTransport{})
	return sm, setting
}

// A message typed Group must be resolved as a Group resource (the GroupActor
// path), never as a DirectChat whose peer would be auto-paired. An unbound
// group is denied, and only a group row is created.
func TestAuthorizationGateRoutesGroupMessageToGroupTarget(t *testing.T) {
	sm, setting := chatTypeFixture(t, "whatsapp")
	ctx := context.Background()
	gate := bot.AuthorizationGate(sm.BotAccess(), access.NewEvaluator(sm.BotAccess()), sm.RemoteChats(), false, nil, nil)

	msg := imbot.Message{
		Sender:    imbot.Sender{ID: "15551234567", DisplayName: "Alice"},
		Recipient: imbot.Recipient{ID: "group-abc"},
		ChatType:  imbot.ChatTypeGroup,
		Content:   imbot.NewTextContent("hello group"),
	}
	require.True(t, gate(msg, imbot.Platform(setting.Platform), setting.UUID), "an unbound group must be claimed (denied)")

	groups, err := sm.BotAccess().ListGroups(ctx, setting.UUID)
	require.NoError(t, err)
	require.Len(t, groups, 1, "the group must be materialized as a Group resource")
	require.Equal(t, "group-abc", groups[0].ExternalGroupID)

	chats, err := sm.BotAccess().ListDirectChats(ctx, setting.UUID)
	require.NoError(t, err)
	require.Empty(t, chats, "a group message must not create a DirectChat")
}

// A Direct message keeps going through the DirectChat path.
func TestAuthorizationGateRoutesDirectMessageToDirectChat(t *testing.T) {
	sm, setting := chatTypeFixture(t, "whatsapp")
	ctx := context.Background()
	gate := bot.AuthorizationGate(sm.BotAccess(), access.NewEvaluator(sm.BotAccess()), sm.RemoteChats(), false, nil, nil)

	msg := imbot.Message{
		Sender:    imbot.Sender{ID: "15551234567", DisplayName: "Alice"},
		Recipient: imbot.Recipient{ID: "15551234567"},
		ChatType:  imbot.ChatTypeDirect,
		Content:   imbot.NewTextContent("hello"),
	}
	require.False(t, gate(msg, imbot.Platform(setting.Platform), setting.UUID), "a pairing-disabled direct peer is allowed")

	chats, err := sm.BotAccess().ListDirectChats(ctx, setting.UUID)
	require.NoError(t, err)
	require.Len(t, chats, 1)
	groups, err := sm.BotAccess().ListGroups(ctx, setting.UUID)
	require.NoError(t, err)
	require.Empty(t, groups)
}

// A chat type the adapter could not establish is fail-closed: the message is
// claimed and neither a group nor a direct chat is created (and no peer is
// auto-paired). It must not be treated as Direct.
func TestAuthorizationGateDeniesUnknownChatType(t *testing.T) {
	sm, setting := chatTypeFixture(t, "discord")
	ctx := context.Background()
	gate := bot.AuthorizationGate(sm.BotAccess(), access.NewEvaluator(sm.BotAccess()), sm.RemoteChats(), false, nil, nil)

	msg := imbot.Message{
		Sender:    imbot.Sender{ID: "user-1", DisplayName: "Tester"},
		Recipient: imbot.Recipient{ID: "chan-?"},
		ChatType:  imbot.ChatTypeUnknown,
		Content:   imbot.NewTextContent("hello"),
	}
	require.True(t, gate(msg, imbot.Platform(setting.Platform), setting.UUID), "an unknown chat type must be denied")

	chats, err := sm.BotAccess().ListDirectChats(ctx, setting.UUID)
	require.NoError(t, err)
	require.Empty(t, chats, "an unknown chat type must not auto-pair a DirectChat")
	groups, err := sm.BotAccess().ListGroups(ctx, setting.UUID)
	require.NoError(t, err)
	require.Empty(t, groups)
}

// A reaction in a group is authorized as a group action, exactly like group
// text: it is a reaction from a participant in the group, not a direct peer.
func TestAuthorizationGateRoutesGroupReactionToGroupTarget(t *testing.T) {
	sm, setting := chatTypeFixture(t, "discord")
	ctx := context.Background()
	gate := bot.AuthorizationGate(sm.BotAccess(), access.NewEvaluator(sm.BotAccess()), sm.RemoteChats(), false, nil, nil)

	msg := imbot.Message{
		Sender:    imbot.Sender{ID: "user-1", DisplayName: "Tester"},
		Recipient: imbot.Recipient{ID: "chan-1"},
		ChatType:  imbot.ChatTypeGroup,
		Content: imbot.NewReactionContent(imbot.Reaction{
			MessageID: "msg-1",
			Emoji:     "👍",
			Action:    "add",
			UserID:    "user-1",
		}),
	}
	require.True(t, gate(msg, imbot.Platform(setting.Platform), setting.UUID))

	groups, err := sm.BotAccess().ListGroups(ctx, setting.UUID)
	require.NoError(t, err)
	require.Len(t, groups, 1)
	require.Equal(t, "chan-1", groups[0].ExternalGroupID)
	chats, err := sm.BotAccess().ListDirectChats(ctx, setting.UUID)
	require.NoError(t, err)
	require.Empty(t, chats)
}
