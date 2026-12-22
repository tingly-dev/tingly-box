package local

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	coretool "github.com/tingly-dev/tingly-box/internal/tool"
)

// stubHandler is a minimal MCPConnectionHandler for lifecycle tests.
type stubHandler struct {
	listCalls atomic.Int32
}

func (h *stubHandler) ListTools(_ context.Context) ([]MCPTool, error) {
	h.listCalls.Add(1)
	return []MCPTool{{Name: "stub_tool", Description: "stub"}}, nil
}

func (h *stubHandler) CallTool(_ context.Context, _ string, _ map[string]any) (coretool.ToolResult, error) {
	return coretool.TextToolResult("ok"), nil
}

func TestMCPServer_StartAndStop(t *testing.T) {
	s := NewMCPServer("test", &stubHandler{}, nil)

	s.serverMu.RLock()
	nilBefore := s.httpServer == nil
	s.serverMu.RUnlock()
	if !nilBefore {
		t.Fatal("httpServer should be nil before Start")
	}

	if err := s.Start(); err != nil {
		t.Fatalf("Start() error: %v", err)
	}

	s.serverMu.RLock()
	nilAfterStart := s.httpServer == nil
	s.serverMu.RUnlock()
	if nilAfterStart {
		t.Fatal("httpServer should be non-nil after Start")
	}

	if err := s.Stop(); err != nil {
		t.Fatalf("Stop() error: %v", err)
	}

	s.serverMu.RLock()
	nilAfterStop := s.httpServer == nil
	s.serverMu.RUnlock()
	if !nilAfterStop {
		t.Fatal("httpServer should be nil after Stop")
	}
}

func TestMCPServer_StartIdempotent(t *testing.T) {
	h := &stubHandler{}
	s := NewMCPServer("test", h, nil)

	_ = s.Start()
	_ = s.Start() // second call must be a no-op

	if got := int(h.listCalls.Load()); got != 1 {
		t.Errorf("ListTools called %d times, want 1 (Start must be idempotent)", got)
	}
	_ = s.Stop()
}

func TestMCPServer_Reset(t *testing.T) {
	h := &stubHandler{}
	s := NewMCPServer("test", h, nil)

	_ = s.Start()

	s.serverMu.RLock()
	notNil := s.httpServer != nil
	s.serverMu.RUnlock()
	if !notNil {
		t.Fatal("httpServer should be non-nil after Start")
	}

	s.Reset()

	s.serverMu.RLock()
	nilAfterReset := s.httpServer == nil
	s.serverMu.RUnlock()
	if !nilAfterReset {
		t.Fatal("httpServer should be nil after Reset")
	}

	// Next Start after Reset should list tools again.
	_ = s.Start()
	if got := int(h.listCalls.Load()); got != 2 {
		t.Errorf("ListTools called %d times after Reset+Start, want 2", got)
	}
	_ = s.Stop()
}

// TestMCPServer_ServeHTTP_PersistsAcrossRequests verifies that ServeHTTP does NOT
// shut down the inner server after each request (Fix 2 regression guard).
func TestMCPServer_ServeHTTP_PersistsAcrossRequests(t *testing.T) {
	h := &stubHandler{}
	s := NewMCPServer("test", h, nil)

	makeReq := func() {
		req := httptest.NewRequest(http.MethodPost, "/", nil)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
	}

	makeReq()

	s.serverMu.RLock()
	aliveAfterFirst := s.httpServer != nil
	s.serverMu.RUnlock()
	if !aliveAfterFirst {
		t.Fatal("httpServer must stay alive after first ServeHTTP (Fix 2)")
	}

	makeReq()

	s.serverMu.RLock()
	aliveAfterSecond := s.httpServer != nil
	s.serverMu.RUnlock()
	if !aliveAfterSecond {
		t.Fatal("httpServer must stay alive after second ServeHTTP")
	}

	// ListTools should be called exactly once — server reused, not rebuilt.
	if got := int(h.listCalls.Load()); got != 1 {
		t.Errorf("ListTools called %d times across 2 requests, want 1", got)
	}

	_ = s.Stop()
}

// TestMCPServer_NegotiatesStatelessCore verifies the upgraded gateway serves the
// 2026-07-28 stateless protocol (server/discover, per-request _meta) and still
// lists and calls tools. The client is the official Go SDK, so this also guards
// cross-SDK interop across the mcp-go v1.7.0 / go-sdk v1.9.0 upgrade.
func TestMCPServer_NegotiatesStatelessCore(t *testing.T) {
	h := &stubHandler{}
	s := NewMCPServer("test", h, nil)
	defer func() { _ = s.Stop() }()

	ts := httptest.NewServer(s)
	defer ts.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	client := sdk.NewClient(&sdk.Implementation{Name: "negotiation-test", Version: "1"}, nil)
	session, err := client.Connect(ctx, &sdk.StreamableClientTransport{Endpoint: ts.URL}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer session.Close()

	if got := session.InitializeResult().ProtocolVersion; got != "2026-07-28" {
		t.Fatalf("negotiated protocol version = %q, want 2026-07-28", got)
	}

	listed, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	if len(listed.Tools) != 1 || listed.Tools[0].Name != "stub_tool" {
		t.Fatalf("tools = %+v, want exactly stub_tool", listed.Tools)
	}

	result, err := session.CallTool(ctx, &sdk.CallToolParams{Name: "stub_tool", Arguments: map[string]any{}})
	if err != nil {
		t.Fatalf("call tool: %v", err)
	}
	if len(result.Content) == 0 {
		t.Fatal("tool call returned no content")
	}
}

// slowHandler's tool takes delay to answer, like an image upstream.
type slowHandler struct {
	stubHandler
	delay time.Duration
}

func (h *slowHandler) CallTool(ctx context.Context, _ string, _ map[string]any) (coretool.ToolResult, error) {
	select {
	case <-time.After(h.delay):
		return coretool.TextToolResult("done"), nil
	case <-ctx.Done():
		return coretool.ToolResult{}, ctx.Err()
	}
}

// TestMCPServer_SlowCallOutlivesClientIdleTimeout guards the "image tools fail
// at one minute" bug. Claude Code gives an MCP tool call 60 s and restarts that
// clock on each progress notification for the call. The client here does the
// same with a short idle limit; the tool answers well after it, so the call
// only survives if the endpoint sends progress while the tool runs.
func TestMCPServer_SlowCallOutlivesClientIdleTimeout(t *testing.T) {
	old := progressInterval
	progressInterval = 50 * time.Millisecond
	defer func() { progressInterval = old }()
	const idle = 300 * time.Millisecond

	s := NewMCPServer("test", &slowHandler{delay: 4 * idle}, nil)
	defer func() { _ = s.Stop() }()
	ts := httptest.NewServer(s)
	defer ts.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	idleTimer := time.AfterFunc(time.Hour, cancel)
	defer idleTimer.Stop()
	var progress atomic.Int32
	client := sdk.NewClient(&sdk.Implementation{Name: "idle-timeout-test", Version: "1"}, &sdk.ClientOptions{
		ProgressNotificationHandler: func(_ context.Context, req *sdk.ProgressNotificationClientRequest) {
			if req.Params.ProgressToken == "call-1" {
				progress.Add(1)
				idleTimer.Reset(idle)
			}
		},
	})
	session, err := client.Connect(ctx, &sdk.StreamableClientTransport{Endpoint: ts.URL}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer session.Close()

	params := &sdk.CallToolParams{Name: "stub_tool", Arguments: map[string]any{}}
	params.SetProgressToken("call-1")
	idleTimer.Reset(idle)
	result, err := session.CallTool(ctx, params)
	if err != nil {
		t.Fatalf("call cut off after the client's idle limit (progress notifications seen: %d): %v", progress.Load(), err)
	}
	if result.IsError || len(result.Content) == 0 {
		t.Fatalf("unexpected result: %+v", result)
	}
	if progress.Load() == 0 {
		t.Fatal("no progress notifications while the tool ran")
	}
}
