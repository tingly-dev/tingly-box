package db

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestSideEventsOutsideTranscript(t *testing.T) {
	s, err := Open(":memory:")
	require.NoError(t, err)
	defer s.Close()
	var p Project
	require.NoError(t, s.CreateProjectWithMain(&p, &Thread{}, ""))
	tid := p.MainThreadID
	side := ThreadEvent{ThreadID: tid, Kind: "btw_user", Content: "private", RequestID: "pair"}
	require.NoError(t, s.AddThreadEvent(&side))
	msg := ThreadEvent{ThreadID: tid, Kind: EvAssistant, Content: "public"}
	require.NoError(t, s.AddThreadEvent(&msg))
	for _, page := range []EventPage{{}, {Limit: 1}, {Since: time.Unix(1, 0)}, {From: msg.ID}, {Call: "pair"}} {
		rows, more, err := s.PageThreadEvents(tid, page)
		require.NoError(t, err)
		require.False(t, more)
		for _, r := range rows {
			require.Equal(t, msg.ID, r.ID)
		}
	}
	for _, page := range []EventPage{{From: side.ID}, {Before: side.ID}} {
		_, _, err := s.PageThreadEvents(tid, page)
		require.ErrorIs(t, err, ErrNotFound)
	}
	rows, err := s.ListThreadEvents(tid)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	_, err = s.FindThreadEvent(tid, side.ID)
	require.ErrorIs(t, err, ErrNotFound)
	_, err = s.GetThreadEvent(side.ID)
	require.ErrorIs(t, err, ErrNotFound)
}

func TestBookmarkMetadataMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.db")
	s, err := Open(path)
	require.NoError(t, err)
	require.False(t, s.db.Migrator().HasTable("message_bookmarks"))
	var p Project
	require.NoError(t, s.CreateProjectWithMain(&p, &Thread{}, ""))
	e := ThreadEvent{ThreadID: p.MainThreadID, Kind: EvAssistant, Content: "reply"}
	require.NoError(t, s.AddThreadEvent(&e))
	require.NoError(t, s.db.Exec("CREATE TABLE message_bookmarks(thread_id text,id text,side text,text text,created_at datetime)").Error)
	at := time.Now().UTC().Truncate(time.Second)
	require.NoError(t, s.db.Exec("INSERT INTO message_bookmarks VALUES(?,?, '', '', ?), (?, 'old-side', 'answer', 'old answer', ?)", e.ThreadID, e.ID, at, e.ThreadID, at).Error)
	require.NoError(t, s.Close())
	s, err = Open(path)
	require.NoError(t, err)
	require.True(t, s.db.Migrator().HasTable("message_bookmarks"))
	rows, err := s.ListMessageBookmarks(p.ID, e.ThreadID)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	for _, r := range rows {
		require.True(t, r.CreatedAt.Equal(at))
		if r.ID == "old-side" {
			require.Equal(t, "old answer", r.Text)
		}
	}
	events, err := s.ListThreadEvents(e.ThreadID)
	require.NoError(t, err)
	require.Len(t, events, 1)
	require.NoError(t, s.SetMessageBookmark(p.ID, e.ThreadID, e.ID, false))
	require.NoError(t, s.Close())
	s, err = Open(path)
	require.NoError(t, err)
	defer s.Close()
	rows, err = s.ListMessageBookmarks(p.ID, e.ThreadID)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, "old-side", rows[0].ID)
}

func TestSidePairPersistenceAndStarMetadata(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pair.db")
	s, err := Open(path)
	require.NoError(t, err)
	var p Project
	require.NoError(t, s.CreateProjectWithMain(&p, &Thread{}, ""))
	tid := p.MainThreadID
	q, a, err := s.RecordSideExchange(ThreadEvent{ThreadID: tid, Content: "q"}, "a", false)
	require.NoError(t, err)
	require.NoError(t, s.Close())
	s, err = Open(path)
	require.NoError(t, err)
	defer s.Close()
	var pair []ThreadEvent
	require.NoError(t, s.db.Where("request_id = ?", q).Order("rowid").Find(&pair).Error)
	require.Len(t, pair, 2)
	require.Equal(t, EvBtwUser, pair[0].Kind)
	require.Equal(t, EvBtwAssistant, pair[1].Kind)
	require.Equal(t, a, pair[1].ID)
	require.Nil(t, pair[0].StarredAt)
	require.Nil(t, pair[1].StarredAt)
	require.NoError(t, s.SetMessageBookmark(p.ID, tid, a, true))
	var saved ThreadEvent
	require.NoError(t, s.db.First(&saved, "id = ?", a).Error)
	require.NotNil(t, saved.StarredAt)
	require.True(t, saved.UpdatedAt.Equal(pair[1].UpdatedAt))
	require.NoError(t, s.SetMessageBookmark(p.ID, tid, a, false))
	var unstarred ThreadEvent
	require.NoError(t, s.db.First(&unstarred, "id = ?", a).Error)
	require.Nil(t, unstarred.StarredAt)
	require.Equal(t, "a", unstarred.Content)
	require.NoError(t, s.DeleteThreadCascade(tid))
	_, _, err = s.RecordSideExchange(ThreadEvent{ThreadID: tid, Content: "q"}, "a", false)
	require.ErrorIs(t, err, ErrNotFound)
	var n int64
	require.NoError(t, s.db.Model(&ThreadEvent{}).Where("thread_id = ?", tid).Count(&n).Error)
	require.Zero(t, n)
}
