package project

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/agentboot/engine/enginetest"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// longReport is a report of at least n characters: a table whose rows carry
// ids, the shape that used to lose its tail (the "Final 7" table arriving with
// six rows). The marker at the very end is unique, so a test can prove the tail
// survived.
func longReport(n int) (text, tail string) {
	var b strings.Builder
	b.WriteString("Final table\n| id | detail |\n|---|---|\n")
	for i := 0; b.Len() < n-64; i++ {
		fmt.Fprintf(&b, "| id-%05d | ledger row detail %d |\n", i, i)
	}
	tail = fmt.Sprintf("TAIL-%d-END", n)
	b.WriteString(tail)
	return b.String(), tail
}

func reportEvent(t *testing.T, f *testFixture, body string) *db.ThreadEvent {
	t.Helper()
	e := &db.ThreadEvent{ThreadID: f.project.MainThreadID, Kind: db.EvThreadUpdate, Content: body,
		Payload: fmt.Sprintf(`{"thread_id":"%s","title":"Fix it","kind":"finished","status":"idle"}`, f.project.MainThreadID)}
	require.NoError(t, f.store.AddThreadEvent(e))
	return e
}

// contentOf strips a whole-read result (envelope, header, paging note) back to
// the entry content it returned, so pages can be concatenated and compared
// byte for byte with the original.
func contentOf(out string) string {
	if i := strings.Index(out, "\n"); i >= 0 {
		out = out[i+1:] // drop the <event …> line
	}
	out = strings.TrimSuffix(out, "\n</event>")
	if i := strings.Index(out, "] "); i >= 0 {
		out = out[i+2:] // drop "[id head] "
	}
	if j := strings.Index(out, "\n… [characters "); j >= 0 {
		out = out[:j] // drop the paging note
	}
	return out
}

// The coordinator's conversation window cuts a long report and says where the
// whole is; read_conversation id= pages it back in full, so no id or row is
// lost at 20k or 100k characters.
func TestLongReportIsReadWholeByPaging(t *testing.T) {
	for _, n := range []int{20000, 100000} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			f := newFixture(t, nil)
			c := NewCoordinator(f.store, f.threads.layout, f.threads.hub, f.threads)
			t.Cleanup(func() { settleCoordinator(c) })
			p := f.project

			report, tail := longReport(n)
			e := reportEvent(t, f, report)

			// The window shows the head and points at the whole.
			msgs := renderHistory([]db.ThreadEvent{*e}, "")
			require.Len(t, msgs, 1)
			window := msgs[0].Content
			assert.Contains(t, window, "cut at 2000 characters")
			assert.Contains(t, window, "read_conversation id="+e.ID[:8])
			assert.NotContains(t, window, tail, "the tail is not in the window (that is the point)")

			// Following the pointer pages the entry back exactly.
			var got strings.Builder
			offset := 0
			for pages := 1; ; pages++ {
				out, err := c.readConversation(p, readArgs{ID: e.ID[:8], Offset: offset})
				require.NoError(t, err)
				got.WriteString(contentOf(out))
				if strings.Contains(out, fmt.Sprintf("offset=%d for the rest", offset+wholeChunk)) {
					offset += wholeChunk
					require.Less(t, pages, 20, "paging must terminate")
					continue
				}
				break
			}
			assert.Equal(t, report, got.String(), "the pages reassemble the report exactly")
			assert.Contains(t, got.String(), tail, "including the last row")
		})
	}
}

// A short report is shown and read unchanged: no cut line, no paging note.
func TestShortReportIsUnchanged(t *testing.T) {
	f := newFixture(t, nil)
	c := NewCoordinator(f.store, f.threads.layout, f.threads.hub, f.threads)
	t.Cleanup(func() { settleCoordinator(c) })
	p := f.project

	report := "Done: fixed the button.\n\nVerified: task projects:test."
	e := reportEvent(t, f, report)

	window := renderHistory([]db.ThreadEvent{*e}, "")[0].Content
	assert.Contains(t, window, "fixed the button")
	assert.NotContains(t, window, "cut at")

	whole, err := c.readConversation(p, readArgs{ID: e.ID[:8]})
	require.NoError(t, err)
	assert.Equal(t, report, contentOf(whole))
	assert.NotContains(t, whole, "characters")
}

// wholeEntry is the one slicer; it must return every rune exactly once.
func TestWholeEntryPagesToTheEnd(t *testing.T) {
	body, _ := longReport(100000)
	var got strings.Builder
	offset := 0
	for pages := 1; ; pages++ {
		chunk, next, total, more := wholeEntry(body, offset)
		got.WriteString(chunk)
		assert.Equal(t, len([]rune(body)), total)
		require.Equal(t, offset+len([]rune(chunk)), next)
		require.Less(t, pages, 20, "paging must terminate")
		if !more {
			break
		}
		offset = next
	}
	assert.Equal(t, body, got.String())
}

// get_thread shows a long last report cut and points at the transcript entry
// that holds it whole; the entry read is paged the same way.
func TestGetThreadReadsLongReportWhole(t *testing.T) {
	f := newFixture(t, nil)
	c := NewCoordinator(f.store, f.threads.layout, f.threads.hub, f.threads)
	t.Cleanup(func() { settleCoordinator(c) })
	p := f.project

	w := &db.Thread{ProjectID: p.ID, ParentID: p.MainThreadID, Title: "Fix login", Agent: db.AgentClaudeCode, Status: db.ThreadIdle}
	require.NoError(t, f.store.CreateThread(w))
	report, tail := longReport(20000)
	require.NoError(t, f.store.AddThreadEvent(&db.ThreadEvent{ThreadID: w.ID, Kind: db.EvReport, Content: report}))
	w.LastReport = report
	require.NoError(t, f.store.SaveThread(w))
	reportEvent2, found, err := f.store.LastThreadEventOfKind(w.ID, db.EvReport)
	require.NoError(t, err)
	require.True(t, found)

	out, err := c.getThread(nil, p, struct {
		ThreadID string `json:"thread_id"`
		Before   string
		Limit    int
		Full     bool
		Entry    string
		Offset   int
	}{ThreadID: w.ID})
	require.NoError(t, err)
	assert.Contains(t, out, "cut at 2000 characters")
	assert.Contains(t, out, "get_thread entry="+reportEvent2.ID[:8])
	assert.NotContains(t, out, tail)

	var got strings.Builder
	offset := 0
	for {
		page, err := c.getThread(nil, p, struct {
			ThreadID string `json:"thread_id"`
			Before   string
			Limit    int
			Full     bool
			Entry    string
			Offset   int
		}{ThreadID: w.ID, Entry: reportEvent2.ID[:8], Offset: offset})
		require.NoError(t, err)
		got.WriteString(entryContentOf(page))
		if strings.Contains(page, fmt.Sprintf("offset=%d for the rest", offset+wholeChunk)) {
			offset += wholeChunk
			continue
		}
		break
	}
	assert.Equal(t, report, got.String())
	assert.Contains(t, got.String(), tail)
}

// A real thread turn that reports 20k characters: nothing cuts it on the way
// into storage, so the report the coordinator is handed and the thread's
// last report are the whole thing.
func TestLongThreadReportIsStoredWhole(t *testing.T) {
	report, tail := longReport(20000)
	f := newFixture(t, func(turn *enginetest.Turn) error { turn.Say(report, 1, 1); return nil })
	th, err := f.threads.Start(context.Background(), f.project, StartSpec{Title: "Long report", Task: "write it"})
	require.NoError(t, err)
	r := f.report(t)
	assert.Equal(t, report, r.Text)
	assert.Contains(t, r.Text, tail)
	waitStatus(t, f.store, th.ID, db.ThreadIdle)
	stored, err := f.store.GetThread(th.ID)
	require.NoError(t, err)
	assert.Equal(t, report, stored.LastReport, "the last report keeps every character")
	ev, found, err := f.store.LastThreadEventOfKind(th.ID, db.EvReport)
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, report, ev.Content)
}

// entryContentOf strips the "entry <id> (<kind>):" header, envelope and paging
// note from a get_thread whole-entry read.
func entryContentOf(out string) string {
	if i := strings.Index(out, "\n"); i >= 0 {
		out = out[i+1:]
	}
	out = strings.TrimSuffix(out, "\n</event>")
	if i := strings.Index(out, "):\n"); i >= 0 {
		out = out[i+3:]
	}
	if j := strings.Index(out, "\n… [characters "); j >= 0 {
		out = out[:j]
	}
	return out
}
