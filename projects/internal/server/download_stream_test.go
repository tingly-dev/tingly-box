package server

import (
	"archive/zip"
	"bytes"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/project"
)

// A library file downloads under its real name (Chinese included, with an
// ASCII fallback), streamed from disk: its length is known up front, the
// first bytes arrive without the rest, and a range is answered with just
// that range.
func TestLibraryFileDownloadStreamsUnderItsRealName(t *testing.T) {
	root := t.TempDir()
	_, c := newServerAt(t, nil, root)
	var p db.Project
	require.Equal(t, http.StatusCreated, c.do("POST", "/projects", map[string]any{"name": "big"}, &p))
	lib := project.Layout{Root: root}.LibraryDir(p.ID)
	const size = 64 << 20
	name := "outputs/季度数据 final.bin"
	require.NoError(t, os.MkdirAll(filepath.Join(lib, "outputs"), 0o755))
	f, err := os.Create(filepath.Join(lib, filepath.FromSlash(name)))
	require.NoError(t, err)
	_, err = f.Write(bytes.Repeat([]byte("abcdefgh"), size/8))
	require.NoError(t, err)
	require.NoError(t, f.Close())
	src := c.base + "/projects/" + p.ID + "/library/file?path=" + url.QueryEscape(name)

	resp, err := http.Get(src)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, 200, resp.StatusCode)
	assert.Equal(t, strconv.Itoa(size), resp.Header.Get("Content-Length"), "the length is known before the body")
	assert.Equal(t, "bytes", resp.Header.Get("Accept-Ranges"))
	assert.Equal(t, "nosniff", resp.Header.Get("X-Content-Type-Options"))
	assert.Equal(t, `attachment; filename="____ final.bin"; filename*=UTF-8''%E5%AD%A3%E5%BA%A6%E6%95%B0%E6%8D%AE%20final.bin`, resp.Header.Get("Content-Disposition"))
	_, params, err := mime.ParseMediaType(resp.Header.Get("Content-Disposition"))
	require.NoError(t, err)
	assert.Equal(t, "季度数据 final.bin", params["filename"])
	head := make([]byte, 8)
	_, err = io.ReadFull(resp.Body, head)
	require.NoError(t, err)
	assert.Equal(t, "abcdefgh", string(head))
	n, err := io.Copy(io.Discard, resp.Body)
	require.NoError(t, err)
	assert.EqualValues(t, size-8, n)

	req, _ := http.NewRequest(http.MethodGet, src, nil)
	req.Header.Set("Range", "bytes=8-15")
	ranged, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer ranged.Body.Close()
	assert.Equal(t, http.StatusPartialContent, ranged.StatusCode)
	assert.Equal(t, "bytes 8-15/"+strconv.Itoa(size), ranged.Header.Get("Content-Range"))
	b, _ := io.ReadAll(ranged.Body)
	assert.Equal(t, "abcdefgh", string(b))
}

// A folder zips under its own name, and the zip keeps to the folder: a link
// inside it to a file or folder outside is left out, and a folder path that
// is itself a link out of the library is refused.
func TestLibraryArchiveKeepsItsNameAndItsFolder(t *testing.T) {
	root := t.TempDir()
	_, c := newServerAt(t, nil, root)
	var p db.Project
	require.Equal(t, http.StatusCreated, c.do("POST", "/projects", map[string]any{"name": "zip"}, &p))
	lib := project.Layout{Root: root}.LibraryDir(p.ID)
	outside := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(outside, "secret"), []byte("SECRET"), 0o644))
	require.NoError(t, os.MkdirAll(filepath.Join(lib, "报告"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(lib, "报告", "a.md"), []byte("a"), 0o644))
	require.NoError(t, os.Symlink(filepath.Join(outside, "secret"), filepath.Join(lib, "报告", "leak.txt")))
	require.NoError(t, os.Symlink(outside, filepath.Join(lib, "报告", "outdir")))
	require.NoError(t, os.Symlink(outside, filepath.Join(lib, "linked")))

	get := func(rel string) (*http.Response, []byte) {
		resp, err := http.Get(c.base + "/projects/" + p.ID + "/library/archive?path=" + url.QueryEscape(rel))
		require.NoError(t, err)
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp, b
	}
	resp, body := get("报告")
	require.Equal(t, 200, resp.StatusCode)
	_, params, err := mime.ParseMediaType(resp.Header.Get("Content-Disposition"))
	require.NoError(t, err)
	assert.Equal(t, "报告.zip", params["filename"])
	assert.Contains(t, resp.Header.Get("Content-Disposition"), `filename="__.zip"`)
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	require.NoError(t, err)
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	assert.Equal(t, []string{"a.md"}, names)
	assert.NotContains(t, string(body), "SECRET")

	for _, bad := range []string{"linked", "../" + filepath.Base(outside), "报告/outdir"} {
		resp, body := get(bad)
		assert.Contains(t, []int{400, 404}, resp.StatusCode, bad)
		assert.NotContains(t, string(body), "SECRET", bad)
	}
}
