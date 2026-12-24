package server

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/agentboot/engine/enginetest"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/project"
)

// A 1x1 PNG.
const onePixelPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVR4nGP4z8AAAAMBAQDJ/pLvAAAAAElFTkSuQmCC"

// An image a thread's Read returns becomes an upload of the project, outside
// the event: the tool_result event lists it as an attachment, named by the
// file read, and the thread's attachments route serves it. It is not a sent
// file.
func TestToolResultImagesAreStoredAndServed(t *testing.T) {
	agent := &enginetest.Agent{Script: func(turn *enginetest.Turn) error {
		turn.Use("call-1", "Read", map[string]any{"file_path": "/w/shot.png"})
		turn.ResultImage("call-1", "image/png", onePixelPNG)
		turn.Use("call-2", "Read", map[string]any{"file_path": "/w/again.png"})
		turn.ResultImage("call-2", "image/png", onePixelPNG)
		turn.Say("seen", 1, 1)
		return nil
	}}
	root := t.TempDir()
	store, c, svc := newServerWithServiceAt(t, &project.Agents{Service: agent.Service()}, root)
	var p db.Project
	require.Equal(t, 201, c.do("POST", "/projects", map[string]any{"name": "Shots"}, &p))
	current, err := store.GetProject(p.ID)
	require.NoError(t, err)
	th, err := svc.Threads.Start(context.Background(), current, project.StartSpec{Task: "look", Repo: "none"})
	require.NoError(t, err)

	var results []db.ThreadEvent
	require.Eventually(t, func() bool {
		events, err := store.ListThreadEvents(th.ID)
		if err != nil {
			return false
		}
		results = results[:0]
		for _, e := range events {
			if e.Kind == db.EvToolResult {
				results = append(results, e)
			}
		}
		return len(results) == 2
	}, 5*time.Second, 10*time.Millisecond)

	atts := project.ParseAttachments(results[0].Payload)
	require.Len(t, atts, 1)
	img := atts[0]
	raw, _ := base64.StdEncoding.DecodeString(onePixelPNG)
	assert.Equal(t, "shot.png", img.Name, "named by the file Read opened")
	assert.Equal(t, "image/png", img.Type)
	assert.EqualValues(t, len(raw), img.Size)
	assert.Regexp(t, `^uploads/[0-9a-f]{12}-shot\.png$`, img.Path)
	assert.Equal(t, "[image]", results[0].Content)
	assert.NotContains(t, results[0].Payload, onePixelPNG[:20], "the bytes stay out of the event")
	again := project.ParseAttachments(results[1].Payload)
	require.Len(t, again, 1)
	assert.Equal(t, "again.png", again[0].Name)
	assert.Equal(t, img.Path[:len("uploads/")+12], again[0].Path[:len("uploads/")+12], "the id is the picture's, whatever its name")

	// Served by the thread's attachments route, like any upload, and listed
	// in the Library.
	resp, err := http.Get(c.base + "/projects/threads/" + th.ID + "/attachments/file?path=" + url.QueryEscape(img.Path))
	require.NoError(t, err)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	require.Equal(t, 200, resp.StatusCode)
	assert.Equal(t, raw, body)
	_, err = os.Stat(filepath.Join(project.Layout{Root: root}.LibraryDir(p.ID), filepath.FromSlash(img.Path)))
	require.NoError(t, err)

	// Not on the Files page: that lists what send_file sent.
	var files struct {
		Files []map[string]any `json:"files"`
	}
	require.Equal(t, 200, c.do("GET", "/projects/"+p.ID+"/files", nil, &files))
	assert.Empty(t, files.Files)
}
