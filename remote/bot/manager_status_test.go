package bot_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestManager_BotStatusFollowsTheRunningBot asserts the host can read a
// running bot's platform status (where a paused WeChat session shows up) and
// gets nothing once the bot stops.
func TestManager_BotStatusFollowsTheRunningBot(t *testing.T) {
	uuid := fmt.Sprintf("status-bot-%d", time.Now().UnixNano())
	m, store, _, _ := newChannelTestManager(t, uuid,
		`[{"name":"remote_agent","enabled":false},{"name":"claude_code","chat_id":"dm:ops"}]`)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	require.Nil(t, m.BotStatus(uuid), "a bot that never started has no status")
	require.NoError(t, m.Start(ctx, uuid))
	require.Eventually(t, func() bool {
		st := m.BotStatus(uuid)
		return st != nil && st.Connected
	}, 3*time.Second, 20*time.Millisecond, "running bot never reported a connected status")
	require.Zero(t, m.BotStatus(uuid).PausedUntil)

	store.setScenarios(uuid, `[{"name":"remote_agent","enabled":false},{"name":"claude_code","chat_id":"dm:ops","enabled":false}]`)
	require.NoError(t, m.Sync(ctx))
	require.True(t, m.WaitForStop(uuid, 5*time.Second))
	require.Nil(t, m.BotStatus(uuid), "a stopped bot has no status")
}
