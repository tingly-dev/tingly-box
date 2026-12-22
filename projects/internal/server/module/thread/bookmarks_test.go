package thread

import (
	"bytes"
	"encoding/json"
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
	call := func(method, path string, body BookmarkRequest, status int) string {
		t.Helper()
		b, err := json.Marshal(body)
		require.NoError(t, err)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(method, path, bytes.NewReader(b)))
		require.Equal(t, status, w.Code, w.Body.String())
		return w.Body.String()
	}
	question, answer := "private question", strings.Repeat("answer ", 100)+"end of answer"
	pair := h.btwResponse(p.MainThreadID, question, rt.SideAnswer{Answer: answer})
	list := func() string { return call("GET", "/bookmarks", BookmarkRequest{}, 200) }
	read := "/bookmarks?thread=" + p.MainThreadID
	path := "/" + p.MainThreadID + "/bookmarks/"
	req := BookmarkRequest{Side: "answer", Text: answer, Receipt: pair.AnswerReceipt}
	call("PUT", path+pair.QuestionID, req, 400)
	call("PUT", "/"+other.ID+"/bookmarks/"+pair.AnswerID, req, 400)
	changed := req
	changed.Text = "forged"
	call("PUT", path+pair.AnswerID, changed, 400)
	changed = req
	changed.Side = "question"
	call("PUT", path+pair.AnswerID, changed, 400)
	require.JSONEq(t, `{"bookmarks":[]}`, list())
	call("PUT", path+pair.AnswerID, req, 200)
	require.NotContains(t, list(), "end of answer")
	result := call("GET", read, BookmarkRequest{}, 200)
	require.Contains(t, result, answer)
	require.NotContains(t, result, question)
	require.NotContains(t, result, pair.AnswerReceipt)
	call("PUT", path+pair.QuestionID, BookmarkRequest{Side: "question", Text: question, Receipt: pair.QuestionReceipt}, 200)
	require.Contains(t, list(), question)
	call("DELETE", path+pair.AnswerID, BookmarkRequest{}, 200)
	require.NotContains(t, list(), pair.AnswerID)
	at := time.Now()
	require.NoError(t, store.SetProjectDeleted(p.ID, &at))
	require.JSONEq(t, `{"bookmarks":[]}`, list())
	require.NotContains(t, call("GET", read, BookmarkRequest{}, 404), question)
	call("PUT", path+pair.AnswerID, req, 404)
	call("DELETE", path+pair.QuestionID, BookmarkRequest{}, 404)
	events, err := store.ListThreadEvents(p.MainThreadID)
	require.NoError(t, err)
	require.Empty(t, events)
}
