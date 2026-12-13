# 模型生命周期、调度和会话

## 加载、发布、退出

[Open](../runtime.go) 按模型文件计算 SHA-256，在 [catalog.go](../catalog.go) 的公共清单和 llama 专用清单中选取 ID。文件名不提供可信身份。当前清单内每个 ID 只有一个散列，Qwen2.5 的两种量化使用不同 ID。目录必须由运营方控制，替换权重采用原子重命名，加载期间不得原地修改文件。

单模型 Runtime 在 Chat、ChatSession 和 Handler 活动期间持有读锁，Close 取得写锁后释放实例，重复关闭安全。Close 应由外部生命周期调用，不能在生成回调中调用。旧 OpenCPU 使用者仍需先自行排空再关闭。

[Directory](../directory.go) 只管理独立服务的一组模型。启动和重载都扫描普通 GGUF 文件，拒绝空目录、重复 ID 及未知文件。配置对整组生效。Unix 命令行通过 SIGHUP 触发重载。

```mermaid
flowchart LR
  A[当前快照] --> B[扫描并校验新清单]
  B --> C[复用相同 ID 的实例和槽位]
  C --> D[按序加载新增模型]
  D -->|失败| E[只关闭本轮新增实例]
  E --> A
  D -->|成功| F[切换当前快照]
  F --> G[旧请求和流排空]
  G --> H[释放移除的模型]
```

切换锁只保护快照引用和活动计数，加载期间仍可使用旧快照。旧实例关闭失败记录日志，不回滚已经发布的快照。重载高峰需要容纳新旧权重，当前没有跨模型显存预留。

## 准入

[schedule.go](../schedule.go) 为每个模型维护执行槽位和有限等待队列。先尝试立即执行，再尝试占用等待名额，名额耗尽或等待超时返回 ErrBusy。取消与获得槽位同时发生时再检查上下文，归还已取得的槽位。
模型执行槽位覆盖生成及增量回调，HTTP 最终封装在生成返回后完成。慢客户端可能施加反压。当前没有优先级、全局公平性或抢占保证。

| 设置 | 约束 |
|---|---|
| Parallel | 1 至 4，GoInfer GPU 或 Inkling 限 1，llama GPU 多路需要 -batch |
| Queue / QueueTimeout | 默认 0 个等待名额，最多 128 个。默认等待 10 秒，上限 1 分钟 |
| Context | 默认 2048，允许 128 至 8192，Inkling 限 512 |
| Sessions | 默认关闭，最多 8。加载配置须满足 (Parallel + Sessions + PrefixSlots) × Context ≤ 8192 |

最后一条是单模型 token 位置预算，无法据此推算实际内存字节数。TB 原生模式默认使用 4 个等待名额。

## KV 所有权

[sessions.go](../sessions.go) 控制 GoInfer CPU 和 llama.cpp 的显式会话。会话池属于模型实例，底层 decoder.Session 存储和复用实际状态。只有支持会话的模型且配置 Sessions > 0 才启用。llama.cpp 在显式会话内保留独立上下文，GoInfer GPU 禁用面向其他请求的驻留状态复用。

| 操作 | Go 调用者 | 独立服务 |
|---|---|---|
| 无缓存 | Chat 不传 Prefix | 不带会话头 |
| [自动前缀](prefix.md) | Chat 传 Prefix 且开启 PrefixSlots | 未开放 |
| 创建 | ChatSession 的 key 传空字符串 | X-Tingly-Infer-Session 传 new |
| 续用 | 原 owner 和上次成功返回的 key | 原 Authorization 和响应返回的句柄 |
| 主动释放 | ForgetSession(owner, key) | 无单独释放端点，依赖过期、淘汰或关闭 |

每次都传完整消息历史。调用者要从可信身份生成 owner，不能直接采用外部提交的 ID。Go 和 HTTP 的所有者摘要带有不同的域前缀。未设置 bearer 的 worker 无法区分匿名客户端，部署时宜限制在可信边界内。
同一 key 禁止并发使用。申请新会话时优先淘汰最久未使用的空闲项，全部忙时拒绝。成功返回后重新计算空闲期限，活动期间不计时。取得句柄后若生成失败或取消，删除对应缓存。过期、未知、跨身份均给出相同的 ErrStale。

```go
r, err := infer.Open(path, infer.CPUOptions{Sessions: 1, SessionTTL: 2 * time.Minute})
if err != nil { return err }
defer r.Close()
opt := infer.ChatOptions{MaxTokens: 64}
_, key, err := r.ChatSession(ctx, owner, "", history, opt, nil)
if err != nil { return err }
defer r.ForgetSession(owner, key)
_, _, err = r.ChatSession(ctx, owner, key, updatedHistory, opt, nil)
return err
```

TB 暂不自动绑定终端用户与 KV 句柄。测试覆盖 [重载与回滚](../directory_test.go)、[等待与取消](../schedule_test.go)、[会话隔离](../sessions_test.go) 和 [原生缓存命中](../control_test.go)。
