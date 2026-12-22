package bot_test

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/imbot"
	"github.com/tingly-dev/tingly-box/imbot/platform/tingly"
	"github.com/tingly-dev/tingly-box/remote/bot"
	"github.com/tingly-dev/tingly-box/remote/channel/imchannel"
)

// switchConsumer is a consumer whose mount the test flips, counting how many
// running bots it was attached to.
type switchConsumer struct {
	name     string
	mounted  atomic.Bool
	attaches atomic.Int32
}

func (c *switchConsumer) Name() string                { return c.name }
func (c *switchConsumer) Mounted(bot.BotSetting) bool { return c.mounted.Load() }
func (c *switchConsumer) Attach(context.Context, bot.BotSetting, *imbot.Manager, *imchannel.IMPrompter, bot.ChatStoreInterface, *bot.PairingManager) (*bot.Attached, error) {
	c.attaches.Add(1)
	return &bot.Attached{}, nil
}

// A running bot's consumers are fixed when it starts. Turning Remote Control
// on for a bot that was already running for Notify used to leave it without
// the remote_agent consumer until a server restart: Sync saw the bot running
// and left it alone, so chats bound to it passed the gate and then reached no
// handler — their messages had no effect. Sync now restarts a running bot
// whose set of mounted consumers changed, and leaves an unchanged one alone.
func TestManager_SyncRemountsRunningBotWhenItsMountsChange(t *testing.T) {
	uuid := fmt.Sprintf("remount-bot-%d", time.Now().UnixNano())
	tr := tingly.NewInProcessTransport()
	tingly.Register(uuid, tr)
	t.Cleanup(func() { tingly.Unregister(uuid) })

	store := &fakeSettingsStore{settings: map[string]bot.BotSetting{
		uuid: {UUID: uuid, Name: "remount", Platform: "tingly", AuthType: "none", Auth: map[string]string{}, Enabled: true},
	}}
	notify := &switchConsumer{name: "notify"}
	remote := &switchConsumer{name: "remote_agent"}
	notify.mounted.Store(true)
	m := bot.NewManager(store, notify, remote)
	m.SetChatStore(bot.NewMemoryChatStore())

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	t.Cleanup(func() { m.Stop(uuid); m.WaitForStop(uuid, 5*time.Second) })

	require.NoError(t, m.Start(ctx, uuid))
	require.Eventually(t, func() bool { return notify.attaches.Load() == 1 }, 2*time.Second, 10*time.Millisecond)
	require.Zero(t, remote.attaches.Load())

	// Nothing changed: Sync must not bounce the bot.
	require.NoError(t, m.Sync(ctx))
	time.Sleep(50 * time.Millisecond)
	require.EqualValues(t, 1, notify.attaches.Load(), "an unchanged bot must not be restarted")

	// Remote Control turned on while the bot runs.
	remote.mounted.Store(true)
	require.NoError(t, m.Sync(ctx))
	require.Eventually(t, func() bool { return remote.attaches.Load() == 1 }, 5*time.Second, 10*time.Millisecond,
		"the running bot never picked up the newly mounted remote_agent consumer")
	require.True(t, m.IsRunning(uuid))

	// And off again: the consumer must be detached, not linger.
	remote.mounted.Store(false)
	require.NoError(t, m.Sync(ctx))
	require.Eventually(t, func() bool { return notify.attaches.Load() == 3 }, 5*time.Second, 10*time.Millisecond)
	require.EqualValues(t, 1, remote.attaches.Load())
	require.True(t, m.IsRunning(uuid))
}

// Remount is what the host calls right after a capability switch, so the
// change applies at once instead of on the next reconcile tick.
func TestManager_RemountAppliesAtOnceAndIsANoOpOtherwise(t *testing.T) {
	uuid := fmt.Sprintf("remount-now-%d", time.Now().UnixNano())
	tr := tingly.NewInProcessTransport()
	tingly.Register(uuid, tr)
	t.Cleanup(func() { tingly.Unregister(uuid) })

	store := &fakeSettingsStore{settings: map[string]bot.BotSetting{
		uuid: {UUID: uuid, Name: "remount", Platform: "tingly", AuthType: "none", Auth: map[string]string{}, Enabled: true},
	}}
	notify := &switchConsumer{name: "notify"}
	remote := &switchConsumer{name: "remote_agent"}
	notify.mounted.Store(true)
	m := bot.NewManager(store, notify, remote)
	m.SetChatStore(bot.NewMemoryChatStore())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	t.Cleanup(func() { m.Stop(uuid); m.WaitForStop(uuid, 5*time.Second) })

	restarted, err := m.Remount(ctx, uuid)
	require.NoError(t, err)
	require.False(t, restarted, "a stopped bot is not Remount's business")

	require.NoError(t, m.Start(ctx, uuid))
	require.Eventually(t, func() bool { return notify.attaches.Load() == 1 }, 2*time.Second, 10*time.Millisecond)
	restarted, err = m.Remount(ctx, uuid)
	require.NoError(t, err)
	require.False(t, restarted)

	remote.mounted.Store(true)
	restarted, err = m.Remount(ctx, uuid)
	require.NoError(t, err)
	require.True(t, restarted)
	require.True(t, m.IsRunning(uuid))
	require.Eventually(t, func() bool { return remote.attaches.Load() == 1 }, 2*time.Second, 10*time.Millisecond)
}
