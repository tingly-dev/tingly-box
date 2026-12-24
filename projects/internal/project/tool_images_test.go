package project

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/agentboot/engine"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// An imported session's tool result keeps its images like a live one's: the
// payload names the stored files beside is_error. A type Claude is never
// shown (SVG) is not stored, and a missing project id stores nothing.
func TestImportedToolResultImagesAreStored(t *testing.T) {
	l := Layout{Root: t.TempDir()}
	events := importedEvents([]engine.Entry{
		{Kind: engine.KindToolUse, Content: "Read", Payload: json.RawMessage(`{"file_path":"/w/a.png"}`), RequestID: "c1"},
		{Kind: engine.KindToolResult, Content: "[image]\n[image]", Payload: json.RawMessage(`{"is_error":false}`), RequestID: "c1",
			Images: []engine.Image{{MediaType: "image/jpeg", Data: []byte("not really a jpeg")}, {MediaType: "image/svg+xml", Data: []byte("<svg/>")}}},
	}, l.imagesOf("p1"))
	require.Equal(t, db.EvToolResult, events[1].Kind)
	var pl struct {
		IsError *bool       `json:"is_error"`
		Images  []ToolImage `json:"images"`
	}
	require.NoError(t, json.Unmarshal([]byte(events[1].Payload), &pl))
	require.NotNil(t, pl.IsError)
	require.Len(t, pl.Images, 1)
	require.Equal(t, "image/jpeg", pl.Images[0].Type)
	require.Zero(t, pl.Images[0].Width, "dimensions only when the image decodes")
	b, err := os.ReadFile(filepath.Join(l.ToolImagesDir("p1"), pl.Images[0].Name))
	require.NoError(t, err)
	require.Equal(t, "not really a jpeg", string(b))

	require.Nil(t, l.SaveToolImages("", []engine.Image{{MediaType: "image/png", Data: []byte("x")}}))
	_, _, _, err = l.OpenToolImage("p1", "../p1/tool-images/"+pl.Images[0].Name)
	require.ErrorIs(t, err, ErrNoToolImage)
}
