package local

import (
	"context"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"github.com/sirupsen/logrus"
)

// progressInterval is how often a running tool call reports progress. Claude
// Code gives an MCP tool call 60 s and restarts that clock on every progress
// notification for it, so anything well under 60 s keeps a long call (an
// image tool needs 30-120 s) alive until the tool's own timeout.
var progressInterval = 20 * time.Second

// keepAlive sends a progress notification every progressInterval until the
// returned stop is called. It does nothing when the caller sent no progress
// token: that client did not ask for progress.
func keepAlive(ctx context.Context, req mcp.CallToolRequest) (stop func()) {
	if req.Params.Meta == nil || req.Params.Meta.ProgressToken == nil {
		return func() {}
	}
	srv := server.ServerFromContext(ctx)
	if srv == nil {
		return func() {}
	}
	token := req.Params.Meta.ProgressToken
	done := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		ticker := time.NewTicker(progressInterval)
		defer ticker.Stop()
		for n := 1; ; n++ {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				msg := "still running"
				if err := srv.SendProgressNotificationToClient(ctx, mcp.NewProgressNotification(token, float64(n), nil, &msg)); err != nil {
					logrus.Debugf("mcp local: progress notification: %v", err)
				}
			}
		}
	}()
	// Wait for the sender so no notification follows the result.
	return func() { close(done); <-finished }
}
