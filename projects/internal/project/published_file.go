package project

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// PublishFile copies a thread's output to the project library and publishes a
// persistent conversation event. The source must be inside the thread's work
// directory or project library, including after resolving symbolic links.
func (s *Service) PublishFile(ctx context.Context, threadID, source, caption string) (*db.ThreadEvent, error) {
	e, _, err := s.publishFile(ctx, threadID, source, caption, false)
	return e, err
}

// publishFile is PublishFile. With skipRepeat, a project coordinator's file
// that one of its threads already sent into the conversation since the user
// last wrote (sentByThread) is not stored or delivered again: the
// conversation and the project's chats have it, so the thread's copy is
// returned and repeat is set. The coordinator's send_file asks for it.
func (s *Service) publishFile(ctx context.Context, threadID, source, caption string, skipRepeat bool) (_ *db.ThreadEvent, repeat bool, _ error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	t, err := s.Store.GetThread(threadID)
	if err != nil {
		return nil, false, err
	}
	p, err := s.Store.GetProject(t.ProjectID)
	if err != nil {
		return nil, false, err
	}
	if p.ArchivedAt != nil {
		return nil, false, ErrArchived
	}
	if !filepath.IsAbs(source) {
		source = filepath.Join(t.Cwd, source)
	}
	path, err := filepath.EvalSymlinks(source)
	if err != nil {
		return nil, false, err
	}
	allowed := false
	// The name the file is sent under is the one it was asked for by (a link
	// keeps its own name, not its target's), and an upload sent again keeps
	// the name a person gave it, not its stored id-prefixed one.
	name := filepath.Base(source)
	for _, root := range []string{t.Cwd, s.Layout.LibraryDir(t.ProjectID)} {
		if root == "" {
			continue
		}
		base, e := filepath.EvalSymlinks(root)
		if e != nil {
			continue
		}
		rel, e := filepath.Rel(base, path)
		if e == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel) {
			allowed = true
			break
		}
	}
	if lib, e := filepath.EvalSymlinks(s.Layout.LibraryDir(t.ProjectID)); e == nil {
		if rel, e := filepath.Rel(lib, path); e == nil && DownloadName(rel) != filepath.Base(rel) {
			name = DownloadName(rel)
		}
	}
	if !allowed {
		return nil, false, fmt.Errorf("file is outside the thread's working directory (%s) and the project library (%s); save it under %s and send it from there", t.Cwd, s.Layout.LibraryDir(t.ProjectID), threadOutputDir(s.Layout, p, t))
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, false, err
	}
	if !info.Mode().IsRegular() {
		return nil, false, fmt.Errorf("file must be a regular file")
	}
	if skipRepeat && p.Type == db.ProjectProject && t.ID == p.MainThreadID {
		if dup := s.sentByThread(p, f, info.Size()); dup != nil {
			return dup, true, nil
		}
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return nil, false, err
		}
	}
	a, err := s.Layout.SaveAttachment(t.ProjectID, name, f, 200<<20)
	if err != nil {
		return nil, false, err
	}
	e := &db.ThreadEvent{ThreadID: threadID, Kind: db.EvFile, Content: caption, Payload: AttachmentsPayload([]Attachment{a})}
	if err := s.Store.AddThreadEvent(e); err != nil {
		if stored, e := s.Layout.LibraryPath(t.ProjectID, a.Path); e == nil {
			_ = os.Remove(stored)
		}
		return nil, false, err
	}
	s.Hub.Publish(Event{Type: EventThreadEvent, ProjectID: t.ProjectID, Data: e})
	if p.Type == db.ProjectProject && p.MainThreadID != "" && t.ID != p.MainThreadID {
		mirror := &db.ThreadEvent{ThreadID: p.MainThreadID, Kind: db.EvFile, Content: caption, Payload: e.Payload, Source: db.SourceThread, SourceRef: t.ID}
		if err := s.Store.AddThreadEvent(mirror); err == nil {
			s.Hub.Publish(Event{Type: EventThreadEvent, ProjectID: t.ProjectID, Data: mirror})
		} else {
			slog.Error("mirror published file to project conversation", "thread", t.ID, "error", err)
		}
	}
	if s.Relay != nil {
		stored, err := s.Layout.LibraryPath(t.ProjectID, a.Path)
		if err == nil {
			s.Relay.File(*t, stored, a, caption)
		}
	}
	return e, false, nil
}
