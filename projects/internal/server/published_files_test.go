package server

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/project"
)

// The files a thread sent with send_file are listed per thread and per
// project, and each downloads through its thread's attachments.
func TestPublishedFilesAPI(t *testing.T) {
	store, c, svc := newServerWithService(t, nil)
	p := &db.Project{Name: "Files"}
	require.NoError(t, store.CreateProjectWithMain(p, &db.Thread{Cwd: t.TempDir()}, ""))
	cwd := t.TempDir()
	th := &db.Thread{ProjectID: p.ID, Cwd: cwd, Title: "Make the chart"}
	require.NoError(t, store.CreateThread(th))
	require.NoError(t, os.WriteFile(filepath.Join(cwd, "chart.svg"), []byte("<svg/>"), 0o600))
	_, err := svc.PublishFile(context.Background(), th.ID, "chart.svg", "The chart")
	require.NoError(t, err)

	var mine struct{ Files []project.PublishedFile }
	require.Equal(t, 200, c.do("GET", "/projects/threads/"+th.ID+"/files", nil, &mine))
	require.Len(t, mine.Files, 1)
	assert.Equal(t, "chart.svg", mine.Files[0].Name)
	assert.Equal(t, "The chart", mine.Files[0].Caption)

	var all struct{ Files []project.PublishedFile }
	require.Equal(t, 200, c.do("GET", "/projects/"+p.ID+"/files", nil, &all))
	require.Len(t, all.Files, 1)
	assert.Equal(t, "Make the chart", all.Files[0].ThreadTitle)

	code, body := c.fetch("/projects/threads/" + th.ID + "/attachments/file?path=" + all.Files[0].Path)
	assert.Equal(t, 200, code)
	assert.Equal(t, "<svg/>", body)

	var empty struct{ Files []project.PublishedFile }
	require.Equal(t, 200, c.do("GET", "/projects/threads/"+p.MainThreadID+"/files", nil, &empty))
	assert.NotNil(t, empty.Files)
	assert.Equal(t, 404, c.do("GET", "/projects/threads/nope/files", nil, nil))
	assert.Equal(t, 404, c.do("GET", "/projects/nope/files", nil, nil))
}
