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
	"github.com/tingly-dev/tingly-box/internal/webtools/deepseek"
)

func TestDeepSeekWebtoolsDoNotRecordModelUsage(t *testing.T) {
	cfg, err := config.NewConfig(config.WithConfigDir(t.TempDir()))
	require.NoError(t, err)
	defer cfg.StoreManager().Close()
	s := &Server{config: cfg}
	require.NoError(t, s.UsageStore().RecordUsage(&db.UsageRecord{ProviderUUID: "p", ProviderName: "Provider", Model: "chat", InputTokens: 12, OutputTokens: 8}))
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
	// The direct token authenticates every call; web tools never create usage rows.
	service := deepseek.Direct("key", upstream.URL)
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
