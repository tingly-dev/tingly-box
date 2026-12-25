package project

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/agentboot/engine"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// An imported session's tool result keeps its images like a live one's: they
// are uploads of the project, named by the file Read opened, and the payload
// lists them as attachments beside is_error. A type Claude is never shown
// (SVG) is not stored, and a missing project id stores nothing.
func TestImportedToolResultImagesAreUploads(t *testing.T) {
	l := Layout{Root: t.TempDir()}
	events := importedEvents([]engine.Entry{
		{Kind: engine.KindToolUse, Content: "Read", Payload: json.RawMessage(`{"file_path":"/w/a.jpeg"}`), RequestID: "c1"},
		{Kind: engine.KindToolResult, Content: "[image]\n[image]", Payload: json.RawMessage(`{"is_error":false}`), RequestID: "c1",
			Images: []engine.Image{{MediaType: "image/jpeg", Data: []byte("jpeg bytes"), Name: "a.jpeg"}, {MediaType: "image/svg+xml", Data: []byte("<svg/>"), Name: "a.jpeg"}}},
	}, l.imagesOf("p1"))
	require.Equal(t, db.EvToolResult, events[1].Kind)
	var pl struct {
		IsError *bool `json:"is_error"`
	}
	require.NoError(t, json.Unmarshal([]byte(events[1].Payload), &pl))
	require.NotNil(t, pl.IsError)
	atts := ParseAttachments(events[1].Payload)
	require.Len(t, atts, 1)
	require.Equal(t, "a.jpeg", atts[0].Name)
	require.Equal(t, "image/jpeg", atts[0].Type)
	require.Regexp(t, `^uploads/[0-9a-f]{12}-a\.jpeg$`, atts[0].Path)
	// An ordinary upload: the composer can attach it again.
	resolved, err := l.ResolveAttachments("p1", []string{atts[0].Path})
	require.NoError(t, err)
	require.EqualValues(t, len("jpeg bytes"), resolved[0].Size)

	require.Nil(t, l.saveToolImages("", []engine.Image{{MediaType: "image/png", Data: []byte("x")}}))
}

// The upload id is the content's hash: the same picture read again is the
// file already there. A different picture that lands on a taken id (a 48-bit
// prefix) is not mistaken for it and gets an id of its own.
func TestToolImagesAreStoredOncePerPicture(t *testing.T) {
	l := Layout{Root: t.TempDir()}
	img := engine.Image{MediaType: "image/png", Data: []byte("picture"), Name: "shot.png"}
	first := l.saveToolImages("p1", []engine.Image{img})
	again := l.saveToolImages("p1", []engine.Image{img})
	require.Len(t, first, 1)
	require.Equal(t, first, again)

	// Something else under the picture's id and name (a 48-bit prefix clash,
	// or a file put there by hand): it is kept, and the picture gets a random id.
	require.NoError(t, l.RemoveLibraryFile("p1", first[0].Path))
	_, err := l.WriteLibraryFile("p1", first[0].Path, strings.NewReader("not the same"), true)
	require.NoError(t, err)
	got := l.saveToolImages("p1", []engine.Image{img})
	require.Len(t, got, 1)
	require.NotEqual(t, first[0].Path, got[0].Path)
	require.True(t, l.sameLibraryFile("p1", got[0].Path, img.Data))
	require.True(t, l.sameLibraryFile("p1", first[0].Path, []byte("not the same")))

	require.Equal(t, "image.png", toolImageName("", ".png", 0, 1))
	require.Equal(t, "image-2.png", toolImageName("", ".png", 1, 2))
	require.Equal(t, "home.png", toolImageName("home.png", ".png", 0, 1))
	require.Equal(t, "photo.jpeg", toolImageName("photo.jpeg", ".jpg", 0, 1))
	require.Equal(t, "scan.png", toolImageName("scan.pdf", ".png", 0, 1))
}
