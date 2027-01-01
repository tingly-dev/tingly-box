package command

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	mcphubgithub "github.com/tingly-dev/tingly-box/mcphub/github"
)

// MCPGithubCmdKong starts the built-in GitHub MCP server (mcphub's gh-backed
// toolset) over stdio; the "github-builtin" source in
// internal/mcp/runtime/builtin_registry.go runs it. Like mcp-builtin it takes no
// *app.AppManager: it is a child of the running server and must not open the
// config directory's database.
type MCPGithubCmdKong struct{}

func (m *MCPGithubCmdKong) Run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return mcphubgithub.Serve(ctx)
}
