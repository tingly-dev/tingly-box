package project

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"sync"

	"github.com/sirupsen/logrus"
)

// A fork's library is copied in the background, because a library can hold
// gigabytes and the fork request must not wait for it. While the copy runs a
// marker file in the fork's directory names the source; a process that stops
// midway finds the marker at the next Start and goes on where it left off.
//
// Each file is copied into the library's hidden staging directory and then
// renamed into place, so the Library never lists a half-written file, and a
// file already at the destination is skipped: on a resume it was copied
// before, and otherwise the fork wrote it itself (an upload, a thread's
// output) and its own file wins.

// libraryCopyMarker is the file in a fork's directory that says its library
// copy has not finished.
const libraryCopyMarker = "library-copy.json"

// libraryCopyStaging is the hidden library directory a file is copied into
// before it is renamed into place.
const libraryCopyStaging = ".fork-copy"

// Library copy states.
const (
	LibraryCopyRunning = "copying"
	LibraryCopyDone    = "done"
	LibraryCopyFailed  = "failed"
)

// LibraryCopyStatus is how far a fork's library copy is. A project with no
// copy known to this process (never forked with its library, or finished
// before a restart) has an empty State.
type LibraryCopyStatus struct {
	State           string `json:"state"`
	SourceProjectID string `json:"source_project_id,omitempty"`
	Files           int    `json:"files"`
	FilesTotal      int    `json:"files_total"`
	Bytes           int64  `json:"bytes"`
	BytesTotal      int64  `json:"bytes_total"`
	Error           string `json:"error,omitempty"`
}

// libraryCopies runs and tracks the background library copies.
type libraryCopies struct {
	mu     sync.Mutex
	jobs   map[string]*LibraryCopyStatus // fork id -> status
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

func newLibraryCopies() *libraryCopies {
	ctx, cancel := context.WithCancel(context.Background())
	return &libraryCopies{jobs: map[string]*LibraryCopyStatus{}, ctx: ctx, cancel: cancel}
}

// status is the copy's state for a project.
func (c *libraryCopies) status(projectID string) LibraryCopyStatus {
	c.mu.Lock()
	defer c.mu.Unlock()
	if st := c.jobs[projectID]; st != nil {
		return *st
	}
	return LibraryCopyStatus{}
}

// start writes the marker and copies the source's library into the fork's
// in the background. A source with no library directory has nothing to copy
// (ForkPreview counts it as empty): no copy starts and the status stays empty.
// Any other error reading it is returned, so Fork can roll the fork back
// instead of reporting a copy that cannot succeed.
func (c *libraryCopies) start(l Layout, srcID, dstID string) error {
	if _, err := os.Stat(l.LibraryDir(srcID)); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	b, _ := json.Marshal(map[string]string{"source": srcID})
	if err := os.WriteFile(filepath.Join(l.Dir(dstID), libraryCopyMarker), b, 0o644); err != nil {
		return err
	}
	c.run(l, srcID, dstID)
	return nil
}

// resume restarts every copy a stopped process left unfinished.
func (c *libraryCopies) resume(l Layout) {
	entries, err := os.ReadDir(l.Root)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		b, err := os.ReadFile(filepath.Join(l.Dir(e.Name()), libraryCopyMarker))
		if err != nil {
			continue
		}
		var m struct{ Source string }
		if json.Unmarshal(b, &m) != nil || m.Source == "" {
			continue
		}
		logrus.WithField("project", e.Name()).Info("resume the library copy of a fork")
		c.run(l, m.Source, e.Name())
	}
}

func (c *libraryCopies) run(l Layout, srcID, dstID string) {
	st := &LibraryCopyStatus{State: LibraryCopyRunning, SourceProjectID: srcID}
	c.mu.Lock()
	if cur := c.jobs[dstID]; cur != nil && cur.State == LibraryCopyRunning {
		c.mu.Unlock()
		return
	}
	c.jobs[dstID] = st
	c.mu.Unlock()
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		err := c.copy(l, srcID, dstID, st)
		if errors.Is(err, context.Canceled) {
			return // stopped with the process; the marker resumes it
		}
		// Done or failed, the marker goes: a failure (a full disk, the source
		// gone) would only fail again at every start.
		_ = os.Remove(filepath.Join(l.Dir(dstID), libraryCopyMarker))
		_ = os.RemoveAll(filepath.Join(l.LibraryDir(dstID), libraryCopyStaging))
		c.mu.Lock()
		defer c.mu.Unlock()
		if err != nil {
			logrus.WithError(err).WithField("project", dstID).Error("copy a fork's library")
			st.State, st.Error = LibraryCopyFailed, err.Error()
			return
		}
		st.State = LibraryCopyDone
	}()
}

// copy counts the source's files, then copies them one by one, updating st.
func (c *libraryCopies) copy(l Layout, srcID, dstID string, st *LibraryCopyStatus) error {
	srcRoot, dstRoot := l.LibraryDir(srcID), l.LibraryDir(dstID)
	type item struct {
		rel  string
		size int64
	}
	var items []item
	if err := walkAssets(srcRoot, func(p string, info fs.FileInfo) error {
		rel, err := filepath.Rel(srcRoot, p)
		if err != nil {
			return err
		}
		items = append(items, item{rel, info.Size()})
		return nil
	}); err != nil {
		return err
	}
	var total int64
	for _, it := range items {
		total += it.size
	}
	c.mu.Lock()
	st.FilesTotal, st.BytesTotal = len(items), total
	c.mu.Unlock()
	src, err := os.OpenRoot(srcRoot)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.OpenRoot(dstRoot)
	if err != nil {
		return err
	}
	defer dst.Close()
	if err := noLibrarySymlinks(dst, libraryCopyStaging, true); err != nil {
		return err
	}
	if err := dst.MkdirAll(libraryCopyStaging, 0o755); err != nil {
		return err
	}
	for i, it := range items {
		if err := c.ctx.Err(); err != nil {
			return err
		}
		rel := filepath.ToSlash(it.rel)
		// A file (or link) already there is the fork's own: it wins.
		if _, err := dst.Lstat(it.rel); errors.Is(err, fs.ErrNotExist) {
			tmp := libraryCopyStaging + "/" + strconv.Itoa(i)
			if _, err := copyRootFile(c.ctx, src, rel, dst, rel, tmp); err != nil {
				// A file the source removed while the copy ran, or a path that
				// is a link now (on either side), is skipped like any link:
				// links are never copied or written through.
				if errors.Is(err, context.Canceled) {
					return err // stopped with the process; the marker resumes it
				}
				if !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, ErrInvalidLibraryPath) {
					return fmt.Errorf("%s: %w", rel, err)
				}
			}
		}
		c.mu.Lock()
		st.Files++
		st.Bytes += it.size
		c.mu.Unlock()
	}
	return nil
}

// stop cancels the running copies and waits for them; their markers stay, so
// the next Start resumes them.
func (c *libraryCopies) stop() {
	c.cancel()
	c.wg.Wait()
}

// wait blocks until no copy runs (tests).
func (c *libraryCopies) wait() { c.wg.Wait() }

// LibraryCopyStatus says how far the library copy of a fork is.
func (s *Service) LibraryCopyStatus(projectID string) LibraryCopyStatus {
	return s.libraryCopies.status(projectID)
}
