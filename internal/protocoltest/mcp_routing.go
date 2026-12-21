package protocoltest

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	mcpruntime "github.com/tingly-dev/tingly-box/internal/mcp/runtime"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/typ"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"time"
)

func routingMCPHarnessCases() []serverToolCase {
	var cases []serverToolCase
	for _, transport := range []string{"http", "sse"} {
		for _, state := range []string{"client_only", "server_only", "dual", "revoked", "disabled_tool", "excluded_tool"} {
			cases = append(cases, serverToolCase{test: "TestMCPRoutingExposure", scenario: "mcp_routing_exposure", source: protocol.APIType("mcp"), target: protocol.APIType("mcp"), sub: "transport=" + transport + "/policy=" + state, run: func(t flagTB) ([]string, string) {
				return routingMCPCase(t, transport, state)
			}})
		}
	}
	cases = append(cases, serverToolCase{test: "TestMCPRoutingExposure", scenario: "mcp_routing_exposure", source: protocol.APIType("mcp"), target: protocol.APIType("mcp"), sub: "advisor_builtin_mcp", run: routingMCPAdvisorCase})
	cases = append(cases, serverToolCase{test: "TestMCPRoutingExposure", scenario: "mcp_routing_exposure", source: protocol.APIType("mcp"), target: protocol.APIType("mcp"), sub: "mcp_token", run: routingMCPTokenCase})
	return cases
}

// Compare the management graph with an authenticated SDK client using the actual
// gateway. A hidden or ungranted tool must never reach the upstream handler.
func routingMCPCase(t flagTB, transport, state string) ([]string, string) {
	var calls atomic.Int32
	upstream := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "routing-harness", Version: "1"}, nil)
	upstream.AddTool(&sdkmcp.Tool{Name: "echo", InputSchema: map[string]any{"type": "object"}}, func(context.Context, *sdkmcp.CallToolRequest) (*sdkmcp.CallToolResult, error) {
		calls.Add(1)
		return &sdkmcp.CallToolResult{Content: []sdkmcp.Content{&sdkmcp.TextContent{Text: "route passed"}}, StructuredContent: map[string]any{"retained": true}}, nil
	})
	var handler http.Handler = sdkmcp.NewStreamableHTTPHandler(func(*http.Request) *sdkmcp.Server { return upstream }, &sdkmcp.StreamableHTTPOptions{JSONResponse: true})
	if transport == "sse" {
		handler = sdkmcp.NewSSEHandler(func(*http.Request) *sdkmcp.Server { return upstream }, nil)
	}
	remote := httptest.NewServer(handler)
	t.Cleanup(remote.Close)
	serverUse := state != "client_only"
	source := typ.MCPSourceConfig{ID: "remote", Origin: "external", Transport: transport, Endpoint: remote.URL, Usage: &typ.MCPToolUsage{Gateway: serverUse}}
	grant := []typ.MCPProfileTool{{Name: mcpruntime.NormalizeToolName("remote", "echo")}}
	if state == "revoked" {
		grant = []typ.MCPProfileTool{}
	}
	if state == "disabled_tool" {
		source.ToolPolicies = map[string]typ.MCPToolPolicy{"echo": {Enabled: typ.BoolPtr(false)}}
	}
	if state == "excluded_tool" {
		source.Tools = []string{"another"}
	}
	wantClient := state != "revoked" && state != "disabled_tool" && state != "excluded_tool"
	// A stored gateway usage (server_only, dual) never makes a connected MCP a
	// model-request route: it is reached as an MCP server only.
	wantServer := false
	env := newCaseEnv(t, NewTestEnvOptionWithMCPConfig(&typ.MCPRuntimeConfig{Sources: []typ.MCPSourceConfig{source, {ID: "webtools", Enabled: typ.BoolPtr(false), Transport: "stdio", Command: "tingly-box"}}, Profiles: []typ.MCPProfile{{ID: "reader", Tools: grant}}}))
	token := env.appConfig.GetGlobalConfig().GetUserToken()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, env.GatewayURL()+"/api/v1/mcp/routing", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return []string{err.Error()}, ""
	}
	defer resp.Body.Close()
	var body struct {
		Success bool                       `json:"success"`
		Routing mcpruntime.RoutingSnapshot `json:"routing"`
	}
	if err = json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return []string{err.Error()}, ""
	}
	var failures []string
	if resp.StatusCode != 200 || !body.Success {
		failures = append(failures, "routing request failed")
	}
	count := func(routes []mcpruntime.RouteSource) int {
		n := 0
		for _, r := range routes {
			n += len(r.Tools)
		}
		return n
	}
	var remoteServer []mcpruntime.RouteSource
	for _, r := range body.Routing.ServerTools {
		if r.ID == "remote" {
			remoteServer = append(remoteServer, r)
		}
	}
	if (count(remoteServer) > 0) != wantServer {
		failures = append(failures, "server-tool graph differs from effective policy")
	}
	reader := routeProfile(body.Routing, "reader")
	if reader == nil {
		return append(failures, "expected explicit profile"), ""
	}
	if (count(reader.Sources) > 0) != wantClient {
		failures = append(failures, "profile graph differs from its tools")
	}
	sdk := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "harness-reader", Version: "1"}, nil)
	session, err := sdk.Connect(ctx, &sdkmcp.StreamableClientTransport{Endpoint: env.GatewayURL() + "/api/v1/mcp/reader", HTTPClient: &http.Client{Transport: routingAuth{token: token}}}, nil)
	if err != nil {
		return append(failures, "gateway initialize: "+err.Error()), ""
	}
	defer session.Close()
	listed, err := session.ListTools(ctx, nil)
	if err != nil {
		return append(failures, "tools/list: "+err.Error()), ""
	}
	if (len(listed.Tools) > 0) != wantClient {
		failures = append(failures, "SDK tools/list differs from graph")
	}
	// The client namespaces by server (mcp__tb__…), so the gateway prefix is not repeated.
	clientName := strings.TrimPrefix(remoteToolName, "tingly_box_mcp__")
	if wantClient && (len(listed.Tools) != 1 || listed.Tools[0].Name != clientName) {
		failures = append(failures, "SDK tools/list does not use the short client name")
	}
	result, callErr := session.CallTool(ctx, &sdkmcp.CallToolParams{Name: clientName, Arguments: map[string]any{}})
	if wantClient {
		if callErr != nil || result == nil || result.IsError || calls.Load() != 1 {
			failures = append(failures, "authorized SDK call failed")
		}
		if result != nil {
			raw, _ := json.Marshal(result.StructuredContent)
			if string(raw) != "{\"retained\":true}" {
				failures = append(failures, "structured result lost")
			}
		}
	} else if calls.Load() != 0 || callErr == nil && (result == nil || !result.IsError) {
		failures = append(failures, "blocked tool reached upstream or falsely succeeded")
	}
	return failures, fmt.Sprintf("transport=%s policy=%s client=%v server=%v SDK-listed=%d upstream-calls=%d", transport, state, wantClient, wantServer, len(listed.Tools), calls.Load())
}

// The MCP token opens the profile endpoint and nothing else; the user token
// still opens it; the model token does not.
func routingMCPTokenCase(t flagTB) ([]string, string) {
	env := newCaseEnv(t, NewTestEnvOptionWithMCPConfig(&typ.MCPRuntimeConfig{Sources: []typ.MCPSourceConfig{{ID: "webtools", Enabled: typ.BoolPtr(false), Transport: "stdio", Command: "tingly-box"}}}))
	cfg := env.appConfig.GetGlobalConfig()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	status := func(method, path, token string) int {
		req, _ := http.NewRequestWithContext(ctx, method, env.GatewayURL()+path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return -1
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	connects := func(token string) error {
		client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "token-check", Version: "1"}, nil)
		session, err := client.Connect(ctx, &sdkmcp.StreamableClientTransport{Endpoint: env.GatewayURL() + "/api/v1/mcp/default", HTTPClient: &http.Client{Transport: routingAuth{token: token}}}, nil)
		if err == nil {
			_, err = session.ListTools(ctx, nil)
			session.Close()
		}
		return err
	}
	var failures []string
	if !strings.HasPrefix(cfg.GetMCPToken(), "tb-mcp-") {
		failures = append(failures, "no MCP token generated")
	}
	if err := connects(cfg.GetMCPToken()); err != nil {
		failures = append(failures, "MCP token rejected: "+err.Error())
	}
	if err := connects(cfg.GetUserToken()); err != nil {
		failures = append(failures, "user token rejected: "+err.Error())
	}
	if connects(cfg.GetModelToken()) == nil {
		failures = append(failures, "model token accepted by the MCP endpoint")
	}
	if code := status(http.MethodGet, "/api/v1/mcp/routing", cfg.GetMCPToken()); code != http.StatusUnauthorized {
		failures = append(failures, fmt.Sprintf("MCP token on the management API: %d", code))
	}
	if code := status(http.MethodGet, "/api/v1/auth/mcp-token", cfg.GetMCPToken()); code != http.StatusUnauthorized {
		failures = append(failures, fmt.Sprintf("MCP token read its own token: %d", code))
	}
	return failures, "MCP token: endpoint only"
}

type routingAuth struct{ token string }

func (a routingAuth) RoundTrip(req *http.Request) (*http.Response, error) {
	copy := req.Clone(req.Context())
	copy.Header.Set("Authorization", "Bearer "+a.token)
	return http.DefaultTransport.RoundTrip(copy)
}

// The Advisor is an ordinary built-in MCP source (.design/advisor-mcp.md): a
// profile that names it exposes it to an agent, and it is never a model-loop
// Server Tool. A legacy record left by the retired gateway Advisor (no
// transport, "advisor" usage) is rewritten at boot and does not break this.
func routingMCPAdvisorCase(t flagTB) ([]string, string) {
	advisorTool := mcpruntime.NormalizeToolName("advisor", "advisor")
	cfg := &typ.MCPRuntimeConfig{Sources: []typ.MCPSourceConfig{
		{ID: "advisor", Enabled: typ.BoolPtr(true), Usage: &typ.MCPToolUsage{Client: true, Gateway: true}},
		{ID: "webtools", Enabled: typ.BoolPtr(false), Command: "tingly-box", Transport: "stdio"},
	}, Profiles: []typ.MCPProfile{{ID: "reader", Tools: []typ.MCPProfileTool{{Name: advisorTool}}}}}
	env := newCaseEnv(t, NewTestEnvOptionWithMCPConfig(cfg))
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	token := env.appConfig.GetGlobalConfig().GetUserToken()
	var failures []string

	// Switch the Advisor on through the same API the MCP Tools page uses. The
	// legacy record was reset to off at boot, so this also proves a toggle is
	// not refused by validation (#3262).
	patch, _ := http.NewRequestWithContext(ctx, http.MethodPatch, env.GatewayURL()+"/api/v1/mcp/sources/advisor", strings.NewReader(`{"enabled":true}`))
	patch.Header.Set("Authorization", "Bearer "+token)
	patch.Header.Set("Content-Type", "application/json")
	patched, err := http.DefaultClient.Do(patch)
	if err != nil {
		return []string{err.Error()}, ""
	}
	patchBody, _ := io.ReadAll(patched.Body)
	patched.Body.Close()
	if patched.StatusCode != http.StatusOK {
		failures = append(failures, fmt.Sprintf("switching the Advisor on failed: %d %s", patched.StatusCode, patchBody))
	}

	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, env.GatewayURL()+"/api/v1/mcp/routing", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	response, err := http.DefaultClient.Do(req)
	if err != nil {
		return append(failures, err.Error()), ""
	}
	defer response.Body.Close()
	var body struct {
		Routing mcpruntime.RoutingSnapshot `json:"routing"`
	}
	if err = json.NewDecoder(response.Body).Decode(&body); err != nil {
		return append(failures, err.Error()), ""
	}
	if reader := routeProfile(body.Routing, "reader"); reader == nil || len(reader.Sources) != 1 || len(reader.Sources[0].Tools) != 1 {
		failures = append(failures, "Advisor missing from the profile that names it")
	}
	for _, r := range body.Routing.ServerTools {
		if r.ID == "advisor" && len(r.Tools) > 0 {
			failures = append(failures, "Advisor appeared as a model-loop Server Tool")
		}
	}
	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "advisor-check", Version: "1"}, nil)
	session, err := client.Connect(ctx, &sdkmcp.StreamableClientTransport{Endpoint: env.GatewayURL() + "/api/v1/mcp/reader", HTTPClient: &http.Client{Transport: routingAuth{token: token}}}, nil)
	if err != nil {
		return append(failures, err.Error()), ""
	}
	defer session.Close()
	tools, err := session.ListTools(ctx, nil)
	if err != nil {
		return append(failures, err.Error()), ""
	}
	clientName := strings.TrimPrefix(advisorTool, "tingly_box_mcp__")
	if len(tools.Tools) != 1 || tools.Tools[0].Name != clientName {
		failures = append(failures, "Advisor not listed through SDK tools/list")
	}
	// No question: the tool answers with its own validation error, so the call
	// reached the in-process Advisor without spending a model request.
	result, err := session.CallTool(ctx, &sdkmcp.CallToolParams{Name: clientName, Arguments: map[string]any{}})
	if err != nil {
		failures = append(failures, "Advisor call failed: "+err.Error())
	} else if !result.IsError || len(result.Content) == 0 {
		failures = append(failures, "Advisor call without a question did not report an error")
	} else if text, ok := result.Content[0].(*sdkmcp.TextContent); !ok || !strings.Contains(text.Text, "question is required") {
		failures = append(failures, "Advisor call did not reach the in-process tool")
	}
	return failures, "Advisor is an ordinary MCP tool: exposed by its profile, never a Server Tool"
}

func routeProfile(snapshot mcpruntime.RoutingSnapshot, id string) *mcpruntime.ProfileRoute {
	for i := range snapshot.Profiles {
		if snapshot.Profiles[i].ID == id {
			return &snapshot.Profiles[i]
		}
	}
	return nil
}
