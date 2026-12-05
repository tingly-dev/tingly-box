package protocoltest

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/internal/mcp/runtime"
	mcptools "github.com/tingly-dev/tingly-box/internal/mcp/tools"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// TestRealClaudeWebSearch drives the installed `claude` CLI through the gateway
// to read what it shows for a web search. It needs TB_REAL_CLAUDE=1 and writes
// the CLI's stream-json to TB_REAL_CLAUDE_OUT.
func TestRealClaudeWebSearch(t *testing.T) {
	if os.Getenv("TB_REAL_CLAUDE") != "1" {
		t.Skip("set TB_REAL_CLAUDE=1 to run the real claude CLI against the gateway")
	}
	claude, err := exec.LookPath("claude")
	require.NoError(t, err)
	t.Setenv("SERPER_API_KEY", "")
	selected, key := mcptools.BuiltinWebSearchToolName, "fixture-key-not-a-secret"
	if os.Getenv("TB_REAL_CLAUDE_UNSERVED") == "1" {
		selected, key = "", ""
	}
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"searchParameters":{"q":"x"},"organic":[{"title":"fixture-title","link":"https://example.test/page","snippet":"fixture-snippet"},{"title":"second","link":"https://example.test/two","snippet":"two"}]}`)
	}))
	t.Cleanup(fixture.Close)
	searchTool := mcptools.BuiltinWebSearchToolName
	cfg := &typ.MCPRuntimeConfig{Sources: []typ.MCPSourceConfig{
		{ID: mcptools.BuiltinWebtoolsSourceID, Enabled: typ.BoolPtr(false)},
		{ID: mcptools.ServerWebtoolsSourceID, Enabled: typ.BoolPtr(false), Tools: []string{searchTool},
			Env:          map[string]string{"SERPER_API_KEY": key, "WEB_SEARCH_BACKEND": "serper", "WEB_FETCH_BACKEND": "jina", webtoolsFixtureEnv: fixture.URL},
			ToolPolicies: map[string]typ.MCPToolPolicy{searchTool: {Enabled: typ.BoolPtr(true)}}},
	}}
	env := NewTestEnv(t, func(c *testEnvConfig) { c.mcpConfig = cfg })
	wire := runtime.NormalizeToolName(mcptools.ServerWebtoolsSourceID, searchTool)

	decide := func(request []byte) (call string) {
		if bytes.Contains(request, []byte(`"role":"tool"`)) {
			return ""
		}
		if bytes.Contains(request, []byte(`"name":"Bash"`)) { // the main conversation
			return "WebSearch"
		}
		// Claude Code's search sub-request: only the native web_search is sent.
		if selected != "" && bytes.Contains(request, []byte(`"name":"`+wire+`"`)) {
			return wire
		}
		if bytes.Contains(request, []byte(`"name":"web_search"`)) {
			return "web_search"
		}
		return ""
	}
	fix := func(call string, body string) string {
		body = strings.ReplaceAll(body, OwnedToolWireName, call)
		body = strings.ReplaceAll(body, `{"q":"x"}`, `{"query":"gateway-query"}`)
		return strings.ReplaceAll(body, `{\"q\":\"x\"}`, `{\"query\":\"gateway-query\"}`)
	}
	input := func(request []byte) []byte {
		if decide(request) != "" {
			return []byte(OwnedToolWireName)
		}
		return []byte("x")
	}
	scenario := OwnedToolScenario()
	scenario.Name = "real_claude_search"
	for format, builder := range scenario.MockResponses {
		original := builder
		builder.NonStreamFor = func(request []byte) (int, []byte) {
			code, body := original.NonStreamFor(input(request))
			return code, []byte(fix(decide(request), string(body)))
		}
		builder.StreamFor = func(request []byte) []string {
			events := append([]string(nil), original.StreamFor(input(request))...)
			c := decide(request)
			for i := range events {
				events[i] = fix(c, events[i])
			}
			return events
		}
		scenario.MockResponses[format] = builder
	}
	model := env.SetupRouteWithFlags(protocol.TypeAnthropicBeta, protocol.TypeOpenAIChat, scenario, typ.RuleFlags{WebTool: selected})

	target, _ := url.Parse(env.GatewayURL())
	var tee []string
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.ModifyResponse = func(resp *http.Response) error {
		if resp.Request.Method == http.MethodPost {
			reqBody, _ := resp.Request.GetBody()
			rb, _ := io.ReadAll(reqBody)
			body, _ := io.ReadAll(resp.Body)
			resp.Body = io.NopCloser(bytes.NewReader(body))
			tee = append(tee, "REQ "+string(rb)+"\nRESP "+string(body))
		}
		return nil
	}
	proxy.Director = func(r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(b))
		r.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(b)), nil }
		r.URL.Scheme, r.URL.Host, r.Host = target.Scheme, target.Host, target.Host
	}
	front := httptest.NewServer(proxy)
	defer front.Close()
	defer func() {
		if dst := os.Getenv("TB_REAL_CLAUDE_TEE"); dst != "" {
			_ = os.WriteFile(dst, []byte(strings.Join(tee, "\n=====\n")), 0o644)
		}
	}()
	home := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, claude, "-p", "search the web for gateway-query", "--output-format", "stream-json", "--verbose",
		"--allowedTools", "WebSearch", "--permission-mode", "bypassPermissions", "--model", model)
	cmd.Dir = home
	cmd.Env = append(os.Environ(),
		"HOME="+home, "CLAUDE_CONFIG_DIR="+filepath.Join(home, ".claude"),
		"ANTHROPIC_BASE_URL="+front.URL+"/tingly/anthropic",
		"ANTHROPIC_API_KEY="+env.ModelToken(), "ANTHROPIC_AUTH_TOKEN=",
		"ANTHROPIC_MODEL="+model, "ANTHROPIC_SMALL_FAST_MODEL="+model, "ANTHROPIC_DEFAULT_HAIKU_MODEL="+model,
		"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1", "DISABLE_AUTOUPDATER=1", "ENABLE_TOOL_SEARCH=false")
	out, err := cmd.CombinedOutput()
	if dst := os.Getenv("TB_REAL_CLAUDE_OUT"); dst != "" {
		_ = os.WriteFile(dst, out, 0o644)
	}
	t.Logf("claude exit err=%v\n%s", err, out)
}
