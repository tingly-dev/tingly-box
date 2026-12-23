package remotehost_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/imbot"
	"github.com/tingly-dev/tingly-box/internal/db"
	"github.com/tingly-dev/tingly-box/remote/access"
	"github.com/tingly-dev/tingly-box/remote/bot"
)

// groupAuthorizationFixture creates a bot, a discovered group, and enables
// Remote Control on the group. Actor rows and per-action permissions are left
// to each test, so "no actor" is the fail-closed default every time.
func groupAuthorizationFixture(t *testing.T) (*db.StoreManager, db.Settings, access.Group) {
	t.Helper()
	sm, err := db.NewStoreManager(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { _ = sm.Close() })
	setting, err := sm.ImBotSettings().CreateSettings(db.Settings{Name: "group", Platform: "telegram", Enabled: true})
	require.NoError(t, err)
	require.NoError(t, sm.BotAccess().PutCapability(context.Background(), access.BotCapability{
		BotUUID: setting.UUID, Name: access.CapabilityRemoteControl, Enabled: true,
	}))
	sm.BotAccess().SetTransportFactsSource(authorizationOnlineTransport{})
	group, err := sm.BotAccess().DiscoverGroup(context.Background(), setting.UUID, "telegram", "group-1", "Eng")
	require.NoError(t, err)
	require.NoError(t, sm.BotAccess().SetGroupCapability(context.Background(), setting.UUID, group.ID,
		access.CapabilityRemoteControl, access.EffectAllow))
	return sm, setting, group
}

func groupText(sender, text string) imbot.Message {
	return imbot.Message{
		ID:        "m-" + sender,
		Platform:  imbot.PlatformTelegram,
		Sender:    imbot.Sender{ID: sender, DisplayName: sender},
		Recipient: imbot.Recipient{ID: "group-1", DisplayName: "Eng"},
		ChatType:  imbot.ChatTypeGroup,
		Content:   imbot.NewTextContent(text),
	}
}

func newGroupGate(t *testing.T, sm *db.StoreManager, setting db.Settings, notify func(imbot.Message, imbot.Platform, string, access.ActionName, bool)) bot.OnMessage {
	t.Helper()
	return bot.AuthorizationGate(sm.BotAccess(), access.NewEvaluator(sm.BotAccess()), sm.RemoteChats(), false, nil, notify)
}

// A group sender the operator never added is refused without a reply: the
// platform may call them an admin, but there is no platform-role trust here.
// This is the fail-closed unknown-role case.
func TestGroupGateDeniesUnregisteredActorSilently(t *testing.T) {
	sm, setting, _ := groupAuthorizationFixture(t)
	notified := 0
	gate := newGroupGate(t, sm, setting, func(imbot.Message, imbot.Platform, string, access.ActionName, bool) { notified++ })

	require.True(t, gate(groupText("mallory", "hello"), imbot.PlatformTelegram, setting.UUID),
		"an actor with no GroupActor row must be denied")
	require.Equal(t, 0, notified, "an unknown group member learns nothing")
}

// A registered controller may start a session with an ordinary message.
func TestGroupGateAllowsRegisteredActorToStart(t *testing.T) {
	sm, setting, group := groupAuthorizationFixture(t)
	_, err := sm.BotAccess().AddGroupActor(context.Background(), setting.UUID, group.ID, "alice", "Alice", "Controller")
	require.NoError(t, err)
	gate := newGroupGate(t, sm, setting, nil)

	require.False(t, gate(groupText("alice", "hello"), imbot.PlatformTelegram, setting.UUID),
		"a registered controller may start")
}

// /cd changes the folder every member shares, so a group controller without
// privileged is refused and told which permission is missing. Granting it
// admits the command.
func TestGroupGatePrivilegedNeedsActorPermission(t *testing.T) {
	sm, setting, group := groupAuthorizationFixture(t)
	actor, err := sm.BotAccess().AddGroupActor(context.Background(), setting.UUID, group.ID, "alice", "Alice", "Controller")
	require.NoError(t, err)
	var told []access.ActionName
	gate := newGroupGate(t, sm, setting, func(_ imbot.Message, _ imbot.Platform, _ string, action access.ActionName, _ bool) {
		told = append(told, action)
	})

	require.True(t, gate(groupText("alice", "/cd /tmp"), imbot.PlatformTelegram, setting.UUID),
		"/cd must need privileged even for a controller")
	require.Equal(t, []access.ActionName{access.ActionRemoteControlPrivileged}, told,
		"a registered actor is told the permission it lacks")

	require.NoError(t, sm.BotAccess().SetGroupActorPermission(context.Background(), setting.UUID, group.ID, actor.ID,
		access.CapabilityRemoteControl, access.ActionRemoteControlPrivileged, access.EffectAllow))
	require.False(t, gate(groupText("alice", "/cd /tmp"), imbot.PlatformTelegram, setting.UUID),
		"privileged admits /cd")
}

// Pressing a Projects approval button ("pj") answers for the whole group, so
// it needs approve. A controller with start but no approve cannot press it.
func TestGroupGateApprovalNeedsApprovePermission(t *testing.T) {
	sm, setting, group := groupAuthorizationFixture(t)
	actor, err := sm.BotAccess().AddGroupActor(context.Background(), setting.UUID, group.ID, "alice", "Alice", "Controller")
	require.NoError(t, err)
	require.NoError(t, sm.BotAccess().SetGroupActorPermission(context.Background(), setting.UUID, group.ID, actor.ID,
		access.CapabilityRemoteControl, access.ActionRemoteControlApprove, access.EffectDeny))
	notified := 0
	gate := newGroupGate(t, sm, setting, func(imbot.Message, imbot.Platform, string, access.ActionName, bool) { notified++ })

	press := groupText("alice", "")
	press.Payload = imbot.NewPayload("pj", "thread-1", "req-1", "allow")
	require.True(t, press.IsCallback())
	require.True(t, gate(press, imbot.PlatformTelegram, setting.UUID), "a controller without approve cannot decide for the group")

	require.NoError(t, sm.BotAccess().SetGroupActorPermission(context.Background(), setting.UUID, group.ID, actor.ID,
		access.CapabilityRemoteControl, access.ActionRemoteControlApprove, access.EffectAllow))
	require.False(t, gate(press, imbot.PlatformTelegram, setting.UUID), "approve admits the button")
}

// Turning Remote Control off on the group denies even a fully-permissioned
// actor: the capability gate sits above per-actor permissions.
func TestGroupGateCapabilityDenyOverridesActorPermission(t *testing.T) {
	sm, setting, group := groupAuthorizationFixture(t)
	_, err := sm.BotAccess().AddGroupActor(context.Background(), setting.UUID, group.ID, "alice", "Alice", "Controller")
	require.NoError(t, err)
	require.NoError(t, sm.BotAccess().SetGroupCapability(context.Background(), setting.UUID, group.ID,
		access.CapabilityRemoteControl, access.EffectDeny))
	gate := newGroupGate(t, sm, setting, nil)

	require.True(t, gate(groupText("alice", "hello"), imbot.PlatformTelegram, setting.UUID),
		"a group capability deny refuses every actor")
}

// The notice for an ordinary message that is denied repeats at most once per
// window; a member flooding the group is not answered every time. Explicit
// commands and buttons are still answered each time (see the decorated-command
// end-to-end test), so a deliberate retry never looks broken.
func TestGroupGateDenialNoticeIsThrottled(t *testing.T) {
	sm, setting, group := groupAuthorizationFixture(t)
	actor, err := sm.BotAccess().AddGroupActor(context.Background(), setting.UUID, group.ID, "alice", "Alice", "Controller")
	require.NoError(t, err)
	require.NoError(t, sm.BotAccess().SetGroupActorPermission(context.Background(), setting.UUID, group.ID, actor.ID,
		access.CapabilityRemoteControl, access.ActionRemoteControlStart, access.EffectDeny))
	notified := 0
	limiter := bot.NewRateLimiter(20, time.Hour, time.Hour)
	gate := bot.AuthorizationGateWithLimiter(sm.BotAccess(), access.NewEvaluator(sm.BotAccess()), sm.RemoteChats(), false, nil,
		func(imbot.Message, imbot.Platform, string, access.ActionName, bool) { notified++ }, nil, nil, limiter)

	for i := 0; i < 3; i++ {
		require.True(t, gate(groupText("alice", "hello"), imbot.PlatformTelegram, setting.UUID))
	}
	require.Equal(t, 1, notified, "the same denial is explained once per window")
}

// A group member the operator never added gets a bootstrap on a deliberate
// command or button: their own ID (the value the operator adds) and how to be
// added, at most once a window. Ordinary chatter and media stay silent, and a
// group whose Remote Control is off answers nothing at all.
func TestGroupGateUnknownActorCommandGetsIDBootstrap(t *testing.T) {
	sm, setting, _ := groupAuthorizationFixture(t)
	var told []imbot.Message
	limiter := bot.NewRateLimiter(20, time.Hour, time.Hour)
	gate := bot.AuthorizationGateWithLimiter(sm.BotAccess(), access.NewEvaluator(sm.BotAccess()), sm.RemoteChats(), false, nil,
		nil, func(msg imbot.Message, _ imbot.Platform, _ string) { told = append(told, msg) }, nil, limiter)

	require.True(t, gate(groupText("mallory", "/h"), imbot.PlatformTelegram, setting.UUID),
		"an unknown member is still denied the command")
	require.Len(t, told, 1, "a deliberate command earns the ID bootstrap")
	require.Equal(t, "mallory", told[0].Sender.ID)

	// One bootstrap per window per member, whatever the command.
	require.True(t, gate(groupText("mallory", "/cd /tmp"), imbot.PlatformTelegram, setting.UUID))
	require.Len(t, told, 1, "the bootstrap is throttled")

	// Ordinary chat is not a request to the bot.
	require.True(t, gate(groupText("mallory", "hello"), imbot.PlatformTelegram, setting.UUID))
	require.Len(t, told, 1, "ordinary chatter stays silent")

	// A button press is deliberate too.
	press := groupText("mallory", "")
	press.Payload = imbot.NewPayload("pj", "thread-1", "req-1", "allow")
	require.True(t, gate(press, imbot.PlatformTelegram, setting.UUID))
	require.Len(t, told, 1, "the same member's button press is inside the window")

	// Each member has their own bootstrap.
	require.True(t, gate(groupText("eve", "/h"), imbot.PlatformTelegram, setting.UUID))
	require.Len(t, told, 2)
	require.Equal(t, "eve", told[1].Sender.ID)
}

// A group whose Remote Control is disabled must not advertise itself, even to
// a deliberate command: the actor gate is reached only after the group's
// capability allows the request.
func TestGroupGateUnknownActorNotToldWhenGroupDisabled(t *testing.T) {
	sm, setting, _ := groupAuthorizationFixture(t)
	require.NoError(t, sm.BotAccess().SetGroupCapability(context.Background(), setting.UUID,
		(groupID(t, sm, setting)), access.CapabilityRemoteControl, access.EffectDeny))
	notified := 0
	gate := bot.AuthorizationGateWithLimiter(sm.BotAccess(), access.NewEvaluator(sm.BotAccess()), sm.RemoteChats(), false, nil,
		nil, func(imbot.Message, imbot.Platform, string) { notified++ }, nil, nil)

	require.True(t, gate(groupText("mallory", "/h"), imbot.PlatformTelegram, setting.UUID))
	require.Equal(t, 0, notified, "a disabled group stays silent")
}

func groupID(t *testing.T, sm *db.StoreManager, setting db.Settings) string {
	t.Helper()
	groups, err := sm.BotAccess().ListGroups(context.Background(), setting.UUID)
	require.NoError(t, err)
	require.Len(t, groups, 1)
	return groups[0].ID
}

// A /bind CODE from an unregistered group member is routed to the invite
// redeemer, not to the ID bootstrap; a /bind without a code is still the
// redeemer's (it answers with usage).
func TestGroupGateUnregisteredActorBindGoesToInviteRedeemer(t *testing.T) {
	sm, setting, group := groupAuthorizationFixture(t)
	invites := bot.NewGroupInviteManager()
	invite, err := invites.Mint(setting.UUID, group.ID, "operator")
	require.NoError(t, err)

	var bound []imbot.Message
	gate := bot.AuthorizationGateWithLimiter(sm.BotAccess(), access.NewEvaluator(sm.BotAccess()), sm.RemoteChats(), false, nil,
		func(imbot.Message, imbot.Platform, string, access.ActionName, bool) {
			t.Fatal("a denial notice must not run for /bind")
		},
		func(imbot.Message, imbot.Platform, string) {
			t.Fatal("the ID bootstrap must not run for /bind")
		},
		func(msg imbot.Message, _ imbot.Platform, botUUID, groupID string) {
			require.Equal(t, setting.UUID, botUUID)
			require.Equal(t, group.ID, groupID)
			bound = append(bound, msg)
		}, nil)

	require.True(t, gate(groupText("mallory", "/bind "+invite.Code), imbot.PlatformTelegram, setting.UUID))
	require.Len(t, bound, 1)
	require.Equal(t, "mallory", bound[0].Sender.ID)

	require.True(t, gate(groupText("mallory", "/bind"), imbot.PlatformTelegram, setting.UUID),
		"a bare /bind is still the redeemer's (usage reply)")
	require.Len(t, bound, 2)

	// The invite is untouched by the gate; only the manager consumes it.
	_, ok := invites.Current(setting.UUID, group.ID)
	require.True(t, ok)
}

// A group whose Remote Control is disabled never reaches the invite redeemer:
// a code cannot join a group the operator has not enabled.
func TestGroupGateInviteNotRedeemedWhenGroupDisabled(t *testing.T) {
	sm, setting, group := groupAuthorizationFixture(t)
	require.NoError(t, sm.BotAccess().SetGroupCapability(context.Background(), setting.UUID,
		group.ID, access.CapabilityRemoteControl, access.EffectDeny))
	invites := bot.NewGroupInviteManager()
	invite, err := invites.Mint(setting.UUID, group.ID, "operator")
	require.NoError(t, err)

	redeemed := false
	gate := bot.AuthorizationGateWithLimiter(sm.BotAccess(), access.NewEvaluator(sm.BotAccess()), sm.RemoteChats(), false, nil,
		nil, nil,
		func(imbot.Message, imbot.Platform, string, string) { redeemed = true }, nil)

	require.True(t, gate(groupText("mallory", "/bind "+invite.Code), imbot.PlatformTelegram, setting.UUID))
	require.False(t, redeemed, "a disabled group stays silent")
}

// An actor the operator already added is not routed to the redeemer: /bind is
// an ordinary (start) command for them, so the gate lets it through to the
// normal command handler.
func TestGroupGateRegisteredActorBindIsNotRedeemed(t *testing.T) {
	sm, setting, group := groupAuthorizationFixture(t)
	_, err := sm.BotAccess().AddGroupActor(context.Background(), setting.UUID, group.ID, "alice", "Alice", "Controller")
	require.NoError(t, err)
	invites := bot.NewGroupInviteManager()
	invite, err := invites.Mint(setting.UUID, group.ID, "operator")
	require.NoError(t, err)

	redeemed := false
	gate := bot.AuthorizationGateWithLimiter(sm.BotAccess(), access.NewEvaluator(sm.BotAccess()), sm.RemoteChats(), false, nil,
		nil, nil,
		func(imbot.Message, imbot.Platform, string, string) { redeemed = true }, nil)

	require.False(t, gate(groupText("alice", "/bind "+invite.Code), imbot.PlatformTelegram, setting.UUID),
		"a registered actor's /bind is not the invite path")
	require.False(t, redeemed)
}

// Commands that change the session every member shares are privileged in a
// group even though they are ordinary start commands in a direct chat.
func TestGroupGateSharedSessionCommandsNeedPrivileged(t *testing.T) {
	sm, setting, group := groupAuthorizationFixture(t)
	actor, err := sm.BotAccess().AddGroupActor(context.Background(), setting.UUID, group.ID, "alice", "Alice", "Controller")
	require.NoError(t, err)
	gate := newGroupGate(t, sm, setting, nil)

	for _, text := range []string{"/yolo", "/new", "/clear", "/session 1"} {
		require.True(t, gate(groupText("alice", text), imbot.PlatformTelegram, setting.UUID),
			"%q must need privileged in a group", text)
	}

	require.NoError(t, sm.BotAccess().SetGroupActorPermission(context.Background(), setting.UUID, group.ID, actor.ID,
		access.CapabilityRemoteControl, access.ActionRemoteControlPrivileged, access.EffectAllow))
	for _, text := range []string{"/yolo", "/session 1"} {
		require.False(t, gate(groupText("alice", text), imbot.PlatformTelegram, setting.UUID),
			"privileged admits %q", text)
	}

	// A start-only controller keeps the cheap, non-binding commands.
	for _, text := range []string{"/status", "/verbose on", "/btw how does this work?", "/compact"} {
		require.False(t, gate(groupText("alice", text), imbot.PlatformTelegram, setting.UUID),
			"%q stays a start command", text)
	}
}

// The trigger limiter admits a burst and then refuses, and it is per sender,
// so one member's flood does not silence another.
func TestTriggerRateLimitBurstAndIsolation(t *testing.T) {
	limiter := bot.NewRateLimiter(2, time.Hour, 0)
	handler := bot.TriggerRateLimit(nil, limiter) // nil manager: refuses without sending

	msg := groupText("alice", "hello")
	require.False(t, handler(msg, imbot.PlatformTelegram, "bot-1"), "first message")
	require.False(t, handler(msg, imbot.PlatformTelegram, "bot-1"), "second message")
	require.True(t, handler(msg, imbot.PlatformTelegram, "bot-1"), "third message is throttled")
	require.False(t, handler(groupText("bob", "hello"), imbot.PlatformTelegram, "bot-1"),
		"another sender has its own budget")
}
