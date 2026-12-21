package db

import (
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
)

// ---- IM channel bindings ----

// bindingSelect reads bindings with the project of their thread.
const bindingProject = "COALESCE(NULLIF(channel_bindings.target_project_id, ''), CASE WHEN COALESCE(channel_bindings.folder, '') <> '' THEN folder_projects.id ELSE threads.project_id END, '')"
const bindingSelect = "channel_bindings.*, " + bindingProject + " AS project_id, COALESCE(threads.title, '') AS focus_title, COALESCE(threads.seq, 0) AS focus_seq, COALESCE(threads.agent, '') AS focus_agent, COALESCE(target_threads.title, '') AS target_title, COALESCE(target_threads.seq, 0) AS target_seq"

// bindingFolderGroup is the live group a chat waiting in a folder starts in:
// the group it was bound to (target_project_id) while it is live and at that
// folder, else the folder's oldest live group, what the path alone names
// (FindFolder). One row per binding even when the folder has several groups.
const bindingFolderGroup = "SELECT fp.id FROM projects AS fp WHERE fp.type = 'folder' AND fp.path = channel_bindings.folder AND fp.archived_at IS NULL AND fp.deleted_at IS NULL " +
	"ORDER BY CASE WHEN fp.id = channel_bindings.target_project_id THEN 0 ELSE 1 END, fp.created_at, fp.rowid LIMIT 1"

func (s *Store) bindings() *gorm.DB {
	return s.db.Table("channel_bindings").Select(bindingSelect).
		Joins("LEFT JOIN threads ON threads.id = channel_bindings.thread_id").
		Joins("LEFT JOIN threads AS target_threads ON target_threads.id = channel_bindings.target_thread_id").
		Joins("LEFT JOIN projects AS folder_projects ON folder_projects.id = (" + bindingFolderGroup + ")")
}

// BindingFilter narrows ListChannelBindings; both empty lists all.
type BindingFilter struct {
	// ProjectID lists the chats bound to any thread of the project.
	ProjectID string
	// ThreadID lists the chats bound to exactly this thread.
	ThreadID string
}

// ListChannelBindings returns bindings, including chats waiting to start in a folder.
func (s *Store) ListChannelBindings(f BindingFilter) ([]ChannelBinding, error) {
	out := []ChannelBinding{}
	q := s.bindings().Where("channel_bindings.thread_id <> '' OR folder_projects.id IS NOT NULL").
		Order("channel_bindings.created_at DESC, channel_bindings.rowid DESC")
	if f.ProjectID != "" {
		q = q.Where(bindingProject+" = ?", f.ProjectID)
	}
	if f.ThreadID != "" {
		q = q.Where("channel_bindings.thread_id = ? AND COALESCE(channel_bindings.folder, '') = ''", f.ThreadID)
	}
	err := q.Scan(&out).Error
	return out, err
}

// ListChannelBindingsOf returns the bindings of any of the given threads.
func (s *Store) ListChannelBindingsOf(threadIDs []string) ([]ChannelBinding, error) {
	out := []ChannelBinding{}
	if len(threadIDs) == 0 {
		return out, nil
	}
	err := s.bindings().Where("channel_bindings.thread_id IN ? AND COALESCE(channel_bindings.folder, '') = ''", threadIDs).
		Order("channel_bindings.created_at, channel_bindings.rowid").Scan(&out).Error
	return out, err
}

// GetChannelBinding loads the binding of an IM chat.
func (s *Store) GetChannelBinding(platform, chatID string) (*ChannelBinding, error) {
	var b ChannelBinding
	res := s.bindings().Where("channel_bindings.platform = ? AND channel_bindings.chat_id = ?", platform, chatID).Limit(1).Scan(&b)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, ErrNotFound
	}
	return &b, nil
}

// UpsertChannelBinding binds b.Platform/b.ChatID to the thread b.ThreadID. A
// chat that is already bound moves to the new thread (its id and created_at
// stay, and a known title is kept when b has none). b is filled in with the
// stored row.
func (s *Store) UpsertChannelBinding(b *ChannelBinding) error {
	b.Platform = strings.TrimSpace(b.Platform)
	b.ChatID = strings.TrimSpace(b.ChatID)
	now := time.Now()
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var cur ChannelBinding
		err := tx.First(&cur, "platform = ? AND chat_id = ?", b.Platform, b.ChatID).Error
		switch {
		case errors.Is(err, gorm.ErrRecordNotFound):
			b.ID, b.CreatedAt, b.UpdatedAt = newID(), now, now
			return tx.Create(b).Error
		case err != nil:
			return err
		}
		cur.ThreadID, cur.NewThread, cur.Folder = b.ThreadID, b.NewThread, b.Folder
		cur.TargetProjectID, cur.TargetThreadID = b.TargetProjectID, b.TargetThreadID
		if b.BotUUID != "" {
			cur.BotUUID = b.BotUUID
		}
		if t := strings.TrimSpace(b.ChatTitle); t != "" {
			cur.ChatTitle = t
		}
		cur.UpdatedAt = now
		if err := tx.Save(&cur).Error; err != nil {
			return err
		}
		*b = cur
		return nil
	})
	if err != nil {
		return err
	}
	s.bindingsChanged()
	if t, err := s.GetThread(b.ThreadID); err == nil {
		b.ProjectID = t.ProjectID
	}
	return nil
}

// DeleteChannelBinding unbinds a chat.
func (s *Store) DeleteChannelBinding(id string) error {
	res := s.db.Where("id = ?", id).Delete(&ChannelBinding{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	s.bindingsChanged()
	return nil
}

// DeleteProjectChannelBindings unbinds every chat bound to a thread of the
// project and returns the bindings it removed, so the caller can tell those
// chats.
func (s *Store) DeleteProjectChannelBindings(projectID string) ([]ChannelBinding, error) {
	removed := []ChannelBinding{}
	err := s.db.Transaction(func(tx *gorm.DB) error {
		// A chat waiting in the folder with no group of its own (from before
		// bindings named one) goes with the folder only while no other live
		// group of that folder is left to take it.
		paths := tx.Model(&Project{}).Select("path").Where("id = ? AND type = ?", projectID, ProjectFolder).
			Where("NOT EXISTS (SELECT 1 FROM projects AS other WHERE other.type = 'folder' AND other.path = projects.path AND other.id <> projects.id AND other.archived_at IS NULL AND other.deleted_at IS NULL)")
		q := tx.Where("target_project_id = ? OR (COALESCE(target_project_id, '') = '' AND ((COALESCE(folder, '') = '' AND thread_id IN (?)) OR folder IN (?)))", projectID, tx.Model(&Thread{}).Select("id").Where("project_id = ?", projectID), paths)
		if err := q.Find(&removed).Error; err != nil {
			return err
		}
		if len(removed) == 0 {
			return nil
		}
		ids := make([]string, len(removed))
		for i, b := range removed {
			ids[i] = b.ID
		}
		return tx.Where("id IN ?", ids).Delete(&ChannelBinding{}).Error
	})
	if err != nil {
		return nil, err
	}
	if len(removed) > 0 {
		s.bindingsChanged()
	}
	return removed, nil
}

// SetChannelBindingFolder makes a chat's next message start a new thread in
// folder (see ChannelBinding.Folder); a chat with no binding gets one that
// has only the folder.
func (s *Store) SetChannelBindingFolder(platform, chatID, title, folder, profile string, botUUID ...string) error {
	return s.SetChannelBindingFolderGroup(platform, chatID, title, folder, "", profile, botUUID...)
}

// SetChannelBindingFolderGroup is SetChannelBindingFolder for one group of the
// folder (groupID, a folder project at folder); an empty groupID is the group
// the path alone names, the folder's oldest live one.
func (s *Store) SetChannelBindingFolderGroup(platform, chatID, title, folder, groupID, profile string, botUUID ...string) error {
	var chosenBot string
	if len(botUUID) > 0 {
		chosenBot = strings.TrimSpace(botUUID[0])
	}
	err := s.db.Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		var project Project
		q := tx.Where("type = ? AND path = ? AND archived_at IS NULL AND deleted_at IS NULL", ProjectFolder, folder)
		if groupID != "" {
			q = q.Where("id = ?", groupID)
		}
		if err := q.Order("created_at, rowid").First(&project).Error; err != nil {
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			if groupID != "" {
				return ErrNotFound
			}
		}
		var cur ChannelBinding
		err := tx.First(&cur, "platform = ? AND chat_id = ?", platform, chatID).Error
		switch {
		case errors.Is(err, gorm.ErrRecordNotFound):
			return tx.Create(&ChannelBinding{ID: newID(), Platform: platform, ChatID: chatID,
				ChatTitle: strings.TrimSpace(title), Folder: folder, Profile: profile, BotUUID: chosenBot, TargetProjectID: project.ID, CreatedAt: now, UpdatedAt: now}).Error
		case err != nil:
			return err
		}
		updates := map[string]any{"folder": folder, "profile": profile, "new_thread": false, "target_project_id": project.ID, "target_thread_id": "", "updated_at": now}
		if chosenBot != "" {
			updates["bot_uuid"] = chosenBot
		}
		if name := strings.TrimSpace(title); name != "" {
			updates["chat_title"] = name
		}
		return tx.Model(&cur).Updates(updates).Error
	})
	if err == nil {
		s.bindingsChanged()
	}
	return err
}

// SetChannelBindingNewThread sets whether a chat's next message starts a new
// thread (see ChannelBinding.NewThread).
func (s *Store) SetChannelBindingNewThread(id string, on bool) error {
	err := s.db.Model(&ChannelBinding{}).Where("id = ?", id).
		Updates(map[string]any{"new_thread": on, "updated_at": time.Now()}).Error
	if err == nil {
		s.bindingsChanged()
	}
	return err
}

// SetChannelBindingVerbose sets whether a chat hears each step of its
// thread's turns (see ChannelBinding.Verbose).
func (s *Store) SetChannelBindingVerbose(id string, on bool) error {
	err := s.db.Model(&ChannelBinding{}).Where("id = ?", id).
		Updates(map[string]any{"verbose": on, "updated_at": time.Now()}).Error
	if err == nil {
		s.bindingsChanged()
	}
	return err
}

// MoveChannelBindings moves every chat bound to one thread to another, and
// reports how many moved.
func (s *Store) MoveChannelBindings(fromThreadID, toThreadID string) (int64, error) {
	res := s.db.Model(&ChannelBinding{}).Where("thread_id = ?", fromThreadID).
		Updates(map[string]any{"thread_id": toThreadID, "new_thread": false, "updated_at": time.Now()})
	if res.RowsAffected > 0 {
		s.bindingsChanged()
	}
	return res.RowsAffected, res.Error
}
