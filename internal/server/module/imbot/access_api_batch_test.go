package imbot

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/internal/db"
	"github.com/tingly-dev/tingly-box/remote/access"
)

func TestListCapabilitiesBatchReturnsEveryRequestedBot(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stores, err := db.NewStoreManager(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { _ = stores.Close() })

	first, err := stores.ImBotSettings().CreateSettings(db.Settings{
		Name: "first", Platform: "telegram", AuthType: "token",
		Auth: map[string]string{"token": "test"}, Enabled: true,
	})
	require.NoError(t, err)
	second, err := stores.ImBotSettings().CreateSettings(db.Settings{
		Name: "second", Platform: "telegram", AuthType: "token",
		Auth: map[string]string{"token": "test"}, Enabled: true,
	})
	require.NoError(t, err)
	ctx := context.Background()
	require.NoError(t, stores.BotAccess().PutCapability(ctx, access.BotCapability{
		BotUUID: first.UUID, Name: access.CapabilityNotify, Enabled: true,
	}))

	handler := &Handler{store: stores.ImBotSettings(), accessStore: stores.BotAccess()}
	router := gin.New()
	router.GET("/bots/capabilities", handler.ListCapabilitiesBatch)

	// A duplicate (second) and an unknown UUID are both echoed back; the
	// duplicate is only returned once, in request order.
	req := httptest.NewRequest(http.MethodGet, "/bots/capabilities?bots="+first.UUID+","+second.UUID+",,"+second.UUID+",missing", nil)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, req)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())

	var body CapabilityBatchResponse
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	require.Len(t, body.Bots, 3)
	require.Equal(t, first.UUID, body.Bots[0].BotUUID)
	require.Equal(t, second.UUID, body.Bots[1].BotUUID)
	require.Equal(t, "missing", body.Bots[2].BotUUID)

	// The bot with an explicit notify capability carries it enabled; the other
	// known bot keeps only its defaults (notify rows exist but are disabled);
	// the unknown UUID comes back with a JSON [] (not null) so callers never
	// have to special-case a missing key.
	enabled := func(summary BotCapabilitySummary) map[access.CapabilityName]bool {
		out := make(map[access.CapabilityName]bool, len(summary.Capabilities))
		for _, capability := range summary.Capabilities {
			out[capability.Name] = capability.Enabled
		}
		return out
	}
	require.True(t, enabled(body.Bots[0])[access.CapabilityNotify])
	require.True(t, enabled(body.Bots[0])[access.CapabilityRemoteControl])
	require.False(t, enabled(body.Bots[1])[access.CapabilityNotify])
	require.True(t, enabled(body.Bots[1])[access.CapabilityRemoteControl])
	require.Empty(t, body.Bots[2].Capabilities)
	require.NotNil(t, body.Bots[2].Capabilities)
	require.False(t, body.Bots[0].BotRunning, "no bot manager configured")
}

func TestListCapabilitiesBatchRejectsMissingBots(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stores, err := db.NewStoreManager(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { _ = stores.Close() })

	handler := &Handler{store: stores.ImBotSettings(), accessStore: stores.BotAccess()}
	router := gin.New()
	router.GET("/bots/capabilities", handler.ListCapabilitiesBatch)

	for _, target := range []string{"/bots/capabilities", "/bots/capabilities?bots=,+,"} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, target, nil))
		require.Equal(t, http.StatusUnprocessableEntity, response.Code, target)
	}
}

func TestParseBotUUIDsDedupesAndTrims(t *testing.T) {
	require.Equal(t, []string{"a", "b"}, parseBotUUIDs(" a , b ,a, "))
	require.Empty(t, parseBotUUIDs(""))
}
