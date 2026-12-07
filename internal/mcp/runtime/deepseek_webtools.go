package runtime

import (
	"fmt"

	mcptools "github.com/tingly-dev/tingly-box/internal/mcp/tools"
	"github.com/tingly-dev/tingly-box/internal/webtools/deepseek"
	"github.com/tingly-dev/tingly-box/internal/webtools/webproxy"
)

// This file resolves the DeepSeek backend for the /v1/tools/{search,fetch}
// direct HTTP passthrough — a raw JSON proxy, not a tool call. Tool-call
// execution is uniform: every web-tool backend (DeepSeek, Serper, Jina) runs in
// the mcp-builtin stdio subprocess via internal/webtools, exactly like the
// others; the runtime does not special-case DeepSeek.

// DeepSeekServerService resolves the same enabled source and direct token used by
// gateway-injected tools. Direct endpoints must not bypass these choices.
func (r *Runtime) DeepSeekServerService(toolName string) (*deepseek.Service, error) {
	if r == nil || !r.IsBuiltinServerToolAvailable(mcptools.ServerWebtoolsSourceID, toolName) {
		return nil, fmt.Errorf("Server Tool is disabled or not configured")
	}
	cfg := r.GetConfig()
	if cfg != nil {
		for _, source := range cfg.Sources {
			if source.ID != mcptools.ServerWebtoolsSourceID {
				continue
			}
			backend, err := r.webBackend(source, toolName)
			if err != nil || backend != "deepseek" {
				break
			}
			env := r.WebToolEnv(source)
			service := deepseek.FromEnv(env)
			if !service.Available() {
				break
			}
			// The passthrough is web-tool traffic too: same proxy.
			transport, err := webproxy.Transport(env)
			if err != nil {
				return nil, err
			}
			service.Transport = transport
			return service, nil
		}
	}
	return nil, fmt.Errorf("enter a DeepSeek token for this Server Tool in the web tool settings")
}
