package project

import (
	"bufio"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	rt "github.com/tingly-dev/tingly-box/projects/internal/project"
)

func TestMultiplexedProjectEvents(t *testing.T) {
	store, err := db.Open(":memory:")
	require.NoError(t, err)
	defer store.Close()
	hub := rt.NewHub()
	h := NewHandler(&rt.Service{Store: store, Hub: hub})
	r := gin.New()
	r.GET("/events", h.allEvents)
	r.PUT("/events", h.watchEvents)
	srv := httptest.NewServer(r)
	defer srv.Close()
	client := &http.Client{Timeout: 10 * time.Second}
	req, _ := http.NewRequest("GET", srv.URL+"/events?mux=true", nil)
	req.Header.Set("Authorization", "Bearer a")
	resp, err := client.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	token := resp.Header.Get("X-Projects-Stream")
	require.NotEmpty(t, token)
	change := func(auth, id string, watch bool) int {
		t.Helper()
		raw, _ := json.Marshal(WatchEventsRequest{Stream: token, Project: id, Watch: watch})
		req, _ := http.NewRequest("PUT", srv.URL+"/events", bytes.NewReader(raw))
		req.Header.Set("Authorization", auth)
		result, err := client.Do(req)
		require.NoError(t, err)
		result.Body.Close()
		return result.StatusCode
	}
	p, q := db.Project{Name: "p"}, db.Project{Name: "q"}
	require.NoError(t, store.CreateProject(&p))
	require.NoError(t, store.CreateProject(&q))
	require.Equal(t, 410, change("Bearer b", p.ID, true))
	require.Equal(t, 400, change("Bearer a", "*", true))
	require.Equal(t, 404, change("Bearer a", "missing", true))
	sc := bufio.NewScanner(resp.Body)
	require.True(t, sc.Scan())
	require.Equal(t, ": connected", sc.Text())
	require.True(t, sc.Scan())
	for _, id := range []string{p.ID, q.ID} {
		require.Equal(t, 200, change("Bearer a", id, true))
		for _, want := range []string{"event: ready", "data: " + id, ""} {
			require.True(t, sc.Scan())
			require.Equal(t, want, sc.Text())
		}
	}
	require.Equal(t, 200, change("Bearer a", p.ID, true)) // no second ready
	read := func(kind, id string) {
		t.Helper()
		named := false
		for sc.Scan() {
			line := sc.Text()
			if line == "event: project" {
				named = true
			}
			if !strings.HasPrefix(line, "data: ") {
				continue
			}
			var ev rt.Event
			require.NoError(t, json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &ev))
			require.Equal(t, kind, ev.Type)
			require.Equal(t, id, ev.ProjectID)
			require.Equal(t, kind == rt.EventMessageDelta, named)
			return
		}
		t.Fatalf("stream ended before %s: %v", kind, sc.Err())
	}
	publish := func(id string) { hub.Publish(rt.Event{ProjectID: id, Type: rt.EventMessageDelta}) }
	publish(p.ID)
	read(rt.EventMessageDelta, p.ID)
	publish(q.ID)
	read(rt.EventMessageDelta, q.ID)
	require.Equal(t, 200, change("Bearer a", p.ID, false))
	publish(p.ID)
	hub.Publish(rt.Event{ProjectID: p.ID, Type: rt.EventProject})
	read(rt.EventProject, p.ID)
	publish(q.ID)
	read(rt.EventMessageDelta, q.ID)
	resp.Body.Close()
	require.Eventually(t, func() bool { _, ok := h.streams.Load(token); return !ok }, time.Second, 10*time.Millisecond)
	require.Equal(t, 410, change("Bearer a", q.ID, true))
}
