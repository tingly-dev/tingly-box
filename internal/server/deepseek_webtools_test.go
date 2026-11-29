package server

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/db"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

func TestDeepSeekProviderResolution(t *testing.T) {
	providers := []*typ.Provider{
		nil,
		{UUID: "disabled", Enabled: false, APIBase: "https://api.deepseek.com/v1", Token: "key"},
		{UUID: "third-party", Name: "DeepSeek", Enabled: true, APIBase: "https://other.example/v1", Token: "key"},
		{UUID: "fake-host", Enabled: true, APIBase: "https://api.deepseek.com.evil.example/v1", Token: "key"},
		{UUID: "oauth", Enabled: true, APIBase: "https://api.deepseek.com/v1", AuthType: typ.AuthTypeOAuth, Token: "key"},
		{UUID: "no-key", Enabled: true, APIBase: "https://api.deepseek.com/v1"},
	}
	require.Nil(t, resolveDeepSeekProvider(providers))
	providers = append(providers, &typ.Provider{UUID: "b", Enabled: true, APIBase: "https://api.deepseek.com/anthropic", Token: "b-key"})
	require.Equal(t, "b", resolveDeepSeekProvider(providers).UUID)
	providers = append(providers, &typ.Provider{UUID: "a", Enabled: true, APIBase: "https://other.example", APIBaseOpenAI: "https://api.deepseek.com/v1", Token: "a-key"})
	require.Equal(t, "a", resolveDeepSeekProvider(providers).UUID)
	require.Equal(t, "disabled", providers[1].UUID, "resolver must not sort the caller's configuration in place")
}

func TestDeepSeekWebtoolsDoNotRecordModelUsage(t *testing.T) {
	cfg, err := config.NewConfig(config.WithConfigDir(t.TempDir()))
	require.NoError(t, err)
	defer cfg.StoreManager().Close()
	s := &Server{config: cfg}
	require.NoError(t, s.UsageStore().RecordUsage(&db.UsageRecord{ProviderUUID: "p", ProviderName: "Provider", Model: "chat", InputTokens: 12, OutputTokens: 8}))
	service := s.newDeepSeekWebtools()
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		switch calls {
		case 1:
			fmt.Fprint(w, `{"results":[{"title":"result"}]}`)
		case 2:
			fmt.Fprint(w, `{"content":"page"}`)
		case 3:
			fmt.Fprint(w, `{"results":[]}`)
		default:
			w.WriteHeader(402)
			fmt.Fprint(w, `{"error":{"message":"balance"}}`)
		}
	}))
	defer upstream.Close()
	service.Resolve = func() *typ.Provider {
		return &typ.Provider{UUID: "p", Name: "DeepSeek", APIBase: upstream.URL, Token: "key"}
	}
	for i, op := range []string{"search", "fetch", "search", "search"} {
		_, _, err := service.Call(context.Background(), op, []byte(`{}`))
		if i < 3 {
			require.NoError(t, err)
		} else {
			require.Error(t, err)
		}
	}
	require.Equal(t, 4, calls)
	records, total, err := s.UsageStore().GetRecords(time.Time{}, time.Time{}, nil, 100, 0)
	require.NoError(t, err)
	require.EqualValues(t, 1, total, "web tool calls must not create model usage rows")
	require.Len(t, records, 1)
	require.Equal(t, "chat", records[0].Model)
	require.Equal(t, 20, records[0].TotalTokens)
}

func TestDeepSeekSelectedProviderMustRemainEligible(t *testing.T) {
	cfg, err := config.NewConfig(config.WithConfigDir(t.TempDir()))
	require.NoError(t, err)
	defer cfg.StoreManager().Close()
	for _, p := range []*typ.Provider{
		{UUID: "a", Name: "Default", Enabled: true, APIBase: "https://api.deepseek.com/v1", Token: "default-key"},
		{UUID: "b", Name: "Selected", Enabled: true, APIBase: "https://api.deepseek.com/v1", Token: "selected-key"},
		{UUID: "third-party", Name: "Third party", Enabled: true, APIBase: "https://other.example/v1", Token: "key"},
	} {
		require.NoError(t, cfg.AddProvider(p))
	}
	service := (&Server{config: cfg}).newDeepSeekWebtools()
	selected := service.ForProvider("b")
	require.Equal(t, "b", selected.Resolve().UUID)
	require.False(t, service.ForProvider("").Available())
	require.False(t, service.ForProvider("missing").Available())
	require.False(t, service.ForProvider("third-party").Available())
	p, err := cfg.GetProviderByUUID("b")
	require.NoError(t, err)
	p.Token = "rotated-key"
	require.NoError(t, cfg.UpdateProvider("b", p))
	require.Equal(t, "rotated-key", selected.Resolve().Token)
	p.Enabled = false
	require.NoError(t, cfg.UpdateProvider("b", p))
	require.False(t, selected.Available())
	require.True(t, service.Available(), "disabling one account does not invalidate the other account")
	require.NoError(t, cfg.DeleteProvider("b"))
	require.False(t, selected.Available())
}
