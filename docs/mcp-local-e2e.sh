#!/usr/bin/env bash
(
set -euo pipefail
lab=$(mktemp -d "${TMPDIR:?set TMPDIR to a writable directory}/mcp.XXXXXXXX")
trap 'rm -rf -- "$lab"' EXIT
mkdir "$lab/home" "$lab/script"
export GOCACHE=${GOCACHE:-$(GOENV=off go env GOCACHE)}
export GOMODCACHE=${GOMODCACHE:-$(GOENV=off go env GOMODCACHE)}
export SDK_ROOT=${SDK_ROOT:-$PWD/libs}
python3 -I - "$lab" <<'PY'
import json, os, pathlib, re, sys
P = pathlib.Path
lab = P(sys.argv[1]).resolve()
work = re.sub(r'(?m)^\t\.(.*)$', lambda m: '\t' + str(P.cwd()) + m[1], P('go.work').read_text())
for mod, name in [('github.com/anthropics/anthropic-sdk-go','anthropic-sdk-go'),
                  ('github.com/openai/openai-go/v4','openai-go'), ('google.golang.org/genai','go-genai')]:
    sdk = (P(os.environ['SDK_ROOT']) / name).resolve()
    if not (sdk / 'go.mod').is_file(): sys.exit(f'Missing SDK: {sdk}')
    work += f'\nreplace {mod} => "{sdk}"\n'
(lab/'go.work').write_text(work)
virtual = P.cwd()/'internal/server/mcp_manual_test.go'
assert not virtual.exists()
(lab/'overlay.json').write_text(json.dumps({'Replace': {str(virtual): str(lab/'script/manual_test.go')}}))
PY
cat > "$lab/script/manual_test.go" <<'GO'
package server
import (
    "context"
    "encoding/json"
    "net"
    "net/http"
    "net/http/httptest"
    "strings"
    "sync/atomic"
    "testing"
    "github.com/gin-gonic/gin"
    sdk "github.com/modelcontextprotocol/go-sdk/mcp"
    "github.com/stretchr/testify/require"
    "github.com/tingly-dev/tingly-box/internal/config"
    rt "github.com/tingly-dev/tingly-box/internal/mcp/runtime"
    "github.com/tingly-dev/tingly-box/internal/middleware"
    "github.com/tingly-dev/tingly-box/internal/server/module/mcp"
    "github.com/tingly-dev/tingly-box/internal/typ"
)
func TestMCPManualLoopback(t *testing.T) {
    const admin, old = "fictional-admin", "tb-mcp-fictional"
    cfg, err := config.NewConfig(config.WithConfigDir(t.TempDir()))
    require.NoError(t, err)
    require.NoError(t, cfg.SetUserToken(admin))
    require.NoError(t, cfg.SetMCPToken(old))
    require.NoError(t, cfg.SetToolConfig(config.ToolTypeMCPRuntime, &typ.MCPRuntimeConfig{Sources: []typ.MCPSourceConfig{}}))
    var calls atomic.Int32
    mock := sdk.NewServer(&sdk.Implementation{Name:"fixture", Version:"1"}, nil)
    mock.AddTool(&sdk.Tool{Name:"echo", InputSchema:map[string]any{"type":"object"}},
        func(context.Context,*sdk.CallToolRequest)(*sdk.CallToolResult,error){
            calls.Add(1)
            return &sdk.CallToolResult{Content:[]sdk.Content{&sdk.TextContent{Text:"fixture-ok"}}},nil
        })
    up := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request)*sdk.Server{return mock},
        &sdk.StreamableHTTPOptions{JSONResponse:true}))
    defer up.Close()
    runtime := rt.NewRuntime(cfg.GetMCPRuntimeConfig)
    defer runtime.Close()
    h := mcp.NewHandler(cfg, runtime)
    transport := h.GetTransportHandler()
    defer transport.ResetAll()
    s := &Server{config:cfg}
    auth := middleware.NewAuthMiddleware(cfg,nil,nil,nil)
    user := auth.UserAuthMiddleware()
    r := gin.New()
    a := r.Group("/api/v1",user)
    a.GET("/auth/mcp-token",s.GetMCPToken)
    a.POST("/auth/mcp-token/reset",s.ResetMCPToken)
    a.POST("/mcp/sources",h.CreateSource)
    a.GET("/mcp/catalog",h.GetCatalog)
    a.GET("/mcp/profiles",h.ListProfiles)
    a.PUT("/mcp/profiles/:profile_id",h.SaveProfile)
    a.DELETE("/mcp/profiles/:profile_id",h.DeleteProfile)
    a.POST("/mcp/profiles/:profile_id/probe",h.ProbeClient)
    for _, method := range []string{"GET","POST","DELETE"} {
        r.Handle(method,"/api/v1/mcp/:client_name",auth.MCPAuthMiddleware(user),transport.HandleMCP)
    }
    gw := httptest.NewServer(r)
    defer gw.Close()
    require.NoError(t,cfg.SetServerPort(gw.Listener.Addr().(*net.TCPAddr).Port))
    request := func(method,path,key,body string, status int) map[string]any {
        t.Helper()
        req,err := http.NewRequest(method,gw.URL+"/api/v1"+path,strings.NewReader(body))
        require.NoError(t,err)
        req.Header.Set("Content-Type","application/json")
        req.Header.Set("Authorization","Bearer "+key)
        res,err := gw.Client().Do(req)
        require.NoError(t,err)
        defer res.Body.Close()
        t.Log(method,path,res.StatusCode)
        require.Equal(t,status,res.StatusCode)
        if status >= 400 { return nil }
        var out map[string]any
        require.NoError(t,json.NewDecoder(res.Body).Decode(&out))
        require.Equal(t,true,out["success"],out["error"])
        return out
    }
    const profiles, reader, token = "/mcp/profiles", "/mcp/profiles/reader", "/auth/mcp-token"
    require.True(t,request("GET",token,admin,"",200)["data"].(map[string]any)["token"] == old)
    request("GET",profiles,old,"",401)
    request("POST","/mcp/sources",admin,`{"id":"remote","origin":"external","transport":"http","endpoint":"`+up.URL+`"}`,201)
    sources := request("GET","/mcp/catalog",admin,"",200)["sources"].([]any)
    tools := sources[0].(map[string]any)["tools"].([]any)
    require.Equal(t,"tingly_box_mcp__remote__echo",tools[0].(map[string]any)["normalized_name"])
    const empty = `{"id":"reader","tools":[]}`
    request("PUT",reader,admin,empty,200)
    rows := request("GET",profiles,admin,"",200)["profiles"].([]any)
    require.Len(t,rows,2)
    require.Equal(t,"default",rows[0].(map[string]any)["id"])
    require.Equal(t,"reader",rows[1].(map[string]any)["id"])
    probe := func(id string,want []any){
        t.Helper()
        got := request("POST",profiles+"/"+id+"/probe",admin,"{}",200)
        require.Equal(t,"/api/v1/mcp/"+id,got["endpoint"])
        require.Equal(t,want,got["tools"])
        require.Zero(t,calls.Load())
        t.Log(id,got["tools"])
    }
    visible := []any{"remote__echo"}
    probe("default",visible)
    probe("reader",[]any{})
    request("PUT",reader,admin,`{"id":"reader","tools":[{"name":"tingly_box_mcp__remote__echo"}]}`,200)
    probe("reader",visible)
    fresh := request("POST",token+"/reset",admin,"{}",200)["data"].(map[string]any)["token"].(string)
    require.True(t,strings.HasPrefix(fresh,"tb-mcp-") && fresh != old && cfg.GetMCPToken()==fresh)
    request("POST","/mcp/reader",old,"{}",401)
    probe("reader",visible)
    request("PUT",reader,admin,empty,200)
    probe("reader",[]any{})
    request("DELETE",reader,admin,"",200)
    request("POST",reader+"/probe",admin,"{}",404)
    probe("default",visible)
}
GO
env -i PATH="$PATH" HOME="$lab/home" TMPDIR="$lab" GIN_MODE=release \
  GOENV=off GOTOOLCHAIN=local GOPROXY=off GOWORK="$lab/go.work" \
  GOCACHE="$GOCACHE" GOMODCACHE="$GOMODCACHE" \
  go test -overlay="$lab/overlay.json" -count=1 -timeout=90s -v \
  -run '^TestMCPManualLoopback$' ./internal/server
)
