package project

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// SetSessionPinned is a retention choice shared by every browser. It uses
// the same lock as deletion and never changes UpdatedAt.
func (m *Threads) SetSessionPinned(id string, pinned bool) (*db.Thread, error) {
	lock := m.lifecycleLock(id)
	lock.Lock()
	defer lock.Unlock()
	t, err := m.store.GetThread(id)
	if err != nil {
		return nil, err
	}
	if !m.isFolder(t.ProjectID) {
		return nil, ErrNotFolderProject
	}
	row := m.rowLock(id)
	row.Lock()
	defer row.Unlock()
	if err := m.store.SetThreadPinned(id, pinned); err != nil {
		return nil, err
	}
	t, err = m.store.GetThread(id)
	if err == nil {
		m.publish(t)
	}
	return t, err
}

func (m *Threads) sessionDeleteBlockers(t *db.Thread) []string {
	var blockers []string
	if t.Pinned {
		blockers = append(blockers, "unpin the session before deleting it")
	}
	if m.Running(t.ID) || t.Queued || t.Status == db.ThreadWorking || t.Status == db.ThreadWaiting || m.RunningTasks(t.ID) > 0 {
		blockers = append(blockers, "the session has active or queued work; stop it and clear its queue first")
	}
	if n, err := m.store.PendingWorkerInputs(t.ID); err != nil || n > 0 {
		blockers = append(blockers, "the session has pending inputs or its queue could not be checked; clear it first")
	}
	// Folder sessions use the user's original cwd. Never inspect it for
	// cleanup, remove it, or delete a branch on its behalf.
	if t.RepoPath != "" || t.Branch != "" || t.WorktreeFreedAt != nil {
		blockers = append(blockers, "this session has managed-worktree metadata; clean up its worktree separately")
	}
	return blockers
}

// removeOwned removes only paths beneath the configured TB data root. OpenRoot
// prevents a symlink swap from redirecting cleanup outside that root.
func (m *Threads) removeOwned(paths ...string) error {
	root, err := os.OpenRoot(m.layout.Root)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()
	for _, path := range paths {
		rel, err := filepath.Rel(m.layout.Root, path)
		if err != nil || !filepath.IsLocal(rel) || rel == "." {
			return fmt.Errorf("refusing cleanup outside owned data: %s", path)
		}
		// An intermediate symlink may point at another resource inside the
		// root. Refuse it too; a final symlink is safely unlinked, not followed.
		parent := filepath.Dir(rel)
		for parent != "." {
			info, err := root.Lstat(parent)
			if err != nil && !os.IsNotExist(err) {
				return err
			}
			if err == nil && info.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("refusing cleanup through a symlink: %s", parent)
			}
			parent = filepath.Dir(parent)
		}
		if err := root.RemoveAll(rel); err != nil {
			return fmt.Errorf("removing owned data %s: %w", rel, err)
		}
	}
	return nil
}

func cleanupID(id string) bool {
	return id != "" && id != "." && id != ".." && !strings.HasPrefix(id, "_") &&
		filepath.Base(id) == id && !strings.ContainsAny(id, `/\`)
}

// ownedContains also recognizes path aliases (notably /var -> /private/var
// on macOS). A saved user directory must not become disposable through an alias.
func ownedContains(owned, user string) bool {
	if user == "" {
		return false
	}
	if resolved, err := filepath.EvalSymlinks(owned); err == nil {
		owned = resolved
	}
	if resolved, err := filepath.EvalSymlinks(user); err == nil {
		user = resolved
	}
	rel, err := filepath.Rel(owned, user)
	return err == nil && (rel == "." || filepath.IsLocal(rel))
}

func (m *Threads) checkUserDirectories(owned ...string) error {
	for _, archived := range []bool{false, true} {
		projects, err := m.store.ListProjects("", archived)
		if err != nil {
			return err
		}
		for _, p := range projects {
			paths := []string{p.Path}
			for _, repo := range p.Repos {
				paths = append(paths, repo.Path)
			}
			for _, path := range paths {
				for _, target := range owned {
					if ownedContains(target, path) {
						return &BlockedArchive{Blockers: []string{"the data directory contains a user directory; remove it manually"}}
					}
				}
			}
		}
	}
	return nil
}

// deleteFolderSessionLocked keeps the row until cleanup succeeds, so a failed
// filesystem operation can be retried. The caller holds the lifecycle lock.
func (m *Threads) deleteFolderSessionLocked(t *db.Thread) error {
	if !cleanupID(t.ID) || !cleanupID(t.ProjectID) {
		return fmt.Errorf("invalid cleanup resource id")
	}
	paths := []string{m.layout.TmpDir(t.ProjectID, t.ID),
		m.layout.SettingsFile(t.ProjectID, t.ID), m.layout.SessionSettingsFile(t.ID)}
	for _, path := range paths {
		if ownedContains(path, t.Cwd) {
			return fmt.Errorf("owned data contains the session's original directory; remove it manually")
		}
	}
	if err := m.checkUserDirectories(paths...); err != nil {
		return err
	}
	m.endProcess(t.ID)
	m.revokeTools(t.ID)
	if err := m.removeOwned(paths...); err != nil {
		return err
	}
	return m.store.DeleteThreadCascade(t.ID)
}

// DeleteSession deletes an inactive folder session without requiring an
// archive first. Unlike worker deletion it never deletes Git branches.
func (m *Threads) DeleteSession(id string) error {
	lock := m.lifecycleLock(id)
	lock.Lock()
	defer lock.Unlock()
	t, err := m.store.GetThread(id)
	if err != nil {
		return err
	}
	if !m.isFolder(t.ProjectID) {
		return ErrNotFolderProject
	}
	if blockers := m.sessionDeleteBlockers(t); len(blockers) > 0 {
		return &BlockedArchive{Blockers: blockers}
	}
	if err := m.deleteFolderSessionLocked(t); err != nil {
		return err
	}
	m.hub.Publish(Event{Type: EventProject, ProjectID: t.ProjectID,
		Data: map[string]any{"id": t.ProjectID, "resources_changed": true}})
	return nil
}

// DeleteFolder permanently removes a folder entry and its TB-owned data, not
// p.Path. The HTTP handler serializes this with folder metadata edits.
func (m *Threads) DeleteFolder(id string, sessionIDs []string) error {
	lock := m.lifecycleLock("folder:" + id)
	lock.Lock()
	defer lock.Unlock()
	p, err := m.store.GetProject(id)
	if err != nil {
		return err
	}
	if p.Type != db.ProjectFolder {
		return ErrNotFolderProject
	}
	if p.Starred {
		return &BlockedArchive{Blockers: []string{"unpin the workdir before deleting it"}}
	}
	if !cleanupID(id) {
		return fmt.Errorf("invalid cleanup resource id")
	}
	list, err := m.store.ListThreads(id)
	if err != nil {
		return err
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	expected := append([]string{}, sessionIDs...)
	sort.Strings(expected)
	actual := make([]string, 0, len(list))
	for _, t := range list {
		actual = append(actual, t.ID)
	}
	if !slices.Equal(actual, expected) {
		return &BlockedArchive{Blockers: []string{"the workdir's sessions changed; reload and confirm deletion again"}}
	}
	for _, t := range list {
		l := m.lifecycleLock(t.ID)
		l.Lock()
		defer l.Unlock()
	}
	// Re-read every session after locking, before removing anything.
	for i := range list {
		t, err := m.store.GetThread(list[i].ID)
		if err != nil {
			// A separate session deletion may have won the lock.
			if errors.Is(err, db.ErrNotFound) {
				continue
			}
			return err
		}
		list[i] = *t
		if blockers := m.sessionDeleteBlockers(t); len(blockers) > 0 {
			return &BlockedArchive{Blockers: append([]string{"session " + t.Title}, blockers...)}
		}
	}
	// Even a misconfigured data root must not make a user's folder eligible
	// for recursive cleanup. Check every saved directory, including archives.
	if err := m.checkUserDirectories(m.layout.Dir(id)); err != nil {
		return err
	}
	for _, t := range list {
		if err := m.deleteFolderSessionLocked(&t); err != nil {
			return err
		}
	}
	if err := m.removeOwned(m.layout.Dir(id)); err != nil {
		return err
	}
	if err := m.store.DeleteProjectCascade(id); err != nil {
		return err
	}
	m.hub.Publish(Event{Type: EventProject, ProjectID: id, Data: map[string]any{"id": id, "deleted": true}})
	return nil
}
