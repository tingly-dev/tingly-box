package project

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// Create opens the folder's group for a path, and adds another only when
// asked (NewGroup).
func TestCreateAddsAFolderGroupOnlyWhenAsked(t *testing.T) {
	f, svc, _ := channelFixture(t)
	dir := realTempDir(t)
	a, err := svc.Create(context.Background(), NewProjectSpec{Type: db.ProjectFolder, Path: dir})
	require.NoError(t, err)
	again, err := svc.Create(context.Background(), NewProjectSpec{Type: db.ProjectFolder, Path: dir + "/"})
	require.NoError(t, err)
	assert.Equal(t, a.ID, again.ID, "a path alone opens the folder's group")
	b, err := svc.Create(context.Background(), NewProjectSpec{Type: db.ProjectFolder, Path: dir, NewGroup: true})
	require.NoError(t, err)
	assert.NotEqual(t, a.ID, b.ID)
	assert.Equal(t, db.FolderName(dir)+" (2)", b.Name)
	named, err := svc.Create(context.Background(), NewProjectSpec{Type: db.ProjectFolder, Path: dir, NewGroup: true, Name: "review"})
	require.NoError(t, err)
	assert.Equal(t, "review", named.Name)
	groups, err := f.store.FolderGroups(dir)
	require.NoError(t, err)
	assert.Len(t, groups, 3)
}

// A chat bound to the second group of a folder starts its sessions there,
// not in the group the path names; a chat sent to the path alone (an IM /cd)
// starts in that first group. Archiving one group leaves the other's chat.
func TestFolderGroupChatsStartInTheirOwnGroup(t *testing.T) {
	f, svc, sink := channelFixture(t)
	dir := realTempDir(t)
	a, err := f.store.OpenFolder(dir, "")
	require.NoError(t, err)
	b, err := f.store.NewFolderGroup(dir, "")
	require.NoError(t, err)

	_, err = svc.BindChannel("telegram", "to-b", "", "", b.ID)
	require.NoError(t, err)
	require.NoError(t, svc.ChannelToFolder("telegram", "to-path", "", dir, "", false))

	ofB, err := f.store.ListChannelBindings(db.BindingFilter{ProjectID: b.ID})
	require.NoError(t, err)
	require.Len(t, ofB, 1)
	assert.Equal(t, "to-b", ofB[0].ChatID)

	start := func(chatID string) *db.Thread {
		t.Helper()
		handled, err := svc.PostFromChannel("telegram", chatID, "hello", nil)
		require.NoError(t, err)
		require.True(t, handled)
		sink.next(t)
		bind, err := f.store.GetChannelBinding("telegram", chatID)
		require.NoError(t, err)
		th, err := f.store.GetThread(bind.ThreadID)
		require.NoError(t, err)
		waitQuiet(t, f, svc, th.ID)
		return th
	}
	inB := start("to-b")
	assert.Equal(t, b.ID, inB.ProjectID)
	inA := start("to-path")
	assert.Equal(t, a.ID, inA.ProjectID)

	// /new in a chat of group B starts the next session in B too.
	_, _, err = svc.ChannelCommand("telegram", "to-b", ChatNew, "")
	require.NoError(t, err)
	next := start("to-b")
	assert.Equal(t, b.ID, next.ProjectID)
	assert.NotEqual(t, inB.ID, next.ID)

	// Removing group A unbinds only its own chat.
	removed, err := f.store.DeleteProjectChannelBindings(a.ID)
	require.NoError(t, err)
	require.Len(t, removed, 1)
	assert.Equal(t, "to-path", removed[0].ChatID)
	_, err = f.store.GetChannelBinding("telegram", "to-b")
	require.NoError(t, err)
	threadsB, err := f.store.ListThreads(b.ID)
	require.NoError(t, err)
	assert.Len(t, threadsB, 2)
}

// A stale explicit target must not redirect a message to a sibling.
func TestChannelFolderGroupFollowsTheBoundGroup(t *testing.T) {
	f, svc, _ := channelFixture(t)
	dir := realTempDir(t)
	a, err := f.store.OpenFolder(dir, "")
	require.NoError(t, err)
	b, err := f.store.NewFolderGroup(dir, "")
	require.NoError(t, err)

	bind := &db.ChannelBinding{Folder: dir, TargetProjectID: b.ID}
	got, err := svc.channelFolderGroup(bind, false)
	require.NoError(t, err)
	assert.Equal(t, b.ID, got.ID)

	require.NoError(t, svc.SetArchived(b, true))
	_, err = svc.channelFolderGroup(bind, true)
	require.ErrorIs(t, err, ErrArchived)

	// A target that is not a group of this folder is invalid.
	bind.TargetProjectID = f.project.ID
	_, err = svc.channelFolderGroup(bind, false)
	require.ErrorIs(t, err, db.ErrNotFound)
	bind.TargetProjectID = ""
	got, err = svc.channelFolderGroup(bind, false)
	require.NoError(t, err)
	assert.Equal(t, a.ID, got.ID)
}

func TestBindMissingFolderGroup(t *testing.T) {
	f, svc, _ := channelFixture(t)
	group, err := f.store.NewFolderGroup(t.TempDir()+"/missing", "")
	require.NoError(t, err)
	_, err = svc.BindChannel("telegram", "missing", "", "", group.ID)
	require.ErrorIs(t, err, ErrNotFolder)
}
