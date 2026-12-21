package db

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Two groups on one folder are two projects: their own name, threads and
// chats, and the path alone still names the first one.
func TestFolderGroupsShareAPath(t *testing.T) {
	s := newStore(t)
	dir := t.TempDir()
	a, err := s.OpenFolder(dir, "")
	require.NoError(t, err)
	b, err := s.NewFolderGroup(dir+"/", "")
	require.NoError(t, err)
	require.NotEqual(t, a.ID, b.ID)
	assert.Equal(t, a.Path, b.Path, "both groups keep the folder's canonical path")
	assert.Equal(t, FolderName(a.Path), a.Name)
	assert.Equal(t, FolderName(a.Path)+" (2)", b.Name, "the second group is suggested <folder> (2)")
	c, err := s.NewFolderGroup(dir, "review")
	require.NoError(t, err)
	assert.Equal(t, "review", c.Name)
	name, err := s.SuggestFolderGroupName(dir)
	require.NoError(t, err)
	assert.Equal(t, FolderName(a.Path)+" (3)", name)

	groups, err := s.FolderGroups(dir)
	require.NoError(t, err)
	require.Len(t, groups, 3)
	assert.Equal(t, a.ID, groups[0].ID)

	// Sessions belong to their group.
	ta := &Thread{ProjectID: a.ID, Cwd: dir, Title: "in a"}
	require.NoError(t, s.CreateThread(ta))
	tb := &Thread{ProjectID: b.ID, Cwd: dir, Title: "in b"}
	require.NoError(t, s.CreateThread(tb))
	la, err := s.ListThreads(a.ID)
	require.NoError(t, err)
	lb, err := s.ListThreads(b.ID)
	require.NoError(t, err)
	require.Len(t, la, 1)
	require.Len(t, lb, 1)
	assert.Equal(t, ta.ID, la[0].ID)
	assert.Equal(t, tb.ID, lb[0].ID)
	assert.Equal(t, 1, la[0].Seq)
	assert.Equal(t, 1, lb[0].Seq, "each group numbers its own sessions")

	// The path alone names the oldest live group; opening it never adds one.
	found, err := s.FindFolder(dir)
	require.NoError(t, err)
	assert.Equal(t, a.ID, found.ID)
	opened, err := s.OpenFolder(dir, "")
	require.NoError(t, err)
	assert.Equal(t, a.ID, opened.ID)

	// Archive the first: the path now names the next live group, and the
	// archived one comes last.
	now := time.Now()
	a.ArchivedAt = &now
	require.NoError(t, s.SaveProject(a))
	found, err = s.FindFolder(dir)
	require.NoError(t, err)
	assert.Equal(t, b.ID, found.ID)
	groups, err = s.FolderGroups(dir)
	require.NoError(t, err)
	assert.Equal(t, []string{b.ID, c.ID, a.ID}, []string{groups[0].ID, groups[1].ID, groups[2].ID})
	// Its name is free again for a suggestion.
	name, err = s.SuggestFolderGroupName(dir)
	require.NoError(t, err)
	assert.Equal(t, FolderName(a.Path), name)

	// A deleted group is not a group of the folder at all.
	require.NoError(t, s.SetProjectDeleted(c.ID, &now))
	groups, err = s.FolderGroups(dir)
	require.NoError(t, err)
	assert.Len(t, groups, 2)
}

// A chat bound to one group stays with it: the binding list shows it once,
// on its group, and removing the other group's chats leaves it alone.
func TestFolderGroupBindingsAreSeparate(t *testing.T) {
	s := newStore(t)
	dir := t.TempDir()
	a, err := s.OpenFolder(dir, "")
	require.NoError(t, err)
	b, err := s.NewFolderGroup(dir, "")
	require.NoError(t, err)

	require.NoError(t, s.SetChannelBindingFolderGroup("lark", "chat-a", "", a.Path, a.ID, ""))
	require.NoError(t, s.SetChannelBindingFolderGroup("lark", "chat-b", "", b.Path, b.ID, ""))
	// A path alone (an IM /cd) waits in the group the path names.
	require.NoError(t, s.SetChannelBindingFolder("lark", "chat-path", "", a.Path, ""))
	assert.ErrorIs(t, s.SetChannelBindingFolderGroup("lark", "chat-x", "", "/elsewhere", b.ID, ""), ErrNotFound)

	all, err := s.ListChannelBindings(BindingFilter{})
	require.NoError(t, err)
	assert.Len(t, all, 3, "one row per chat even though two groups share the folder")
	ofA, err := s.ListChannelBindings(BindingFilter{ProjectID: a.ID})
	require.NoError(t, err)
	ofB, err := s.ListChannelBindings(BindingFilter{ProjectID: b.ID})
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"chat-a", "chat-path"}, chats(ofA))
	assert.Equal(t, []string{"chat-b"}, chats(ofB))

	removed, err := s.DeleteProjectChannelBindings(b.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"chat-b"}, chats(removed))
	left, err := s.ListChannelBindings(BindingFilter{})
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"chat-a", "chat-path"}, chats(left))
}

// A chat waiting in the folder with no group of its own (from before
// bindings named one) is the folder's: removing one group's chats leaves it
// to the group that is still there, and only the last group takes it along.
func TestLegacyFolderBindingGoesWithTheLastGroup(t *testing.T) {
	s := newStore(t)
	dir := t.TempDir()
	a, err := s.OpenFolder(dir, "")
	require.NoError(t, err)
	b, err := s.NewFolderGroup(dir, "")
	require.NoError(t, err)
	now := time.Now()
	require.NoError(t, s.db.Create(&ChannelBinding{ID: newID(), Platform: "lark", ChatID: "old", Folder: a.Path, CreatedAt: now, UpdatedAt: now}).Error)

	removed, err := s.DeleteProjectChannelBindings(b.ID)
	require.NoError(t, err)
	assert.Empty(t, removed)
	ofA, err := s.ListChannelBindings(BindingFilter{ProjectID: a.ID})
	require.NoError(t, err)
	assert.Equal(t, []string{"old"}, chats(ofA), "the path names the oldest live group")

	b.ArchivedAt = &now
	require.NoError(t, s.SaveProject(b))
	removed, err = s.DeleteProjectChannelBindings(a.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"old"}, chats(removed))
}

// A database from before groups has a unique index on the folder path. Opening
// it drops the index, keeps the folder, its sessions and its chat as they
// were, and lets a second group onto the same path.
func TestMigrationAllowsASecondGroupOnAFolder(t *testing.T) {
	file := filepath.Join(t.TempDir(), "tingly.db")
	dir := t.TempDir()
	s, err := Open(file)
	require.NoError(t, err)
	require.NoError(t, s.db.Exec("DROP INDEX IF EXISTS idx_projects_folder_path").Error)
	require.NoError(t, s.db.Exec("CREATE UNIQUE INDEX idx_projects_path ON projects(path) WHERE path <> ''").Error)
	old, err := s.OpenFolder(dir, "")
	require.NoError(t, err)
	th := &Thread{ProjectID: old.ID, Cwd: dir}
	require.NoError(t, s.CreateThread(th))
	require.NoError(t, s.SetChannelBindingFolder("lark", "chat", "", old.Path, ""))
	_, err = s.NewFolderGroup(dir, "")
	require.Error(t, err, "the old unique index refuses a second group")
	require.NoError(t, s.Close())

	s, err = Open(file)
	require.NoError(t, err)
	t.Cleanup(func() { s.Close() })
	var unique int64
	require.NoError(t, s.db.Raw("SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = 'idx_projects_path'").Scan(&unique).Error)
	assert.Zero(t, unique)

	found, err := s.FindFolder(dir)
	require.NoError(t, err)
	assert.Equal(t, old.ID, found.ID)
	assert.Equal(t, old.Name, found.Name)
	threads, err := s.ListThreads(old.ID)
	require.NoError(t, err)
	require.Len(t, threads, 1)
	b, err := s.GetChannelBinding("lark", "chat")
	require.NoError(t, err)
	assert.Equal(t, old.ID, b.ProjectID)

	second, err := s.NewFolderGroup(dir, "")
	require.NoError(t, err)
	assert.NotEqual(t, old.ID, second.ID)
	found, err = s.FindFolder(dir)
	require.NoError(t, err)
	assert.Equal(t, old.ID, found.ID, "the existing group keeps the path")
	b, err = s.GetChannelBinding("lark", "chat")
	require.NoError(t, err)
	assert.Equal(t, old.ID, b.ProjectID, "the existing chat keeps its group")
}

func chats(bs []ChannelBinding) []string {
	out := make([]string, len(bs))
	for i, b := range bs {
		out[i] = b.ChatID
	}
	return out
}

func TestConcurrentPathOnlyOpen(t *testing.T) {
	s := newStore(t)
	dir := t.TempDir()
	results := make(chan error, 16)
	for range cap(results) {
		go func() { _, err := s.OpenFolder(dir, ""); results <- err }()
	}
	for range cap(results) {
		require.NoError(t, <-results)
	}
	groups, err := s.FolderGroups(dir)
	require.NoError(t, err)
	require.Len(t, groups, 1)
}
