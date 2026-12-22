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
	CreatedAt                      time.Time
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

const bookmarkEvent = `e.parent = '' AND (e.kind IN ('assistant', 'report', 'btw_user', 'btw_assistant') OR
    (e.kind = 'user' AND COALESCE(e.source, '') IN ('', 'im'))) AND trim(e.content) <> ''`

// Update only the star. A repeated PUT preserves the original save time;
// neither operation advances the transcript's updated_at cursor.
func (s *Store) SetMessageBookmark(projectID, threadID, id string, save bool) error {
	if threadID == "" || id == "" {
		return ErrNotFound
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
        CASE WHEN ? AND e.kind IN ('btw_user','btw_assistant') THEN e.content ELSE substr(e.content,1,512) END AS text`, threadID != "").
		Order("e.starred_at DESC, e.id DESC").Scan(&rows).Error
	return rows, err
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
