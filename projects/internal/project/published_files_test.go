package project

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

func TestPublishedFilesListsWhatEachThreadSent(t *testing.T) {
	s, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	layout := Layout{Root: t.TempDir()}
	svc := &Service{Store: s, Layout: layout, Hub: NewHub()}

	p := &db.Project{Name: "Latency"}
	mainCwd := t.TempDir()
	require.NoError(t, s.CreateProjectWithMain(p, &db.Thread{Cwd: mainCwd}, ""))
	workCwd := t.TempDir()
	worker := &db.Thread{ProjectID: p.ID, Cwd: workCwd, Title: "Tune the pool"}
	require.NoError(t, s.CreateThread(worker))

	write := func(dir, name, body string) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600))
	}
	write(mainCwd, "plan.md", "plan")
	write(workCwd, "bench.png", "png")
	write(workCwd, "report.txt", "report")

	ctx := context.Background()
	_, err = svc.PublishFile(ctx, p.MainThreadID, "plan.md", "The plan")
	require.NoError(t, err)
	bench, err := svc.PublishFile(ctx, worker.ID, "bench.png", "Bench chart")
	require.NoError(t, err)
	report, err := svc.PublishFile(ctx, worker.ID, "report.txt", "")
	require.NoError(t, err)

	// A thread lists what it sent itself, newest first.
	files, err := svc.ThreadFiles(worker.ID)
	require.NoError(t, err)
	require.Len(t, files, 2)
	assert.Equal(t, report.ID, files[0].EventID)
	assert.Equal(t, bench.ID, files[1].EventID)
	assert.Equal(t, "bench.png", files[1].Name)
	assert.Equal(t, "Bench chart", files[1].Caption)
	assert.Equal(t, "image/png", files[1].Type)
	assert.Equal(t, worker.ID, files[1].ThreadID)
	assert.False(t, files[1].Missing)

	// The coordinator's own list leaves out the copies its threads' files leave in its conversation.
	mine, err := svc.ThreadFiles(p.MainThreadID)
	require.NoError(t, err)
	require.Len(t, mine, 1)
	assert.Equal(t, "plan.md", mine[0].Name)
	assert.True(t, mine[0].Main)

	// The project lists every thread's files once, each named by its thread.
	all, err := svc.ProjectFiles(p.ID)
	require.NoError(t, err)
	require.Len(t, all, 3)
	assert.Equal(t, []string{"report.txt", "bench.png", "plan.md"}, []string{all[0].Name, all[1].Name, all[2].Name})
	assert.Equal(t, "Tune the pool", all[0].ThreadTitle)
	assert.Equal(t, worker.Seq, all[0].ThreadSeq)
	assert.True(t, all[2].Main)

	// A file removed from the library is still listed, as missing.
	stored, err := layout.AttachmentPath(p, worker, files[0].Path)
	require.NoError(t, err)
	require.NoError(t, os.Remove(stored))
	files, err = svc.ThreadFiles(worker.ID)
	require.NoError(t, err)
	assert.True(t, files[0].Missing)
	assert.False(t, files[1].Missing)
}

func TestPublishedFilesOfAFolderProject(t *testing.T) {
	s, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	svc := &Service{Store: s, Layout: Layout{Root: t.TempDir()}, Hub: NewHub()}
	root := t.TempDir()
	p, err := s.OpenFolder(root, "")
	require.NoError(t, err)
	a := &db.Thread{ProjectID: p.ID, Cwd: root, Title: "Session A"}
	b := &db.Thread{ProjectID: p.ID, Cwd: root, Title: "Session B"}
	require.NoError(t, s.CreateThread(a))
	require.NoError(t, s.CreateThread(b))
	require.NoError(t, os.WriteFile(filepath.Join(root, "out.txt"), []byte("x"), 0o600))
	_, err = svc.PublishFile(context.Background(), a.ID, "out.txt", "")
	require.NoError(t, err)
	_, err = svc.PublishFile(context.Background(), b.ID, "out.txt", "again")
	require.NoError(t, err)

	all, err := svc.ProjectFiles(p.ID)
	require.NoError(t, err)
	require.Len(t, all, 2)
	assert.Equal(t, "Session B", all[0].ThreadTitle)
	assert.Equal(t, "Session A", all[1].ThreadTitle)
	assert.False(t, all[0].Missing)

	none, err := svc.ThreadFiles("nope")
	assert.ErrorIs(t, err, db.ErrNotFound)
	assert.Nil(t, none)
}
