package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/loadbalance"
	mcptools "github.com/tingly-dev/tingly-box/internal/mcp/tools"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

type bearer struct{ token string }

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return http.DefaultTransport.RoundTrip(r)
}

func imageMCPTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x), G: uint8(y), B: 200, A: 255})
		}
	}
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

// TestImageMCPEndToEnd drives the Images source the way Claude Code does: an
// MCP client on /api/v1/mcp/default with the MCP token, through the gateway's
// image route (rule → provider → OpenAI-compatible upstream) and back.
func TestImageMCPEndToEnd(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // never the real ~/.tingly-box

	result := imageMCPTestPNG(t, 1536, 1024)
	var mu sync.Mutex
	var seen []string // "<path> <model>" per upstream request
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var model string
		switch {
		case strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/"):
			require.NoError(t, r.ParseMultipartForm(32<<20))
			model = r.FormValue("model")
			assert.NotEmpty(t, r.MultipartForm.File["image"], "edit carries the input image")
		default:
			var body map[string]any
			raw, _ := io.ReadAll(r.Body)
			require.NoError(t, json.Unmarshal(raw, &body))
			model, _ = body["model"].(string)
		}
		mu.Lock()
		seen = append(seen, r.URL.Path+" "+model)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"created": time.Now().Unix(),
			"data":    []map[string]any{{"b64_json": base64.StdEncoding.EncodeToString(result)}},
		})
	}))
	defer upstream.Close()

	configDir := t.TempDir()
	cfg, err := config.NewConfig(config.WithConfigDir(configDir))
	require.NoError(t, err)
	defer cfg.CloseStores()
	gateway := NewServer(cfg)
	t.Cleanup(gateway.Cancel())
	defer gateway.CloseVirtualModelServer()
	defer gateway.CloseMCPRuntime()

	require.NoError(t, cfg.AddProviderByName("fake-images", upstream.URL+"/v1", "sk-test"))
	var providerUUID string
	for _, p := range cfg.ListProviders() {
		if p.Name == "fake-images" {
			providerUUID = p.UUID
		}
	}
	require.NotEmpty(t, providerUUID)
	require.NoError(t, cfg.AddRule(typ.Rule{
		Scenario: typ.ScenarioImageGen, RequestModel: "test-image", Active: true,
		Services: []*loadbalance.Service{{Provider: providerUUID, Model: "gpt-image-1", Active: true, Weight: 1}},
	}))

	host := httptest.NewServer(gateway.GetRouter())
	defer host.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	connect := func() *sdkmcp.ClientSession {
		t.Helper()
		client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "image-mcp-e2e", Version: "1"}, nil)
		session, err := client.Connect(ctx, &sdkmcp.StreamableClientTransport{
			Endpoint:   host.URL + "/api/v1/mcp/default",
			HTTPClient: &http.Client{Transport: bearer{token: cfg.GetMCPToken()}},
		}, nil)
		require.NoError(t, err)
		return session
	}
	toolNames := func(session *sdkmcp.ClientSession) []string {
		t.Helper()
		listed, err := session.ListTools(ctx, nil)
		require.NoError(t, err)
		var names []string
		for _, tool := range listed.Tools {
			names = append(names, tool.Name)
		}
		return names
	}

	// Until the user switches the source on, no agent sees the tools, even
	// with an image rule set up.
	before := connect()
	assert.NotContains(t, toolNames(before), "images__image_generate")
	assert.NotContains(t, toolNames(before), "images__image_edit")
	res, err := before.CallTool(ctx, &sdkmcp.CallToolParams{Name: "images__image_generate", Arguments: map[string]any{"prompt": "a fox"}})
	require.True(t, err != nil || res.IsError, "an off source can't be called by name either")
	before.Close()

	// The source is seeded off.
	found := false
	for _, src := range cfg.GetMCPRuntimeConfig().Sources {
		if src.ID == mcptools.BuiltinImagesSourceID {
			found = true
			assert.False(t, typ.IsMCPSourceEnabled(src), "off by default")
			assert.Equal(t, "builtin", src.Origin)
		}
	}
	require.True(t, found, "RegisterBuiltinTools seeds the images source")

	// Switch it on the way the MCP Tools page does (PATCH the source with the
	// user token), which also makes the endpoint rebuild its tool list.
	patch, err := http.NewRequestWithContext(ctx, http.MethodPatch, host.URL+"/api/v1/mcp/sources/"+mcptools.BuiltinImagesSourceID,
		strings.NewReader(`{"id":"images","enabled":true}`))
	require.NoError(t, err)
	patch.Header.Set("Content-Type", "application/json")
	patch.Header.Set("Authorization", "Bearer "+cfg.GetUserToken())
	patchRes, err := http.DefaultClient.Do(patch)
	require.NoError(t, err)
	patchBody, _ := io.ReadAll(patchRes.Body)
	patchRes.Body.Close()
	require.Equal(t, http.StatusOK, patchRes.StatusCode, string(patchBody))

	// Switched on: a new connection sees both tools.
	session := connect()
	defer session.Close()
	names := toolNames(session)
	assert.Contains(t, names, "images__image_generate")
	assert.Contains(t, names, "images__image_edit")

	callTool := func(name string, args map[string]any) *sdkmcp.CallToolResult {
		t.Helper()
		res, err := session.CallTool(ctx, &sdkmcp.CallToolParams{Name: name, Arguments: args})
		require.NoError(t, err)
		return res
	}
	textOf := func(res *sdkmcp.CallToolResult) string {
		var parts []string
		for _, c := range res.Content {
			if tc, ok := c.(*sdkmcp.TextContent); ok {
				parts = append(parts, tc.Text)
			}
		}
		return strings.Join(parts, "\n")
	}

	// A wrong model costs nothing and names the right one.
	res = callTool("images__image_generate", map[string]any{"prompt": "a fox", "model": "nope"})
	require.True(t, res.IsError)
	assert.Contains(t, textOf(res), "- test-image (fake-images)")
	assert.Empty(t, seen)

	// Generate with no model (the only rule), into an explicit output file.
	work := t.TempDir()
	out := filepath.Join(work, "fox.png")
	res = callTool("images__image_generate", map[string]any{"prompt": "a fox", "output": out})
	require.False(t, res.IsError, textOf(res))
	got, err := os.ReadFile(out)
	require.NoError(t, err)
	assert.Equal(t, result, got)
	var preview *sdkmcp.ImageContent
	for _, c := range res.Content {
		if ic, ok := c.(*sdkmcp.ImageContent); ok {
			preview = ic
		}
	}
	require.NotNil(t, preview, "the model gets a preview")
	cfgPrev, _, err := image.DecodeConfig(bytes.NewReader(preview.Data))
	require.NoError(t, err)
	assert.Equal(t, 1024, cfgPrev.Width)
	assert.Contains(t, textOf(res), out)
	assert.Contains(t, textOf(res), "1536x1024")

	// Tingly Box's own copy lands in its image folder with the MCP marker.
	copies, err := filepath.Glob(filepath.Join(configDir, "image", "*", "*.png"))
	require.NoError(t, err)
	require.Len(t, copies, 1)
	assert.Contains(t, textOf(res), copies[0])
	sidecar, err := os.ReadFile(strings.TrimSuffix(copies[0], ".png") + ".txt")
	require.NoError(t, err)
	assert.Contains(t, string(sidecar), "Source: mcp")

	// Edit the file just made, by its absolute path.
	res = callTool("images__image_edit", map[string]any{"prompt": "add a hat", "images": []string{out}, "preview": false})
	require.False(t, res.IsError, textOf(res))
	for _, c := range res.Content {
		_, isImage := c.(*sdkmcp.ImageContent)
		assert.False(t, isImage, "preview: false returns no image")
	}
	mu.Lock()
	assert.Equal(t, []string{"/v1/images/generations gpt-image-1", "/v1/images/edits gpt-image-1"}, seen)
	mu.Unlock()

	// A relative path is refused before anything is sent.
	res = callTool("images__image_edit", map[string]any{"prompt": "x", "images": []string{"fox.png"}})
	require.True(t, res.IsError)
	assert.Contains(t, textOf(res), "not an absolute path")
}
