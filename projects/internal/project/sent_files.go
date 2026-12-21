package project

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"slices"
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
	// resendWindow is how many of the conversation's file and user events
	// are read to tell whether a file the coordinator sends is one a thread
	// already sent.
	resendWindow = 200
)

// sentFilesOf are the files sent in events (oldest first), the latest
// sentFilesMax.
func sentFilesOf(events []db.ThreadEvent) []SentFile {
	var out []SentFile
	for _, e := range events {
		if e.Kind != db.EvFile {
			continue
		}
		for _, a := range ParseAttachments(e.Payload) {
			out = append(out, SentFile{Name: a.Name, Path: a.Path, Caption: strings.TrimSpace(e.Content)})
		}
	}
	return latest(out, sentFilesMax)
}

// mergeSentFiles joins a held report's files with the turn that replaces it,
// each file once.
func mergeSentFiles(held, now []SentFile) []SentFile {
	seen := map[string]bool{}
	var out []SentFile
	for _, f := range append(slices.Clone(held), now...) {
		if !seen[f.Path] {
			seen[f.Path] = true
			out = append(out, f)
		}
	}
	return latest(out, sentFilesMax)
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
func (s *Service) sentByThread(p *db.Project, f *os.File, size int64) *db.ThreadEvent {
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
			if err == nil && sameContent(f, stored) {
				return &e
			}
		}
	}
	return nil
}

// sameContent reports whether f, read from its start, holds the same bytes as
// the file at path; the caller has checked that their sizes match.
func sameContent(f *os.File, path string) bool {
	other, err := os.Open(path)
	if err != nil {
		return false
	}
	defer other.Close()
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return false
	}
	ba, bb := make([]byte, 64<<10), make([]byte, 64<<10)
	for {
		na, ea := io.ReadFull(f, ba)
		nb, _ := io.ReadFull(other, bb)
		if na != nb || !bytes.Equal(ba[:na], bb[:nb]) {
			return false
		}
		if ea != nil {
			return ea == io.EOF || ea == io.ErrUnexpectedEOF
		}
	}
}
