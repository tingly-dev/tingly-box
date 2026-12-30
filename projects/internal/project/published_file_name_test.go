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

// send_file sends a file under the name it was asked for: a link under its
// own name (not its target's), an upload sent again under the name a person
// gave it (not its id-prefixed stored name), a Chinese name as it is.
func TestPublishFileKeepsTheRealFileName(t *testing.T) {
	s, err := db.Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	root := t.TempDir()
	layout := Layout{Root: t.TempDir()}
	p, err := s.OpenFolder(root, "")
	require.NoError(t, err)
	thread := &db.Thread{ProjectID: p.ID, Cwd: root, Title: "Test"}
	require.NoError(t, s.CreateThread(thread))
	svc := &Service{Store: s, Layout: layout, Hub: NewHub()}
	send := func(source string) Attachment {
		t.Helper()
		ev, err := svc.PublishFile(context.Background(), thread.ID, source, "")
		require.NoError(t, err)
		atts := ParseAttachments(ev.Payload)
		require.Len(t, atts, 1)
		return atts[0]
	}

	require.NoError(t, os.WriteFile(filepath.Join(root, "季度报告 v2.pdf"), []byte("pdf"), 0o600))
	cn := send("季度报告 v2.pdf")
	assert.Equal(t, "季度报告 v2.pdf", cn.Name)
	assert.Equal(t, "季度报告 v2.pdf", DownloadName(cn.Path))

	require.NoError(t, os.MkdirAll(filepath.Join(root, "build"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "build", "a1b2c3.bin"), []byte("bin"), 0o600))
	require.NoError(t, os.Symlink(filepath.Join("build", "a1b2c3.bin"), filepath.Join(root, "release.zip")))
	assert.Equal(t, "release.zip", send("release.zip").Name, "a link is sent under its own name")

	// The stored upload, sent again from the library.
	again := send(filepath.Join(layout.LibraryDir(p.ID), filepath.FromSlash(cn.Path)))
	assert.Equal(t, "季度报告 v2.pdf", again.Name, "not the id-prefixed stored name")
	assert.Equal(t, "季度报告 v2.pdf", DownloadName(again.Path))
}
