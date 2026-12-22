package server

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/server/module/thread"
)

func TestWorkspaceBookmarks(t *testing.T) {
	store, writer := newServer(t, quietAgents())
	reader := client{t: t, base: writer.base}
	var p, folder db.Project
	require.Equal(t, 201, writer.do("POST", "/projects", map[string]any{"name": "API"}, &p))
	require.Equal(t, 200, writer.do("POST", "/projects", map[string]any{"type": "folder", "path": t.TempDir()}, &folder))
	session := &db.Thread{ProjectID: folder.ID, Title: "Review", Status: db.ThreadIdle}
	require.NoError(t, store.CreateThread(session))
	add := func(e db.ThreadEvent) string {
		require.NoError(t, store.AddThreadEvent(&e))
		return e.ID
	}
	message := db.ThreadEvent{ThreadID: p.MainThreadID, Kind: db.EvAssistant, Content: "Check this.\nCITES: secret", Payload: `{"token":"hidden"}`}
	require.NoError(t, store.AddThreadEvent(&message))
	instruction := add(db.ThreadEvent{ThreadID: session.ID, Kind: db.EvUser, Content: strings.Repeat("月", 500)})
	path := func(id, target string) string { return "/projects/threads/" + id + "/bookmarks/" + target }
	list := func(query string) []thread.Bookmark {
		var result thread.BookmarksResponse
		require.Equal(t, 200, reader.do("GET", "/projects/bookmarks"+query, nil, &result))
		return result.Bookmarks
	}
	before, err := store.GetThread(session.ID)
	require.NoError(t, err)
	require.Equal(t, 200, writer.do("PUT", path(p.MainThreadID, message.ID), nil, nil))
	first := list("")
	require.Len(t, first, 1)
	require.True(t, first[0].Main)
	require.Equal(t, "Check this.", first[0].Excerpt)
	require.Equal(t, "API", first[0].ProjectName)
	require.Equal(t, 200, writer.do("PUT", path(session.ID, instruction), map[string]string{}, nil))
	require.Equal(t, 200, reader.do("PUT", path(p.MainThreadID, message.ID), nil, nil))
	all := list("")
	require.Len(t, all, 2)
	require.Equal(t, first[0], all[1], "retry must not change save time or order")
	require.True(t, all[0].Folder)
	require.Equal(t, folder.Path, all[0].Path)
	require.Equal(t, "Review", all[0].ThreadTitle)
	require.Less(t, len([]rune(all[0].Excerpt)), 500)
	require.Equal(t, all[:1], list("?project="+folder.ID))
	require.Equal(t, all[:1], list("?thread="+session.ID))
	require.Empty(t, list("?thread="+session.ID+"&project="+p.ID))
	for _, method := range []string{"PUT", "DELETE"} {
		require.Equal(t, 404, reader.do(method, path(session.ID, instruction)+"?project="+p.ID, nil, nil))
	}
	require.Equal(t, all[:1], list("?thread="+session.ID+"&project="+folder.ID))
	after, err := store.GetThread(session.ID)
	require.NoError(t, err)
	require.Equal(t, before.UpdatedAt, after.UpdatedAt)
	message.Content = "Updated text"
	require.NoError(t, store.UpdateThreadEvent(&message))
	require.Equal(t, "Updated text", list("?thread=" + p.MainThreadID)[0].Excerpt)

	for _, e := range []db.ThreadEvent{
		{Kind: db.EvToolUse}, {Kind: db.EvUser, Source: db.SourceSystem},
		{Kind: db.EvUser, Source: db.SourceThread}, {Kind: db.EvAssistant, Parent: "subagent"},
	} {
		e.ThreadID, e.Content = session.ID, "not a message"
		require.Equal(t, 404, writer.do("PUT", path(session.ID, add(e)), nil, nil))
	}
	require.Equal(t, 404, writer.do("PUT", path(session.ID, message.ID), nil, nil))
	require.Equal(t, 400, writer.do("PUT", path(session.ID, instruction), map[string]string{"text": "injected"}, nil))
	at := time.Now()
	require.NoError(t, store.SetProjectDeleted(p.ID, &at))
	require.Equal(t, all[:1], list(""))
	for _, method := range []string{"PUT", "DELETE"} {
		require.Equal(t, 404, writer.do(method, path(p.MainThreadID, message.ID), nil, nil))
	}
	require.Equal(t, 404, reader.do("GET", "/projects/bookmarks?thread="+p.MainThreadID, nil, nil))
	require.NoError(t, store.SetProjectDeleted(p.ID, nil))
	require.Len(t, list(""), 2)
	require.NoError(t, store.DeleteThreadCascade(session.ID))
	require.Len(t, list(""), 1)
	for range 2 {
		require.Equal(t, 200, reader.do("DELETE", path(p.MainThreadID, message.ID), nil, nil))
	}
	require.Empty(t, list(""))
}
