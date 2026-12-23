package project

import (
	"os"
	"time"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// publishedFilesLimit caps a files list; the newest are kept.
const publishedFilesLimit = 1000

// PublishedFile is one file a thread sent with send_file, as the files lists
// show it.
type PublishedFile struct {
	// EventID is the conversation message that carries the file.
	EventID  string `json:"event_id"`
	ThreadID string `json:"thread_id"`
	// ThreadTitle and ThreadSeq name the sender in the project's list.
	ThreadTitle string `json:"thread_title,omitempty"`
	ThreadSeq   int    `json:"thread_seq,omitempty"`
	// Main is set when the coordinator (the project's main thread) sent it.
	Main    bool   `json:"main,omitempty"`
	Caption string `json:"caption,omitempty"`
	Name    string `json:"name"`
	// Path is relative to the library; download it through the thread's attachments.
	Path      string    `json:"path"`
	Type      string    `json:"type,omitempty"`
	Size      int64     `json:"size"`
	CreatedAt time.Time `json:"created_at"`
	// Missing is set when the stored copy is no longer in the library.
	Missing bool `json:"missing,omitempty"`
}

// ThreadFiles lists the files a thread sent itself, newest first.
func (s *Service) ThreadFiles(threadID string) ([]PublishedFile, error) {
	t, err := s.Store.GetThread(threadID)
	if err != nil {
		return nil, err
	}
	p, err := s.Store.GetProject(t.ProjectID)
	if err != nil {
		return nil, err
	}
	events, err := s.Store.ListPublishedFileEvents("", t.ID, publishedFilesLimit)
	if err != nil {
		return nil, err
	}
	return s.publishedFiles(p, events, map[string]*db.Thread{t.ID: t}), nil
}

// ProjectFiles lists the files every thread of a project sent, the
// coordinator's included, newest first, each named by its thread.
func (s *Service) ProjectFiles(projectID string) ([]PublishedFile, error) {
	p, err := s.Store.GetProject(projectID)
	if err != nil {
		return nil, err
	}
	events, err := s.Store.ListPublishedFileEvents(p.ID, "", publishedFilesLimit)
	if err != nil {
		return nil, err
	}
	threads := map[string]*db.Thread{}
	for _, e := range events {
		if _, ok := threads[e.ThreadID]; ok {
			continue
		}
		t, err := s.Store.GetThread(e.ThreadID)
		if err != nil {
			return nil, err
		}
		threads[e.ThreadID] = t
	}
	return s.publishedFiles(p, events, threads), nil
}

func (s *Service) publishedFiles(p *db.Project, events []db.ThreadEvent, threads map[string]*db.Thread) []PublishedFile {
	out := []PublishedFile{}
	for _, e := range events {
		t := threads[e.ThreadID]
		for _, a := range ParseAttachments(e.Payload) {
			f := PublishedFile{
				EventID: e.ID, ThreadID: e.ThreadID, Caption: e.Content,
				Name: a.Name, Path: a.Path, Type: a.Type, Size: a.Size, CreatedAt: e.CreatedAt,
				Main: e.ThreadID == p.MainThreadID,
			}
			if t != nil {
				f.ThreadTitle, f.ThreadSeq = t.Title, t.Seq
				if path, err := s.Layout.AttachmentPath(p, t, a.Path); err != nil {
					f.Missing = true
				} else if _, err := os.Stat(path); err != nil {
					f.Missing = true
				}
			}
			out = append(out, f)
		}
	}
	return out
}

// PublishedFilesResponse lists published files, newest first.
type PublishedFilesResponse struct {
	Files []PublishedFile `json:"files"`
}
