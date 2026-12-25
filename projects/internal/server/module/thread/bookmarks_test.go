package thread

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	rt "github.com/tingly-dev/tingly-box/projects/internal/project"
)

func TestBookmarkSideMessages(t *testing.T) {
	store, err := db.Open(":memory:")
	require.NoError(t, err)
	defer store.Close()
	var p db.Project
	require.NoError(t, store.CreateProjectWithMain(&p, &db.Thread{}, ""))
	other := &db.Thread{ProjectID: p.ID}
	require.NoError(t, store.CreateThread(other))
	h := NewHandler(&rt.Service{Store: store})
	router := gin.New()
	router.GET("/bookmarks", h.bookmarks)
	router.PUT("/:id/bookmarks/:target", h.changeBookmark)
	router.DELETE("/:id/bookmarks/:target", h.changeBookmark)
	call := func(method, path string, status int) string {
		t.Helper()
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(method, path, nil))
		require.Equal(t, status, w.Code, w.Body.String())
		return w.Body.String()
	}
	question, answer := "private question", strings.Repeat("answer ", 100)+"end of answer"
	q, a, err := store.RecordSideExchange(db.ThreadEvent{ThreadID: p.MainThreadID, Content: question}, answer, false)
	require.NoError(t, err)
	list := func() string { return call("GET", "/bookmarks", 200) }
	read := "/bookmarks?thread=" + p.MainThreadID
	path := "/" + p.MainThreadID + "/bookmarks/"
	call("PUT", "/"+other.ID+"/bookmarks/"+a, 404)
	require.JSONEq(t, `{"bookmarks":[]}`, list())
	call("PUT", path+a, 200)
	require.NotContains(t, list(), "end of answer")
	result := call("GET", read, 200)
	require.Contains(t, result, answer)
	require.NotContains(t, result, question)
	require.Contains(t, result, `"side":"answer"`)
	call("PUT", path+q, 200)
	require.Contains(t, list(), question)
	call("DELETE", path+a, 200)
	require.NotContains(t, list(), a)
	call("PUT", path+a, 200)
	require.Contains(t, call("GET", read, 200), answer)
	at := time.Now()
	require.NoError(t, store.SetProjectDeleted(p.ID, &at))
	require.JSONEq(t, `{"bookmarks":[]}`, list())
	require.NotContains(t, call("GET", read, 404), question)
	call("PUT", path+a, 404)
	call("DELETE", path+q, 404)
	events, err := store.ListThreadEvents(p.MainThreadID)
	require.NoError(t, err)
	require.Empty(t, events)
}

// A saved file lists its attachments from the event; the coordinator's read
// names its copy. Nothing is checked on disk (the file need not exist).
func TestBookmarkFiles(t *testing.T) {
	store, err := db.Open(":memory:")
	require.NoError(t, err)
	defer store.Close()
	var p db.Project
	require.NoError(t, store.CreateProjectWithMain(&p, &db.Thread{}, ""))
	th := &db.Thread{ProjectID: p.ID}
	require.NoError(t, store.CreateThread(th))
	payload := rt.AttachmentsPayload([]rt.Attachment{{Name: "gone.png", Path: "uploads/0123456789ab-gone.png", Type: "image/png", Size: 4}})
	sent := db.ThreadEvent{ThreadID: th.ID, Kind: db.EvFile, Content: "chart", Payload: payload}
	require.NoError(t, store.AddThreadEvent(&sent))
	copied := db.ThreadEvent{ThreadID: p.MainThreadID, Kind: db.EvFile, Content: "chart", Payload: payload, Source: db.SourceThread, SourceRef: th.ID}
	require.NoError(t, store.AddThreadEvent(&copied))
	h := NewHandler(&rt.Service{Store: store})
	router := gin.New()
	router.GET("/bookmarks", h.bookmarks)
	router.PUT("/:id/bookmarks/:target", h.changeBookmark)
	call := func(method, path string) string {
		t.Helper()
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(method, path, nil))
		require.Equal(t, 200, w.Code, w.Body.String())
		return w.Body.String()
	}
	call("PUT", "/"+p.MainThreadID+"/bookmarks/"+copied.ID)
	all := call("GET", "/bookmarks")
	require.Contains(t, all, `"id":"`+sent.ID+`"`)
	require.Contains(t, all, `"files":[{"name":"gone.png","path":"uploads/0123456789ab-gone.png","type":"image/png","size":4}]`)
	require.Contains(t, all, `"excerpt":"chart"`)
	require.NotContains(t, all, "copy_id")
	require.Contains(t, call("GET", "/bookmarks?thread="+p.MainThreadID), `"copy_id":"`+copied.ID+`"`)
}
