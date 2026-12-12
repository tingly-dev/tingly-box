package imagestore

import (
	"context"
	"sync"
)

// SavedSink collects where a request's images were saved. An in-process
// caller (the Images MCP source) attaches one to the request context before
// dispatching through the gateway route; the route's best-effort persistence
// records into it. HTTP clients never see it: it lives only in the Go context,
// so it can't be set or spoofed from a request.
type SavedSink struct {
	// Source is written into the sidecar as "Source: <value>" when set.
	Source string

	mu    sync.Mutex
	paths map[int]string
	errs  map[int]string
}

type sinkKey struct{}

// WithSavedSink returns ctx carrying a new sink.
func WithSavedSink(ctx context.Context, source string) (context.Context, *SavedSink) {
	s := &SavedSink{Source: source, paths: map[int]string{}, errs: map[int]string{}}
	return context.WithValue(ctx, sinkKey{}, s), s
}

// SinkFrom returns the sink on ctx, or nil.
func SinkFrom(ctx context.Context) *SavedSink {
	if ctx == nil {
		return nil
	}
	s, _ := ctx.Value(sinkKey{}).(*SavedSink)
	return s
}

// Saved records that the response's image at index was written to path.
func (s *SavedSink) Saved(index int, path string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.paths[index] = path
}

// Failed records why the response's image at index was not written.
func (s *SavedSink) Failed(index int, reason string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.errs[index] = reason
}

// Path returns the saved path of the image at index, or "" with the reason it
// wasn't saved ("" when nothing was recorded).
func (s *SavedSink) Path(index int) (string, string) {
	if s == nil {
		return "", ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.paths[index], s.errs[index]
}
