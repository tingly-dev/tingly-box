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

// A sent file and a person's file-only message can be saved; a coordinator's
// copy of a thread's file is saved as the thread's original, and the
// coordinator's thread-scoped read names the copy.
func TestFileBookmarks(t *testing.T) {
	s, err := Open(":memory:")
	require.NoError(t, err)
	defer s.Close()
	var p Project
	require.NoError(t, s.CreateProjectWithMain(&p, &Thread{}, ""))
	th := Thread{ProjectID: p.ID, Title: "charts"}
	require.NoError(t, s.CreateThread(&th))
	file := `{"attachments":[{"name":"p99.png","path":"uploads/aa-p99.png","type":"image/png","size":3}]}`
	sent := ThreadEvent{ThreadID: th.ID, Kind: EvFile, Payload: file}
	require.NoError(t, s.AddThreadEvent(&sent))
	copied := ThreadEvent{ThreadID: p.MainThreadID, Kind: EvFile, Payload: file, Source: SourceThread, SourceRef: th.ID}
	require.NoError(t, s.AddThreadEvent(&copied))
	upload := ThreadEvent{ThreadID: p.MainThreadID, Kind: EvUser, Payload: `{"attachments":[{"name":"a.pdf","path":"uploads/bb-a.pdf","type":"application/pdf","size":9}],"injected":true}`}
	require.NoError(t, s.AddThreadEvent(&upload))
	empty := ThreadEvent{ThreadID: p.MainThreadID, Kind: EvUser}
	require.NoError(t, s.AddThreadEvent(&empty))
	system := ThreadEvent{ThreadID: p.MainThreadID, Kind: EvUser, Source: SourceSystem, Payload: upload.Payload}
	require.NoError(t, s.AddThreadEvent(&system))

	require.NoError(t, s.SetMessageBookmark(p.ID, p.MainThreadID, copied.ID, true))
	require.NoError(t, s.SetMessageBookmark(p.ID, p.MainThreadID, upload.ID, true))
	require.ErrorIs(t, s.SetMessageBookmark(p.ID, p.MainThreadID, empty.ID, true), ErrNotFound)
	require.ErrorIs(t, s.SetMessageBookmark(p.ID, p.MainThreadID, system.ID, true), ErrNotFound)
	var c ThreadEvent
	require.NoError(t, s.db.First(&c, "id = ?", copied.ID).Error)
	require.Nil(t, c.StarredAt, "the copy is saved as its original")

	rows, err := s.ListMessageBookmarks(p.ID, "")
	require.NoError(t, err)
	require.Len(t, rows, 2)
	byID := map[string]BookmarkSource{}
	for _, r := range rows {
		byID[r.ID] = r
	}
	require.Equal(t, th.ID, byID[sent.ID].ThreadID)
	require.Equal(t, file, byID[sent.ID].Payload)
	require.Empty(t, byID[sent.ID].CopyID)
	require.Contains(t, byID[upload.ID].Payload, "a.pdf")

	main, err := s.ListMessageBookmarks(p.ID, p.MainThreadID)
	require.NoError(t, err)
	require.Len(t, main, 2)
	for _, r := range main {
		if r.ID == sent.ID {
			require.Equal(t, copied.ID, r.CopyID)
		}
	}
	own, err := s.ListMessageBookmarks(p.ID, th.ID)
	require.NoError(t, err)
	require.Len(t, own, 1)
	require.Empty(t, own[0].CopyID)

	// Removing from the copy removes the original's star.
	require.NoError(t, s.SetMessageBookmark(p.ID, p.MainThreadID, copied.ID, false))
	rows, err = s.ListMessageBookmarks(p.ID, "")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, upload.ID, rows[0].ID)
}

// Two copies of one original (never made today, but nothing forbids it) still
// list the saved file once.
func TestFileBookmarkTwoCopiesListOnce(t *testing.T) {
	s, err := Open(":memory:")
	require.NoError(t, err)
	defer s.Close()
	var p Project
	require.NoError(t, s.CreateProjectWithMain(&p, &Thread{}, ""))
	th := Thread{ProjectID: p.ID}
	require.NoError(t, s.CreateThread(&th))
	file := `{"attachments":[{"name":"a.md","path":"uploads/aa-a.md","type":"text/markdown","size":1}]}`
	orig := ThreadEvent{ThreadID: th.ID, Kind: EvFile, Payload: file}
	require.NoError(t, s.AddThreadEvent(&orig))
	for range 2 {
		c := ThreadEvent{ThreadID: p.MainThreadID, Kind: EvFile, Payload: file, Source: SourceThread, SourceRef: th.ID}
		require.NoError(t, s.AddThreadEvent(&c))
	}
	require.NoError(t, s.SetMessageBookmark(p.ID, th.ID, orig.ID, true))
	rows, err := s.ListMessageBookmarks(p.ID, p.MainThreadID)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.NotEmpty(t, rows[0].CopyID)
}
