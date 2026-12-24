package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"os"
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

// An image a thread's Read returns is stored once, outside the event: the
// tool_result event names it in its payload (with its size and dimensions)
// and the project's tool-images route serves it. Reading it twice stores one
// file; a name that is not a stored image's is a 404, never a path.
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

	var pl struct {
		IsError bool                `json:"is_error"`
		Images  []project.ToolImage `json:"images"`
	}
	require.NoError(t, json.Unmarshal([]byte(results[0].Payload), &pl))
	require.Len(t, pl.Images, 1)
	img := pl.Images[0]
	raw, _ := base64.StdEncoding.DecodeString(onePixelPNG)
	assert.Equal(t, "image/png", img.Type)
	assert.EqualValues(t, len(raw), img.Size)
	assert.Equal(t, 1, img.Width)
	assert.Equal(t, 1, img.Height)
	assert.Regexp(t, `^[0-9a-f]{64}\.png$`, img.Name)
	assert.Equal(t, "[image]", results[0].Content)
	assert.NotContains(t, results[0].Payload, onePixelPNG[:20], "the bytes stay out of the event")
	assert.Contains(t, results[1].Payload, img.Name, "the same picture is the same file")

	files, err := os.ReadDir(project.Layout{Root: root}.ToolImagesDir(p.ID))
	require.NoError(t, err)
	assert.Len(t, files, 1)

	resp, err := http.Get(c.base + "/projects/" + p.ID + "/tool-images/" + img.Name)
	require.NoError(t, err)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	require.Equal(t, 200, resp.StatusCode)
	assert.Equal(t, raw, body)
	assert.Equal(t, "image/png", resp.Header.Get("Content-Type"))
	assert.Contains(t, resp.Header.Get("Cache-Control"), "immutable")

	for _, name := range []string{
		"0000000000000000000000000000000000000000000000000000000000000000.png", // not stored
		"..%2F..%2Ftingly-project.db",
		"shot.png",
	} {
		resp, err := http.Get(c.base + "/projects/" + p.ID + "/tool-images/" + name)
		require.NoError(t, err)
		resp.Body.Close()
		assert.Equal(t, http.StatusNotFound, resp.StatusCode, name)
	}
	resp, err = http.Get(c.base + "/projects/no-such-project/tool-images/" + img.Name)
	require.NoError(t, err)
	resp.Body.Close()
	assert.Equal(t, http.StatusNotFound, resp.StatusCode)
}
