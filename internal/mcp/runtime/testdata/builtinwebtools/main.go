//go:build !windows

// Command builtinwebtools runs the real builtin web-tool stdio server
// (builtinserver.Serve). Runtime tests exec it as the mcp-builtin subprocess so
// that web-tool calls exercise the same path as production: a stdio subprocess
// whose env carries the DeepSeek/Serper selection, hitting a loopback fixture.
package main

import (
	"fmt"
	"os"

	builtinserver "github.com/tingly-dev/tingly-box/internal/mcp/builtin_server"
)

func main() {
	if err := builtinserver.Serve(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
