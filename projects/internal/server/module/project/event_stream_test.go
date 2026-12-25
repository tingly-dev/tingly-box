package project

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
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
	r.GET("/events", h.events)
	srv := httptest.NewServer(r)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, srv.URL+"/events", nil)
	require.NoError(t, err)
	defer conn.CloseNow()
	watch := func(id string, on bool) { t.Helper(); require.NoError(t, wsjson.Write(ctx, conn, EventWatch{id, on})) }
	read := func(id, state string) EventFrame {
		t.Helper()
		var f EventFrame
		require.NoError(t, wsjson.Read(ctx, conn, &f))
		require.Equal(t, id, f.Project)
		require.Equal(t, state, f.State)
		return f
	}
	p, q := db.Project{Name: "p"}, db.Project{Name: "q"}
	require.NoError(t, store.CreateProject(&p))
	require.NoError(t, store.CreateProject(&q))
	for _, id := range []string{"*", "missing"} {
		watch(id, true)
		read(id, "detached")
	}
	for _, id := range []string{"", p.ID, q.ID} {
		watch(id, true)
		read(id, "ready")
	}
	publish := func(id string) { hub.Publish(rt.Event{ProjectID: id, Type: rt.EventMessageDelta}) }
	watch(p.ID, true)
	publish(p.ID)
	require.Contains(t, string(read(p.ID, "").Event), "message_delta")
	watch(p.ID, false)
	watch(q.ID, false)
	watch(q.ID, true)
	read(q.ID, "ready")
	publish(p.ID)
	hub.Publish(rt.Event{ProjectID: p.ID, Type: rt.EventProject})
	require.Contains(t, string(read("", "").Event), p.ID)
	publish(q.ID)
	read(q.ID, "")
}
