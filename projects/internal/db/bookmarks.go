package db

import (
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// MessageBookmark is a workspace reference, not a transcript snapshot. Only
// an explicitly saved side question or answer has Side and Text: there is no
// event to refer to for /btw. ID is the event id or the issued side id.
type MessageBookmark struct {
	ThreadID  string `gorm:"primaryKey;size:36"`
	ID        string `gorm:"primaryKey;size:36"`
	Side      string
	Text      string
	CreatedAt time.Time `gorm:"index"`
}

// BookmarkSource is the current visible message with its navigation context.
// Never serialize these rows directly: the API projects text to excerpts.
type BookmarkSource struct {
	ID, ThreadID, ProjectID        string
	ProjectName, ThreadTitle, Path string
	Main, Folder                   bool
	Kind, Side, Text               string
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

// Only top-level human messages and replies. A file's caption, an injected
// system message, a tool and a subagent step are not conversation text.
const bookmarkEvent = `e.parent = '' AND (e.kind IN ('assistant', 'report') OR
	(e.kind = 'user' AND COALESCE(e.source, '') IN ('', 'im'))) AND trim(e.content) <> ''`

// SetMessageBookmark rechecks scope in the transaction to serialize against
// deletion and project moves. Retries never change a bookmark's position.
func (s *Store) SetMessageBookmark(projectID string, b MessageBookmark, save bool) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		q := bookmarkThreads(tx, projectID, b.ThreadID)
		if save && b.Side == "" {
			q = q.Joins("JOIN thread_events e ON e.thread_id = t.id AND e.id = ?", b.ID).Where(bookmarkEvent)
		}
		var n int64
		if err := q.Count(&n).Error; err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		if !save {
			return tx.Where("thread_id = ? AND id = ?", b.ThreadID, b.ID).Delete(&MessageBookmark{}).Error
		}
		return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&b).Error
	})
}

// ListMessageBookmarks resolves titles, access and content together. A removed
// or reclassified event must not leave an excerpt behind. Avoid loading whole
// messages for an index of excerpts, even when the source is a long reply.
func (s *Store) ListMessageBookmarks(projectID, threadID string) ([]BookmarkSource, error) {
	q := bookmarkThreads(s.db, projectID, threadID).
		Joins("JOIN message_bookmarks b ON b.thread_id = t.id").
		Joins("LEFT JOIN thread_events e ON b.side = '' AND e.id = b.id AND e.thread_id = t.id").
		Where("b.side <> '' OR (" + bookmarkEvent + ")")
	text := "substr(b.text, 1, 512)"
	if threadID != "" {
		text = "b.text"
	}
	var rows []BookmarkSource
	err := q.Select(`b.id, b.thread_id, b.side, b.created_at, t.project_id, t.title AS thread_title,
		p.name AS project_name, p.main_thread_id = t.id AS main, p.type = 'folder' AS folder,
		CASE WHEN p.type = 'folder' THEN p.path ELSE '' END AS path, e.kind,
		CASE WHEN b.side = '' THEN substr(e.content, 1, 512) ELSE ` + text + ` END AS text`).
		Order("b.created_at DESC, b.id DESC").Scan(&rows).Error
	return rows, err
}
