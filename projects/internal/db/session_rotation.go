package db

import (
	"encoding/json"
	"errors"

	"gorm.io/gorm"
)

// RotateThreadSession changes only session-specific state and records a durable
// boundary. The old transcript and the thread's accumulated usage remain.
func (s *Store) RotateThreadSession(threadID, expectedID, newID string, event *ThreadEvent) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		var thread Thread
		if err := tx.Select("agent", "status", "commits_ahead", "merged_at").First(&thread, "id = ?", threadID).Error; err != nil {
			return notFound(err)
		}
		updates := map[string]any{
			"session_id": newID, "turns": 0, "context_tokens": 0, "context_window": 0,
			"last_turn_ms": 0, "last_turn_at": nil, "reported_model": "",
		}
		if thread.Status == ThreadWaiting || thread.Status == ThreadFailed {
			updates["status"], updates["wait_reason"] = RestingStatus(&thread), ""
		}
		res := tx.Model(&Thread{}).Where("id = ? AND COALESCE(session_id, '') = ?", threadID, expectedID).UpdateColumns(updates)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return errors.New("session changed while starting a new session")
		}
		payload, err := json.Marshal(map[string]string{"name": "clear", "state": "ok", "previous_session_id": expectedID, "session_id": newID})
		if err != nil {
			return err
		}
		event.ThreadID, event.Kind, event.Content, event.Payload = threadID, EvCommand, "clear", string(payload)
		return (&Store{db: tx}).AddThreadEvent(event)
	})
}

// HasCoordinatorSessionBoundary distinguishes an explicit fresh session from
// the first session created while migrating an existing conversation.
func (s *Store) HasCoordinatorSessionBoundary(threadID, sessionID string) (bool, error) {
	var count int64
	// Retain recognition of boundaries written by the earlier /new version.
	err := s.db.Model(&ThreadEvent{}).Where("thread_id = ? AND kind = ? AND content IN ? AND json_extract(payload, '$.session_id') = ?", threadID, EvCommand, []string{"clear", "new"}, sessionID).Count(&count).Error
	return count != 0, err
}

// ThreadSessionIDs returns every Claude Code session id a thread is known to
// have had: its current one and those its events recorded (a /clear or /new
// keeps the previous id in its payload). Oldest knowledge first, no
// duplicates, no empty ids. The project cleanup report names their
// transcript files by it.
func (s *Store) ThreadSessionIDs(threadID string) ([]string, error) {
	out := []string{}
	seen := map[string]bool{}
	add := func(id string) {
		if id != "" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	var rows []struct{ Prev, Cur string }
	if err := s.db.Model(&ThreadEvent{}).
		Select("COALESCE(json_extract(payload, '$.previous_session_id'), '') AS prev, COALESCE(json_extract(payload, '$.session_id'), '') AS cur").
		Where("thread_id = ? AND payload LIKE ? AND json_valid(payload)", threadID, "%session_id%").
		Order("created_at, rowid").Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, r := range rows {
		add(r.Prev)
		add(r.Cur)
	}
	var cur []string
	if err := s.db.Model(&Thread{}).Where("id = ?", threadID).Pluck("COALESCE(session_id, '')", &cur).Error; err != nil {
		return nil, err
	}
	for _, id := range cur {
		add(id)
	}
	return out, nil
}
