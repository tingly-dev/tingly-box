package server

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// A page on a slow link reads its transcript clipped and compressed, and asks
// again for nothing when nothing changed.
func TestThreadEventsAreClippedCompressedAndRevalidated(t *testing.T) {
	store, c := newServer(t, quietAgents())
	var f db.Project
	require.Equal(t, 200, c.do("POST", "/projects", map[string]any{"type": "folder", "path": t.TempDir()}, &f))
	th := &db.Thread{ProjectID: f.ID, Agent: db.AgentClaudeCode, Status: db.ThreadIdle}
	require.NoError(t, store.CreateThread(th))
	output := strings.Repeat("line of a long file\n", 200)
	for _, e := range []db.ThreadEvent{
		{Kind: db.EvToolUse, Content: "Read", Payload: `{"file_path":"/a.go"}`, RequestID: "r"},
		{Kind: db.EvToolResult, Content: output, RequestID: "r"},
		{Kind: db.EvAssistant, Content: strings.Repeat("The reply, never clipped. ", 80)},
	} {
		e.ThreadID = th.ID
		require.NoError(t, store.AddThreadEvent(&e))
	}

	get := func(path string, header ...string) (*http.Response, []byte) {
		req, err := http.NewRequest("GET", c.base+path, nil)
		require.NoError(t, err)
		req.Header.Set("Accept-Encoding", "gzip")
		for i := 0; i+1 < len(header); i += 2 {
			req.Header.Set(header[i], header[i+1])
		}
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		var body io.Reader = resp.Body
		if resp.Header.Get("Content-Encoding") == "gzip" {
			zr, err := gzip.NewReader(resp.Body)
			require.NoError(t, err)
			body = zr
		}
		b, err := io.ReadAll(body)
		require.NoError(t, err)
		return resp, b
	}
	events := func(b []byte) []db.ThreadEvent {
		var r struct{ Events []db.ThreadEvent }
		require.NoError(t, json.Unmarshal(b, &r))
		return r.Events
	}

	resp, b := get("/projects/threads/" + th.ID + "/events?limit=50&clip=true")
	assert.Equal(t, "gzip", resp.Header.Get("Content-Encoding"))
	page := events(b)
	require.Len(t, page, 3)
	assert.True(t, page[1].Clipped)
	assert.Less(t, len(page[1].Content), len(output))
	assert.True(t, strings.HasPrefix(output, page[1].Content))

	// Opening the call reads it whole.
	_, b = get("/projects/threads/" + th.ID + "/events?call=r&clip=true")
	call := events(b)
	require.Len(t, call, 2)
	assert.False(t, call[1].Clipped)
	assert.Equal(t, output, call[1].Content)

	// Unchanged: 304 and no body.
	etag := resp.Header.Get("ETag")
	require.NotEmpty(t, etag)
	again, body := get("/projects/threads/"+th.ID+"/events?limit=50&clip=true", "If-None-Match", etag)
	assert.Equal(t, http.StatusNotModified, again.StatusCode)
	assert.Empty(t, body)
}
