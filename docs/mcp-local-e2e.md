# MCP 本地端到端验证：从 Profile 授权到工具发现

这是 [历史测试说明](mcp-testing.md) 的独立补充，基线 `9441eafa2`。**不要照旧文读取用户配置、注册真实客户端或请求已有网关。** 本文只启动两个临时 HTTP 服务：测试网关和一个只提供 `echo` 的模拟 MCP 上游。先验证空授权，再加工具、轮换 token、撤销授权。这样能区分“上游没发现工具”和“Profile 没有授权”。

## 先对齐入口

- 智能网关 → MCP → **MCP Tools** (`/mcp/tools`) 管理来源和工具。**默认服务器** (`/mcp/profile/default`)、自定义 Profile (`/mcp/profile/reader`) 和**新建 MCP Profile** (`/mcp/profile/new`) 在同组。`/mcp`、`/mcp/profiles`、`/mcp/clients`、`/mcp/routes` 重定向到默认服务器，`/mcp/sources` 重定向到工具页。不要在这些旧路径找独立页面。参见[导航](../frontend/src/layout/useActivityItems.tsx)和[前端路由](../frontend/src/routes/appRoutes.tsx)。
- 系统 → 访问控制 (`/access-control`) 管理全局 MCP token，不是每个 Profile 一枚。[连接面板](../frontend/src/pages/mcp/ProfileConnect.tsx)把它写入客户端配置。不要分享复制出来的命令；重置后需更新客户端。
- [管理 API](../internal/server/module/mcp/routes.go) 用用户 Bearer，前缀 `/api/v1`。列表 `GET /mcp/profiles`，保存/删除 `PUT|DELETE /mcp/profiles/{id}`，发现 `POST /mcp/profiles/{id}/probe`，不是旧版 `client-profiles`。保存时正文 `id` 必须与路径一致。`GET /auth/mcp-token` 和 `POST /auth/mcp-token/reset` 都返回 `data.token`（[处理器](../internal/server/server_webui_api.go)）。
- 客户端连接 `/api/v1/mcp/{id}`，不是前端页面或管理 API。用 `Authorization: Bearer <MCP token>`；[鉴权中间件](../internal/middleware/auth.go)也接受用户 token，但不要把管理凭据交给客户端。Profile ID 选择工具集合，不是密码。模型 token 不用于本流程。

## 如何判定通过

按下表顺序读日志，最后必须有 `--- PASS: TestMCPManualLoopback`。只看到 `ok` 或 HTTP 200 不够：脚本还检查业务字段、工具名和模拟上游调用计数。

| 操作 | 预期结果 |
| --- | --- |
| 用户读取 MCP token；用 MCP token 反向访问 Profile 列表 | 读取 200，值等于虚构初始值；列表 401 |
| POST `/mcp/sources` 添加 `remote`，GET `/mcp/catalog` | 201、200；`sources[0].tools[0].normalized_name` 为 `tingly_box_mcp__remote__echo` |
| 保存空 `reader` 并列出 Profiles | 200；顶层 `profiles` 同时有 `default` 和 `reader` |
| 分别用 `{}` 探测两者 | `default [remote__echo]`、`reader []`；空授权不是发现失败 |
| 将目录中的完整名称写入 `reader.tools[].name` | `reader [remote__echo]`；客户端看到短名，`endpoint` 为 `/api/v1/mcp/reader` |
| 重置 MCP token，再用旧值访问传输端点 | 新值以 `tb-mcp-` 开头且与旧值不同；旧值 401；重新探测仍能列出工具 |
| 清空授权、删除 `reader`、再探测 | 先是 `reader []`，删除后探测 404；`default` 仍列出工具 |

[ProbeClient](../internal/server/module/mcp/probe.go) 用当前 MCP token 回连本次临时网关，执行初始化和 `tools/list`。所有发现请求都省略 `tool_name`，`echo` 执行次数必须始终为零。如果目录有工具但自定义列表为空，先核对写入的完整名称和[授权规则](../internal/mcp/runtime/policy.go)；若探测返回 200 但 `success:false`，查看 `error`，核对回环端口和 token，不要改用已有实例。

## 一次运行

在仓库根目录使用 Bash、Python 3 和满足 [go.work](../go.work) 的本地 Go 工具链。需要可写的临时目录、可用的 IPv4 回环端口、已缓存的 Go 依赖和对应版本的三个 `libs/` SDK。空子模块的 worktree 可提前指定 `SDK_ROOT`（下有 `anthropic-sdk-go`、`openai-go`、`go-genai` 三个本地目录）。缺依赖就停止，不要为验证切到真实服务。

整段复制执行。脚本用 Go overlay 临时加入一个测试，不写入源码；`env -i` 隔离凭据、代理和 HOME。`GOPROXY=off` 禁止拉取模块。只挂载下面列出的真实处理器，不启动完整 CLI、机器人或 Web UI。

```bash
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
```

## 清理与复跑

测试退出时关闭网关、上游和运行时，`t.TempDir()` 回收测试配置。子 shell 的 `EXIT` trap 删除本次 `mcp.XXXXXXXX` 目录（含临时 HOME、workspace、overlay 和脚本），保留 Go 缓存和 SDK。若进程被强杀，先确认已退出，只清理本次生成的确切目录，勿按通配符删除。再次执行整段即可：端口重新分配，`-count=1` 禁用成功结果缓存，无需手工重置任何已有实例。

## 实测边界

Linux、Go 1.27.3、本地 SDK 与模块缓存，按上面的脚本独立执行两次通过。覆盖临时配置、真实 HTTP 管理处理器、单用户鉴权、token 重置、Profile 增删改查、Streamable HTTP 初始化和单页发现。网关路由在测试里显式挂载；生产路由注册、前端导航与连接配置仅核对源码。未启动完整应用或浏览器，未验证重启持久化、多页、SSE/stdio、实际工具调用、外部客户端或真实服务。
