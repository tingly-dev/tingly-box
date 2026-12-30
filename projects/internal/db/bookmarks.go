package db

import (
	"time"

	"gorm.io/gorm"
)

// BookmarkSource is the current visible message with its navigation context.
// Never serialize these rows directly: the API projects text to excerpts.
type BookmarkSource struct {
	ID, ThreadID, ProjectID        string
	ProjectName, ThreadTitle, Path string
	Main, Folder                   bool
	Kind, Text                     string
	// Payload carries the event's attachments (a sent file or a person's upload).
	Payload string
	// CopyID is set on a thread-scoped read when this bookmark is a file a
	// thread sent and the read thread holds its copy (the coordinator's).
	CopyID    string
	CreatedAt time.Time
}

// Match the transcript reader: the thread and its non-deleted project must
// still exist. A gateway can further restrict the request to a chosen project.
func bookmarkThreads(tx *gorm.DB, projectID, threadID string) *gorm.DB {
	q := tx.Table("threads t").Joins("JOIN projects p ON p.id = t.project_id AND p.deleted_at IS NULL")
	if projectID != "" {
		q = q.Where("p.id = ?", projectID)
	}
	if threadID != "" {
		q = q.Where("t.id = ?", threadID)
	}
	return q
}

// RecordSideExchange stores both halves atomically without publishing a
// transcript event, updating the thread, or entering the agent queue.
func (s *Store) RecordSideExchange(question ThreadEvent, answer string, synthetic bool) (string, string, error) {
	if question.ThreadID == "" {
		return "", "", ErrNotFound
	}
	now := time.Now().UTC()
	question.ID, question.Kind = newID(), EvBtwUser
	question.RequestID = question.ID
	question.CreatedAt, question.UpdatedAt = now, now
	reply := ThreadEvent{ID: newID(), ThreadID: question.ThreadID, Kind: EvBtwAssistant, Content: answer, RequestID: question.ID, CreatedAt: now, UpdatedAt: now}
	if synthetic {
		reply.Payload = `{"synthetic":true}`
	}
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var n int64
		if err := bookmarkThreads(tx, "", question.ThreadID).Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return tx.Create([]ThreadEvent{question, reply}).Error
	})
	if err != nil {
		return "", "", err
	}
	return question.ID, reply.ID, nil
}

// bookmarkEvent is what can be saved: a top-level message with text, a
// person's message that carries only files, or a file a session sent itself
// (send_file). A coordinator's copy of a thread's file is saved on the
// thread's original (originalFile), so each file has one bookmark.
const bookmarkEvent = `e.parent = '' AND (
    ((e.kind IN ('assistant', 'report', 'btw_user', 'btw_assistant') OR
      (e.kind = 'user' AND COALESCE(e.source, '') IN ('', 'im'))) AND trim(e.content) <> '') OR
    (e.kind = 'user' AND COALESCE(e.source, '') IN ('', 'im') AND CASE WHEN json_valid(e.payload) THEN json_extract(e.payload, '$.attachments[0].path') END IS NOT NULL) OR
    (e.kind = 'file' AND COALESCE(e.source, '') = ''))`

// originalFile resolves a coordinator's copy of a thread's file (source
// thread, same payload) to the sending thread's event. Anything else comes
// back as it is.
func (s *Store) originalFile(threadID, id string) (string, string, error) {
	var o struct{ ID, ThreadID string }
	err := s.db.Raw(`SELECT o.id, o.thread_id FROM thread_events c
        JOIN thread_events o ON o.thread_id = c.source_ref AND o.kind = 'file' AND COALESCE(o.source, '') = '' AND o.payload = c.payload
        WHERE c.id = ? AND c.thread_id = ? AND c.kind = 'file' AND c.source = ?
        ORDER BY o.created_at DESC LIMIT 1`, id, threadID, SourceThread).Scan(&o).Error
	if err != nil || o.ID == "" {
		return threadID, id, err
	}
	return o.ThreadID, o.ID, nil
}

// Update only the star. A repeated PUT preserves the original save time;
// neither operation advances the transcript's updated_at cursor.
func (s *Store) SetMessageBookmark(projectID, threadID, id string, save bool) error {
	if threadID == "" || id == "" {
		return ErrNotFound
	}
	threadID, id, err := s.originalFile(threadID, id)
	if err != nil {
		return err
	}
	visible := bookmarkThreads(s.db, projectID, threadID).Select("t.id")
	var value any
	if save {
		value = gorm.Expr("COALESCE(starred_at, ?)", time.Now().UTC())
	}
	result := s.db.Table("thread_events AS e").Where("e.id = ? AND e.thread_id IN (?)", id, visible).Where(bookmarkEvent).UpdateColumn("starred_at", value)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) ListMessageBookmarks(projectID, threadID string) ([]BookmarkSource, error) {
	q := bookmarkThreads(s.db, projectID, threadID).
		Joins("JOIN thread_events e ON e.thread_id = t.id").
		Where("e.starred_at IS NOT NULL").Where(bookmarkEvent)
	var rows []BookmarkSource
	err := q.Select(`e.id, e.thread_id, e.starred_at AS created_at, t.project_id, t.title AS thread_title,
        p.name AS project_name, p.main_thread_id = t.id AS main, p.type = 'folder' AS folder,
        CASE WHEN p.type = 'folder' THEN p.path ELSE '' END AS path, e.kind,
        CASE WHEN ? AND e.kind IN ('btw_user','btw_assistant') THEN e.content ELSE substr(e.content,1,512) END AS text,
        CASE WHEN e.kind IN ('user','file') THEN e.payload ELSE '' END AS payload`, threadID != "").
		Order("e.starred_at DESC, e.id DESC").Scan(&rows).Error
	if err != nil || threadID == "" {
		return rows, err
	}
	// The thread's copies of files its threads sent: their bookmark is the
	// original's, so the copy shows as saved where it is read.
	var copies []BookmarkSource
	err = bookmarkThreads(s.db, projectID, "").
		Joins("JOIN thread_events e ON e.thread_id = t.id").
		Joins("JOIN thread_events c ON c.thread_id = ? AND c.kind = 'file' AND c.source = ? AND c.source_ref = e.thread_id AND c.payload = e.payload", threadID, SourceThread).
		Where("e.starred_at IS NOT NULL").Where(bookmarkEvent).Where("e.kind = 'file'").
		Select(`e.id, e.thread_id, e.starred_at AS created_at, t.project_id, t.title AS thread_title,
        p.name AS project_name, p.main_thread_id = t.id AS main, p.type = 'folder' AS folder, '' AS path, e.kind,
        substr(e.content,1,512) AS text, e.payload, MAX(c.id) AS copy_id`).
		Group("e.id").Order("e.starred_at DESC, e.id DESC").Scan(&copies).Error
	if err != nil {
		return nil, err
	}
	return append(rows, copies...), nil
}

// Import preview bookmarks once, retaining the legacy table as a backup.
// Reopening must never re-star a message that has since been unstarred.
func migrateBookmarks(tx *gorm.DB) error {
	const marker = "migrations.bookmarks_on_events"
	var n int64
	if err := tx.Model(&Setting{}).Where("key = ?", marker).Count(&n).Error; err != nil {
		return err
	}
	if n != 0 {
		return nil
	}
	if err := tx.Exec(`UPDATE thread_events AS e SET starred_at = b.created_at FROM message_bookmarks AS b
          WHERE b.side = '' AND e.id=b.id AND e.thread_id=b.thread_id`).Error; err != nil {
		return err
	}
	if err := tx.Exec(`INSERT INTO thread_events(id, thread_id, kind, content, parent, created_at, updated_at, starred_at)
          SELECT b.id, b.thread_id, CASE b.side WHEN 'question' THEN 'btw_user' ELSE 'btw_assistant' END,
          b.text, '', b.created_at, b.created_at, b.created_at FROM message_bookmarks b JOIN threads t ON t.id=b.thread_id
          WHERE b.side IN ('question','answer')`).Error; err != nil {
		return err
	}
	return tx.Exec("INSERT INTO settings (key,value,updated_at) VALUES (?, '1', ?)", marker, time.Now()).Error
}
