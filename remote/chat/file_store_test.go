package chat

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/imbot/core"
)

// fakeDownloader serves attachments by URL, as a platform's API would.
type fakeDownloader map[string]*core.MediaDownload

func (f fakeDownloader) DownloadMedia(_ context.Context, att core.MediaAttachment) (*core.MediaDownload, error) {
	if d, ok := f[att.URL]; ok {
		return d, nil
	}
	if strings.HasPrefix(att.URL, "http") {
		return nil, core.ErrMediaUseURL // a plain link
	}
	return nil, errors.New("resource not found")
}

func body(s string) io.ReadCloser { return io.NopCloser(bytes.NewReader([]byte(s))) }

func TestSaveAttachment(t *testing.T) {
	png := string(append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 32)...))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("log line"))
	}))
	defer srv.Close()
	s := NewFileStore()
	ctx := context.Background()

	t.Run("a key with no type is typed and named from its bytes", func(t *testing.T) {
		got, err := s.SaveAttachment(ctx, t.TempDir(), core.MediaAttachment{Type: "image", URL: "img_key"}, fakeDownloader{"img_key": {Body: body(png)}})
		require.NoError(t, err)
		require.Equal(t, "image/png", got.MimeType)
		require.Regexp(t, `^image-\d{8}-\d{6}\.png$`, got.Filename)
		data, _ := os.ReadFile(got.Path)
		require.Equal(t, png, string(data))
	})
	t.Run("the platform's name and type are kept", func(t *testing.T) {
		got, err := s.SaveAttachment(ctx, t.TempDir(), core.MediaAttachment{URL: "file_key"},
			fakeDownloader{"file_key": {Body: body("%PDF-1.4"), MimeType: "application/pdf", Filename: "季度报告.pdf"}})
		require.NoError(t, err)
		require.Equal(t, "季度报告.pdf", got.Filename)
		require.Equal(t, "application/pdf", got.MimeType)
	})
	t.Run("a MIME type with parameters is its base type", func(t *testing.T) {
		got, err := s.SaveAttachment(ctx, t.TempDir(), core.MediaAttachment{URL: srv.URL + "/log", MimeType: "text/plain; charset=utf-8", Filename: "log.txt"}, nil)
		require.NoError(t, err)
		require.Equal(t, "text/plain", got.MimeType)
	})
	t.Run("ErrMediaUseURL falls back to the URL", func(t *testing.T) {
		got, err := s.SaveAttachment(ctx, t.TempDir(), core.MediaAttachment{URL: srv.URL + "/x", Filename: "notes.txt"}, fakeDownloader{})
		require.NoError(t, err, "a downloader without the attachment hands it back to the URL")
		require.Equal(t, "notes.txt", got.Filename)
	})
	t.Run("a bare key without a downloader says it cannot be downloaded", func(t *testing.T) {
		_, err := s.SaveAttachment(ctx, t.TempDir(), core.MediaAttachment{URL: "img_v3_abc", MimeType: "image/png"}, nil)
		require.ErrorContains(t, err, "cannot be downloaded")
	})
	t.Run("a download failure is an error", func(t *testing.T) {
		_, err := s.SaveAttachment(ctx, t.TempDir(), core.MediaAttachment{URL: "gone", Filename: "a.pdf"}, fakeDownloader{})
		require.ErrorContains(t, err, "resource not found")
	})
	t.Run("a sniffed type the chat does not take is unsupported", func(t *testing.T) {
		_, err := s.SaveAttachment(ctx, t.TempDir(), core.MediaAttachment{URL: "k"}, fakeDownloader{"k": {Body: body("\x00\x01\x02binary")}})
		var unsupported *UnsupportedTypeError
		require.ErrorAs(t, err, &unsupported)
	})
	t.Run("the limit holds when nothing announced a size", func(t *testing.T) {
		small := &FileStore{maxImageSize: 16, maxDocSize: 16, httpClient: http.DefaultClient}
		dir := t.TempDir()
		_, err := small.SaveAttachment(ctx, dir, core.MediaAttachment{URL: "big"}, fakeDownloader{"big": {Body: body(png)}})
		require.ErrorContains(t, err, "file too large")
		left, _ := os.ReadDir(small.GetDownloadDir(dir))
		require.Empty(t, left, "a file over the limit is not left behind")
		_, err = small.SaveAttachment(ctx, dir, core.MediaAttachment{URL: "big2"}, fakeDownloader{"big2": {Body: body(png), Size: 1 << 20, MimeType: "image/png"}})
		require.ErrorContains(t, err, "file too large", "an announced size over the limit is refused before reading")
	})
}
