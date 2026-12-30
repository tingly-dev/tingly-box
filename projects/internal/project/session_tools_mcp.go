package project

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// sessionToolsMCP hosts thread-scoped tools on a loopback listener. Each
// capability URL is private to the Claude process for that thread.
type sessionToolsMCP struct {
	mu           sync.Mutex
	service      *Service
	server       *http.Server
	base         string
	urls         map[string]string
	configs      map[string]string
	handlers     map[string]http.Handler
	coordinators map[string]*coordinatorToolTurn
}

type sendFileResult struct {
	// MessageID is the file's message; when a thread had already sent it
	// (Service.publishFile), the thread's copy.
	MessageID string `json:"message_id"`
}

func (f *sessionToolsMCP) config(threadID string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if path := f.configs[threadID]; path != "" {
		return path, nil
	}
	if f.server == nil {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return "", err
		}
		f.urls = make(map[string]string)
		f.configs = make(map[string]string)
		f.handlers = make(map[string]http.Handler)
		f.coordinators = make(map[string]*coordinatorToolTurn)
		f.base = "http://" + ln.Addr().String()
		f.server = &http.Server{Handler: http.HandlerFunc(f.serveHTTP)}
		go func() { _ = f.server.Serve(ln) }()
	}
	var token [32]byte
	if _, err := rand.Read(token[:]); err != nil {
		return "", err
	}
	path := "/" + hex.EncodeToString(token[:])
	srv, turn, err := f.buildFor(threadID)
	if err != nil {
		return "", err
	}
	if turn != nil {
		f.coordinators[threadID] = turn
	}
	// Stateless: a thread is identified by its capability URL and the tools keep
	// their state outside the MCP session, so the server needs no session. A
	// stateful handler refuses the 2026-07-28 protocol and Claude Code falls
	// back to 2025-11-25; stateless serves 2026-07-28 and the earlier ones.
	f.handlers[path] = mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, &mcp.StreamableHTTPOptions{Stateless: true})
	f.urls[threadID] = f.base + path
	file, err := os.CreateTemp("", "tingly-projects-mcp-*.json")
	if err != nil {
		delete(f.handlers, path)
		delete(f.urls, threadID)
		delete(f.coordinators, threadID)
		return "", err
	}
	config := map[string]interface{}{"mcpServers": map[string]interface{}{"tingly-projects": map[string]interface{}{"type": "http", "url": f.urls[threadID]}}}
	err = json.NewEncoder(file).Encode(config)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(file.Name())
		delete(f.handlers, path)
		delete(f.urls, threadID)
		delete(f.coordinators, threadID)
		return "", err
	}
	f.configs[threadID] = file.Name()
	return file.Name(), nil
}

// revoke ends a thread's capability URL: its path stops answering and its
// config file goes. The next config(threadID) issues a fresh one. Call it only
// once the thread's session process is gone (a resident process keeps the URL
// it started with), and not for a project's main thread, whose turn the
// coordinator shares.
func (f *sessionToolsMCP) revoke(threadID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if url := f.urls[threadID]; url != "" {
		delete(f.handlers, strings.TrimPrefix(url, f.base))
	}
	delete(f.urls, threadID)
	delete(f.coordinators, threadID)
	if path := f.configs[threadID]; path != "" {
		_ = os.Remove(path)
	}
	delete(f.configs, threadID)
}

// sendFileDescription is what the model reads about send_file, including where
// it may save the file; the output directory is created so a write into it
// needs no mkdir.
func (f *sessionToolsMCP) sendFileDescription(t *db.Thread, p *db.Project) string {
	_ = os.MkdirAll(threadOutputDir(f.service.Layout, p, t), 0o755)
	return "Publish a file to this conversation so the user can see it. " + ArtifactGuidance(f.service.Layout, p, t)
}

// coordinatorTurn returns the state shared with the main thread's MCP server.
// config must have successfully created that server first.
func (f *sessionToolsMCP) coordinatorTurn(threadID string) *coordinatorToolTurn {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.coordinators[threadID]
}

func (f *sessionToolsMCP) serveHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	h := f.handlers[r.URL.Path]
	f.mu.Unlock()
	if h == nil {
		http.NotFound(w, r)
		return
	}
	h.ServeHTTP(w, r)
}

func (f *sessionToolsMCP) close(ctx context.Context) error {
	f.mu.Lock()
	srv := f.server
	for _, path := range f.configs {
		_ = os.Remove(path)
	}
	f.mu.Unlock()
	if srv != nil {
		return srv.Shutdown(ctx)
	}
	return nil
}
