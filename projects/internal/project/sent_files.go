package project

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// SentFile is a file a thread published with send_file during the turn its
// report ends. The project's conversation and its chats already have it, so
// the coordinator is told about it and must not send it again.
type SentFile struct {
	Name string `json:"name"`
	// Path is the stored copy, relative to the library (uploads/...).
	Path    string `json:"path"`
	Caption string `json:"caption,omitempty"`
}

const (
	// sentFilesMax caps how many sent files one report lists (the latest).
	sentFilesMax = 20
	// sentFileEvents is how far back a thread's file and report events are
	// read for them.
	sentFileEvents = 60
	// resendWindow is how many of the conversation's file and user events
	// are read to tell whether a file the coordinator sends is one a thread
	// already sent.
	resendWindow = 200
)

// filesSinceReport are the files the thread sent since its last report, the
// latest sentFilesMax, oldest first.
func (m *Threads) filesSinceReport(threadID string) []SentFile {
	events, err := m.store.RecentThreadEventsOfKinds(threadID, []string{db.EvFile, db.EvReport, db.EvError}, sentFileEvents)
	if err != nil {
		return nil
	}
	for i := len(events) - 1; i >= 0; i-- {
		if events[i].Kind == db.EvReport || events[i].Kind == db.EvError {
			events = events[i+1:]
			break
		}
	}
	var out []SentFile
	for _, e := range events {
		if e.Kind != db.EvFile {
			continue
		}
		for _, a := range ParseAttachments(e.Payload) {
			out = append(out, SentFile{Name: a.Name, Path: a.Path, Caption: strings.TrimSpace(e.Content)})
		}
	}
	if len(out) > sentFilesMax {
		out = out[len(out)-sentFilesMax:]
	}
	return out
}

// mergeSentFiles joins a held report's files with the turn that replaces it.
func mergeSentFiles(held, now []SentFile) []SentFile {
	out := append(append([]SentFile(nil), held...), now...)
	if len(out) > sentFilesMax {
		out = out[len(out)-sentFilesMax:]
	}
	return out
}

// renderSentFiles writes the files a report's thread sent, for the
// coordinator. The system writes the element; a thread cannot
// (escapeEnvelope).
func renderSentFiles(fs []SentFile) string {
	var b strings.Builder
	for _, f := range fs {
		fmt.Fprintf(&b, "\n<sent_file name=%q path=%q>%s</sent_file>", attrValue(f.Name), attrValue("library/"+f.Path), escapeEnvelope(f.Caption))
	}
	return b.String()
}

// sentByThread finds a file one of the project's threads already sent into
// its conversation with the same content as the file at path, since the
// user's last message there. That file already reached the conversation and
// the project's chats, so the coordinator sending it again would only repeat
// it. A message from the user after it (asking to see it again, say) ends the
// window: a resend they asked for goes out. nil when there is none.
func (s *Service) sentByThread(p *db.Project, path string, size int64) *db.ThreadEvent {
	events, err := s.Store.RecentThreadEventsOfKinds(p.MainThreadID, []string{db.EvFile, db.EvUser}, resendWindow)
	if err != nil {
		return nil
	}
	for i := len(events) - 1; i >= 0; i-- {
		e := events[i]
		if e.Kind == db.EvUser {
			if e.Source != db.SourceSystem {
				return nil
			}
			continue
		}
		if e.Source != db.SourceThread {
			continue
		}
		for _, a := range ParseAttachments(e.Payload) {
			if a.Size != size {
				continue
			}
			stored, err := s.Layout.LibraryPath(p.ID, a.Path)
			if err == nil && sameContent(path, stored) {
				return &e
			}
		}
	}
	return nil
}

// sameContent reports whether two files hold the same bytes.
func sameContent(a, b string) bool {
	fa, err := os.Open(a)
	if err != nil {
		return false
	}
	defer fa.Close()
	fb, err := os.Open(b)
	if err != nil {
		return false
	}
	defer fb.Close()
	ba, bb := make([]byte, 64<<10), make([]byte, 64<<10)
	for {
		na, ea := io.ReadFull(fa, ba)
		nb, eb := io.ReadFull(fb, bb)
		if na != nb || !bytes.Equal(ba[:na], bb[:nb]) {
			return false
		}
		doneA := ea == io.EOF || ea == io.ErrUnexpectedEOF
		doneB := eb == io.EOF || eb == io.ErrUnexpectedEOF
		if doneA || doneB {
			return doneA && doneB
		}
		if ea != nil || eb != nil {
			return false
		}
	}
}
