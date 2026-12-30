package imbot

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	imbotlib "github.com/tingly-dev/tingly-box/imbot"
	"github.com/tingly-dev/tingly-box/imbot/platform/tingly"
	"github.com/tingly-dev/tingly-box/internal/db"
	"github.com/tingly-dev/tingly-box/internal/remotehost"
	"github.com/tingly-dev/tingly-box/remote/access"
	"github.com/tingly-dev/tingly-box/remote/bot"
	"github.com/tingly-dev/tingly-box/remote/channel/imchannel"
)

func putCapabilityForTest(t *testing.T, router http.Handler, botUUID string, capability access.CapabilityName, enabled bool) *httptest.ResponseRecorder {
	t.Helper()
	body := []byte(`{"enabled":false}`)
	if enabled {
		body = []byte(`{"enabled":true}`)
	}
	req := httptest.NewRequest(http.MethodPut, "/bots/"+botUUID+"/capabilities/"+string(capability), bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, req)
	return response
}

func TestPutCapabilityReconcilesBotEnabledState(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stores, err := db.NewStoreManager(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { _ = stores.Close() })

	botSettings, err := stores.ImBotSettings().CreateSettings(db.Settings{
		Name: "lifecycle", Platform: "telegram", AuthType: "token",
		Auth: map[string]string{"token": "test"}, Enabled: true,
	})
	require.NoError(t, err)
	require.NoError(t, stores.BotAccess().PutCapability(context.Background(), access.BotCapability{
		BotUUID: botSettings.UUID, Name: access.CapabilityRemoteControl, Enabled: true,
	}))

	handler := &Handler{store: stores.ImBotSettings(), accessStore: stores.BotAccess()}
	router := gin.New()
	router.PUT("/bots/:bot/capabilities/:capability", handler.PutCapability)

	// The last consumer going away turns the otherwise-unused Bot off.
	response := putCapabilityForTest(t, router, botSettings.UUID, access.CapabilityRemoteControl, false)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	stored, err := stores.ImBotSettings().GetSettingsByUUID(botSettings.UUID)
	require.NoError(t, err)
	require.False(t, stored.Enabled)

	// The first consumer coming back starts the Bot again.
	response = putCapabilityForTest(t, router, botSettings.UUID, access.CapabilityNotify, true)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	stored, err = stores.ImBotSettings().GetSettingsByUUID(botSettings.UUID)
	require.NoError(t, err)
	require.True(t, stored.Enabled)

	// Disabling one consumer must preserve an explicit Bot-off gate while a
	// different consumer remains configured.
	require.NoError(t, stores.BotAccess().PutCapability(context.Background(), access.BotCapability{
		BotUUID: botSettings.UUID, Name: access.CapabilityRemoteControl, Enabled: true,
	}))
	require.NoError(t, stores.ImBotSettings().SetEnabled(botSettings.UUID, false))
	response = putCapabilityForTest(t, router, botSettings.UUID, access.CapabilityRemoteControl, false)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	stored, err = stores.ImBotSettings().GetSettingsByUUID(botSettings.UUID)
	require.NoError(t, err)
	require.False(t, stored.Enabled)
}

// attachCounter is a consumer that counts the running bots it was attached to.
type attachCounter struct {
	name     string
	attaches atomic.Int32
}

func (c *attachCounter) Name() string                { return c.name }
func (c *attachCounter) Mounted(bot.BotSetting) bool { return true }
func (c *attachCounter) Attach(context.Context, bot.BotSetting, *imbotlib.Manager, *imchannel.IMPrompter, bot.ChatStoreInterface, *bot.PairingManager) (*bot.Attached, error) {
	c.attaches.Add(1)
	return &bot.Attached{}, nil
}

// Turning Remote Control on for a bot already running for Notify must attach
// the remote_agent consumer at once. It used to see the bot running, leave it
// alone, and so leave its chats with no handler until a server restart.
func TestPutCapabilityRemountsARunningBot(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stores, err := db.NewStoreManager(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { _ = stores.Close() })

	botSettings, err := stores.ImBotSettings().CreateSettings(db.Settings{
		Name: "remount", Platform: "tingly", AuthType: "none", Auth: map[string]string{}, Enabled: true,
	})
	require.NoError(t, err)
	tingly.Register(botSettings.UUID, tingly.NewInProcessTransport())
	t.Cleanup(func() { tingly.Unregister(botSettings.UUID) })
	require.NoError(t, stores.BotAccess().PutCapability(context.Background(), access.BotCapability{
		BotUUID: botSettings.UUID, Name: access.CapabilityNotify, Enabled: true,
	}))
	require.NoError(t, stores.BotAccess().PutCapability(context.Background(), access.BotCapability{
		BotUUID: botSettings.UUID, Name: access.CapabilityRemoteControl, Enabled: false,
	}))

	notify, remote := &attachCounter{name: "notify"}, &attachCounter{name: "remote_agent"}
	inner := bot.NewManager(remotehost.NewSettingsStore(stores.ImBotSettings()), notify, remote)
	inner.SetChatStore(stores.RemoteChats())
	inner.SetAccessStore(stores.BotAccess())
	mgr := &BotManager{manager: inner, store: stores.ImBotSettings()}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); inner.Stop(botSettings.UUID); inner.WaitForStop(botSettings.UUID, 5*time.Second) })
	require.NoError(t, mgr.StartBot(ctx, botSettings.UUID))
	require.Eventually(t, func() bool { return notify.attaches.Load() == 1 }, 2*time.Second, 10*time.Millisecond)
	require.Zero(t, remote.attaches.Load())

	handler := &Handler{store: stores.ImBotSettings(), accessStore: stores.BotAccess(), botMgr: mgr}
	router := gin.New()
	router.PUT("/bots/:bot/capabilities/:capability", handler.PutCapability)
	response := putCapabilityForTest(t, router, botSettings.UUID, access.CapabilityRemoteControl, true)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())

	require.Eventually(t, func() bool { return remote.attaches.Load() == 1 }, 2*time.Second, 10*time.Millisecond,
		"Remote Control was switched on but the running bot never got its consumer")
	require.True(t, mgr.IsRunning(botSettings.UUID))
}
