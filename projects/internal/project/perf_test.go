package project

import (
	"compress/gzip"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// TestPerfClipLimits reports, for a database seeded by db's
// TestSeedPerfWorkspace ($PERF_SEED_DB), what the clip limits cost: the
// average first page (50 events) of a thread, and what the event stream
// carries per turn while a session works (every entry replayed as the
// thread_event frame the hub sends, gzipped frame by frame as Compress sends
// a stream). Whole, the current limits and smaller and larger ones.
// Skipped unless set; numbers in .research/workspace-network.md.
func TestPerfClipLimits(t *testing.T) {
	path := os.Getenv("PERF_SEED_DB")
	if path == "" {
		t.Skip("PERF_SEED_DB not set")
	}
	s, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	projects, err := s.ListProjects("", false)
	if err != nil {
		t.Fatal(err)
	}
	var threads []db.Thread
	for _, p := range projects {
		list, err := s.ListThreads(p.ID)
		if err != nil {
			t.Fatal(err)
		}
		threads = append(threads, list...)
	}
	saved := [4]int{clipOutput, clipInput, clipSummary, clipString}
	defer func() { clipOutput, clipInput, clipSummary, clipString = saved[0], saved[1], saved[2], saved[3] }()
	for _, limits := range [][4]int{{1 << 30, 1 << 30, 0, 0}, {1024, 1024, 1024, 256}, saved, {128, 256, 256, 32}} {
		clipOutput, clipInput, clipSummary, clipString = limits[0], limits[1], limits[2], limits[3]
		var turns, pageBytes, pages int
		raw, zipped := 0, newGzipCounter()
		for _, th := range threads {
			page, _, err := s.PageThreadEvents(th.ID, db.EventPage{Limit: 50})
			if err != nil {
				t.Fatal(err)
			}
			if err := ClipEvents(s, th.ID, page); err != nil {
				t.Fatal(err)
			}
			b, _ := json.Marshal(map[string]any{"events": page, "more": true})
			pageBytes += len(b)
			pages++
			events, _, err := s.PageThreadEvents(th.ID, db.EventPage{Since: time.Unix(0, 0)})
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range events {
				if e.Kind == db.EvUsage {
					turns++
				}
				one := []db.ThreadEvent{e}
				if err := ClipEvents(s, th.ID, one); err != nil {
					t.Fatal(err)
				}
				frame, _ := json.Marshal(Event{Type: EventThreadEvent, ProjectID: th.ProjectID, Data: &one[0]})
				raw += len(frame) + 8
				zipped.frame(frame)
			}
		}
		t.Logf("output %d, input %d (summary %d, other %d): first page %.1f KB raw; stream %.1f KB/turn raw, %.1f KB/turn gzipped",
			limits[0], limits[1], limits[2], limits[3], float64(pageBytes)/1024/float64(pages), float64(raw)/1024/float64(turns), float64(zipped.n)/1024/float64(turns))
	}
}

type gzipCounter struct {
	n  int
	zw *gzip.Writer
}

func newGzipCounter() *gzipCounter {
	c := &gzipCounter{}
	c.zw, _ = gzip.NewWriterLevel(c, gzip.BestSpeed)
	return c
}

func (c *gzipCounter) Write(b []byte) (int, error) { c.n += len(b); return len(b), nil }

func (c *gzipCounter) frame(b []byte) {
	_, _ = c.zw.Write([]byte("data: "))
	_, _ = c.zw.Write(b)
	_, _ = c.zw.Write([]byte("\n\n"))
	_ = c.zw.Flush()
}
