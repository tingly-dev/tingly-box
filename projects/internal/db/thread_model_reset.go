package db

import (
	"errors"
	"gorm.io/gorm"
)

// SaveWorkerLaunch pins an explicit choice independently of turn settlement.
func (s *Store) SaveWorkerLaunch(t *Thread) error {
	return s.db.Model(&Thread{}).Where("id = ? AND project_id = ? AND agent = ?", t.ID, t.ProjectID, AgentClaudeCode).UpdateColumns(map[string]any{"profile_override": t.ProfileOverride, "model_override": t.ModelOverride}).Error
}

type ThreadModelReset struct {
	Affected int64  `json:"affected"`
	Profile  string `json:"profile"`
	Model    string `json:"model"`
}

var ErrResetChanged = errors.New("thread model reset preview changed")

// ResetThreadModels previews without writing when confirm is nil. Check both
// saved defaults and the count in the same transaction as the single UPDATE.
func (s *Store) ResetThreadModels(id string, confirm *ThreadModelReset) (ThreadModelReset, error) {
	var result ThreadModelReset
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var p Project
		if err := tx.First(&p, "id = ? AND type = ? AND deleted_at IS NULL AND archived_at IS NULL", id, ProjectProject).Error; err != nil {
			return notFound(err)
		}
		result.Profile, result.Model = p.ThreadProfile, p.ThreadModel
		workers := tx.Model(&Thread{}).Where("project_id = ? AND agent = ? AND id <> ?", id, AgentClaudeCode, p.MainThreadID).Where("profile_override IS NOT NULL OR COALESCE(model_override, '') <> ''")
		if err := workers.Session(&gorm.Session{}).Count(&result.Affected).Error; err != nil {
			return err
		}
		if confirm == nil {
			return nil
		}
		if result != *confirm {
			return ErrResetChanged
		}
		return workers.UpdateColumns(map[string]any{"profile_override": nil, "model_override": ""}).Error
	})
	return result, err
}
