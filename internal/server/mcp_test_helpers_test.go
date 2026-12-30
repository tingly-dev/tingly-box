package server

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/internal/client"
	serverconfig "github.com/tingly-dev/tingly-box/internal/config"
	mcpruntime "github.com/tingly-dev/tingly-box/internal/mcp/runtime"
	"github.com/tingly-dev/tingly-box/internal/protocolserver"
	"github.com/tingly-dev/tingly-box/internal/protocolserver/servertool"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

func writeSSEEvent(w http.ResponseWriter, eventType, data string) {
	fmt.Fprintf(w, "event: %s\ndata: %s\n\n", eventType, data)
}

func newMCPEnabledTestServer(t *testing.T, cfg *typ.MCPRuntimeConfig) *Server {
	t.Helper()

	cp := client.NewClientPool()
	rt := mcpruntime.NewRuntime(func() *typ.MCPRuntimeConfig { return cfg })
	require.NotNil(t, rt)
	rt.SetClientPool(cp)

	conf, err := serverconfig.NewConfig(serverconfig.WithConfigDir(t.TempDir()))
	require.NoError(t, err)

	t.Cleanup(func() { rt.Close() })

	server := &Server{
		clientPool: cp,
		mcpRuntime: rt,
		config:     conf,
	}
	server.aiHandler = protocolserver.NewHandler(protocolserver.ProtocolHandlerDeps{
		Config:                conf,
		ClientPool:            cp,
		MCPRuntime:            rt,
		GetServertoolPipeline: func() *servertool.Pipeline { return server.servertoolPipeline },
	})
	// GetServertoolPipeline reads server.servertoolPipeline fresh on each
	// call via closure, so the order relative to aiHandler does not matter.
	server.registerServertoolPipeline()
	return server
}
