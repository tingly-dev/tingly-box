# Design foundation

`github.com/tingly-dev/tingly-box/design` 是与 `projects/` 同级的独立 Go module。
当前只提供可嵌入的服务、goja 和 writeback 基础，不接入正在开发的 Tingly Design。
Box 的服务器、导航、开关和 agent 进程均不会因为新增本模块自动改变。

## 嵌入与生命周期

```go
app, err := design.New(design.Options{
    DataDir: designDataDir,
    Agents:  sharedAgentService, // 已有的 *agentboot.AgentService
})
if err != nil {
    return err
}
defer app.Close() // 宿主先停止分发请求；不会关闭共享的 agent service

// 将来由宿主显式挂到已鉴权、已做 target 授权的 swagger API group。
app.Register(api)
```

不传 `DataDir` / `Store` 时使用内存存储，适合测试和 schema 生成；不会落盘。
`DataDir` 会创建 `design.db`，文档和回执在同一 SQLite 事务中提交。
也可注入 `Store` 适配未来的 Design 存储；与 `DataDir` 互斥，生命周期由宿主管理。
SQLite 使用与 Projects 相同的 `mattn/go-sqlite3` 驱动，构建需要 CGO。

## goja → writeback

`Evaluate(ctx, EvaluateRequest)` 把 `Source` 作为同步函数体执行，参数为 `input` 和 `design`：

```javascript
input.title = "Updated title";
design.writeback(input);
return { title: input.title };
```

请求包含 `target`、`base_revision`、`key`、`source`、`input`。
`input` 是调用方显式提供的 JSON，不会隐式读取文件、网络或当前文档。
每次执行使用独立 VM；默认限时 2 秒，响应上下文取消；source 上限 256 KiB，JSON 上限 1 MiB。
只支持同步执行，不提供 Node、require、文件、网络或 agent 执行绑定。
返回 Promise 会报错。goja 在进程内运行，限时不是内存配额；未来若需要执行不可信代码，
应在宿主侧提供进程隔离和资源限制。

`design.writeback(value)` 最多暂存一个完整 JSON 快照。成功后返回
`EvaluateResult{Output, Writeback}`；异常、超时或不可序列化的结果不会返回候选内容。
即使成功也没有任何持久化写入。调用方审核候选内容后，显式调用 `Commit(ctx, writeback)`。

writeback 的基础契约：

- `target` 是不透明的文档 ID，不作为文件路径解释；协议层不预设画布、节点或 patch 格式。
- 新建使用 `base_revision: 0`，之后提交必须匹配当前 revision；每次成功递增一。
- `key` 在 target 内标识一次提交；相同 base revision 和 JSON 内容重试返回原回执，不重复应用。
- 只忽略 JSON 空白；调整字段顺序属于不同内容，同一 key 会冲突。
- 过期 revision 或复用 key 提交不同内容返回 `ErrConflict` / HTTP 409，保持原文档不变。
- SQLite 原子保存快照与回执；重启后的旧请求仍返回原回执，即便已经有后续版本。
- 目前回执不自动清理；长期运行时的保留策略和迁移由后续接入决定。

本阶段的 writeback 是内部版本化 JSON 快照。真实 Design 文档的 schema、增量操作、
外部回写、同步确认和 UI 撤销协议尚未定义，不应把快照提交当成编辑器已完成写回。

## 复用 remote / agentboot

`Options.Agents` 直接接受 remote 正在使用的 `*agentboot.AgentService`。
`app.RunAgent(ctx, req, prompter, sink)` 原样转发 `agentboot.RunRequest`、流式消息和审批回调；
`req.Opts` 中的 session / resume、env、model、tool policy 由宿主传入。
remote 的 `*imchannel.IMPrompter` 已实现同一个 `agentboot.Prompter`，可按调用传入。
缺少 prompter 时使用拒绝回调，缺少 runner 时返回 `ErrAgentUnavailable`。
不建立另一套进程池、IM、session store 或审批协议；不增加远程 agent 执行 HTTP 入口。
Agent 输出也不会自动转成 writeback，宿主应明确选择输入，先 Evaluate 再 Commit。

`remote/` 目前属于 Box 根模块，因此 Design 不反向 import remote；复用通过宿主注入完成。
真正挂载时，宿主负责认证、target 授权、环境与工作目录选择及共享进程关闭。

## HTTP 与验证

`Register` 只声明以下 API，宿主显式调用后才可访问：

| 方法 | 路径（位于宿主 `/api/v1`） | 用途 |
| --- | --- | --- |
| GET | `/design/health` | 基础健康检查 |
| GET | `/design/documents/:target` | 读取当前快照 |
| POST | `/design/evaluate` | 运行脚本并返回候选 writeback |
| POST | `/design/writebacks` | 显式提交；版本或 key 冲突返回 409 |

OpenAPI 由这些注册定义生成，JSON payload 保持任意 JSON 类型。
目前没有前端 API client，因此无需修改 Box 的生成文件。

```sh
# 仓库根目录（需 Go 1.26 和 CGO）
task design:test
task design:swagger

# 无 task 时，在 design/ 中执行
go vet ./...
go test -race ./...
GOWORK=off go test ./...
go run ./cmd/design-openapi > openapi.json
```

测试覆盖脚本候选与提交分离、失败不落盘、取消与 VM 隔离、幂等重试、并发冲突、
跨数据库连接竞争、重启恢复、事务回滚、HTTP 和共享 agent 委托。
