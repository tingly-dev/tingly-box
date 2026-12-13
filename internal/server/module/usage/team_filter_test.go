package usage

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/internal/db"
)

// A Team scope on the dashboard sends team_id: every endpoint the dashboard
// reads must narrow to that Team's requests (the Team recorded at request
// time), not ignore the parameter and return everything.
func TestTeamIDFiltersEveryDashboardEndpoint(t *testing.T) {
	sm, err := db.NewStoreManager(t.TempDir())
	require.NoError(t, err)
	defer sm.Close()
	store := sm.Usage()

	now := time.Now()
	for _, r := range []db.UsageRecord{
		{UserID: "key-platform", TeamID: "team-platform", InputTokens: 100, OutputTokens: 10},
		{UserID: "key-design", TeamID: "team-design", InputTokens: 7000, OutputTokens: 700},
		{UserID: "key-design", TeamID: "team-design", InputTokens: 7000, OutputTokens: 700},
		{UserID: "admin", InputTokens: 5000, OutputTokens: 500},
	} {
		r.ProviderUUID, r.ProviderName, r.Model, r.Scenario = "prov-1", "openai", "gpt", "team"
		r.Timestamp, r.Status, r.Streamed = now, "success", true
		r.LatencyMs, r.TTFTMs = 3000, 200
		require.NoError(t, store.RecordUsage(&r))
	}

	gin.SetMode(gin.TestMode)
	router := gin.New()
	h := NewHandler(store)
	router.GET("/usage/stats", h.GetStats)
	router.GET("/usage/timeseries", h.GetTimeSeries)
	router.GET("/usage/records", h.GetRecords)
	router.GET("/usage/performance", h.GetPerformanceSummary)

	query := url.Values{
		"team_id":    {"team-platform"},
		"start_time": {now.Add(-time.Hour).Format(time.RFC3339)},
		"end_time":   {now.Add(time.Hour).Format(time.RFC3339)},
	}
	get := func(path string, extra url.Values) map[string]any {
		q := url.Values{}
		for k, v := range query {
			q[k] = v
		}
		for k, v := range extra {
			q[k] = v
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path+"?"+q.Encode(), nil))
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		var body map[string]any
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
		return body
	}
	sumRequests := func(rows []any) float64 {
		total := 0.0
		for _, row := range rows {
			total += row.(map[string]any)["request_count"].(float64)
		}
		return total
	}

	t.Run("stats", func(t *testing.T) {
		body := get("/usage/stats", url.Values{"group_by": {"user"}})
		rows := body["data"].([]any)
		require.Len(t, rows, 1)
		require.Equal(t, "key-platform", rows[0].(map[string]any)["user_id"])
	})
	t.Run("timeseries", func(t *testing.T) {
		body := get("/usage/timeseries", url.Values{"interval": {"minute"}})
		require.Equal(t, 1.0, sumRequests(body["data"].([]any)))
	})
	t.Run("records", func(t *testing.T) {
		body := get("/usage/records", nil)
		rows := body["data"].([]any)
		require.Len(t, rows, 1)
		require.Equal(t, "key-platform", rows[0].(map[string]any)["user_id"])
	})
	t.Run("performance", func(t *testing.T) {
		body := get("/usage/performance", nil)
		ttft := body["ttft"].(map[string]any)
		require.Equal(t, 1.0, ttft["sample_count"])
	})
}

func TestTeamUserStatsKeepRequestTimeOwnershipAcrossPages(t *testing.T) {
	sm, err := db.NewStoreManager(t.TempDir())
	require.NoError(t, err)
	defer sm.Close()
	now := time.Now()
	for _, team := range []string{"a", "a", "b", ""} {
		require.NoError(t, sm.Usage().RecordUsage(&db.UsageRecord{UserID: "same", TeamID: team, Timestamp: now, Model: team, InputTokens: 10, CacheReadTokens: 3, Status: "success"}))
	}
	router := gin.New()
	router.GET("/stats", NewHandler(sm.Usage()).GetStats)
	totals := map[string]int64{}
	for _, offset := range []string{"0", "1", "2"} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/stats?group_by=team_user&limit=1&offset="+offset+"&end_time="+url.QueryEscape(now.Add(time.Hour).Format(time.RFC3339)), nil))
		var response UsageStatsResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
		require.Len(t, response.Data, 1)
		row := response.Data[0]
		require.Empty(t, row.Model)
		require.Equal(t, "same", row.UserID)
		require.Equal(t, 3*row.RequestCount, row.CacheReadTokens)
		totals[row.Key] += row.InputTokens
	}
	require.Equal(t, map[string]int64{"a": 20, "b": 10, "": 10}, totals)
}
