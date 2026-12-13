# M9 · 资源管理

## 跨请求 KV

[会话池](../sessions.go) 通过 cacheState.match 和 dispose 查找及释放状态。认证域、租用、TTL、LRU、失败丢弃和主动释放遵循[生命周期](lifecycle.md)。GoInfer 状态由 Go 回收，llama.cpp 在池删除条目时释放 context。关闭实例先排空请求、关闭池，再释放模型。未传 [Prefix](prefix.md) 的普通 Chat 不查找会话，TB 默认走这条路径。

[llama 适配](../llama_kv.go) 为每个显式会话延迟创建一个 context。保存成功 Decode 的 token ID，包括已回送的生成 token。最后一次采样可能尚未回送。每轮重新编码完整历史，取与已解码序列的最长相同前缀，最多保留新输入长度减一。移除后缀再计算最后一个输入位置以刷新 logits。不能局部删除时清空重算，底层报错时废弃会话。采样和工具约束每轮重建。CachedTokens 只记实际跳过的位置。

适用 Qwen2.5（含 Q4）、Qwen3、SmolLM。新架构须确认支持回退，Qwen3.5 和 Inkling 未开放。设置 -sessions 1 后按[会话协议](lifecycle.md)显式传句柄。运行 YZMA_LIB 和 TINGLY_QWEN 指向本地库与模型的 go test -run TestLlamaReuse，核对重复、改写和缩短历史与冷启动输出。b13171 CPU 已验证 Qwen2.5。

## 单设备显存预算

显式开启 llama GPU 卸载时，可配 -vram-mib 8192 -vram-context-mib 512。两项必须成对设置，示例值需要按模型、窗口和设备实测校准。TB 使用 TINGLY_INFER_VRAM_MIB 和 TINGLY_INFER_VRAM_CONTEXT_MIB。默认不限制。Go 调用方通过 NewVRAMBudget 创建账本，给多个 Open 传同一个 CPUOptions.VRAM 指针可共享限额。目录及其热更新自动共享。独立账本和其他进程只能通过设备空闲量间接感知。

[账本](../vram.go) 按设备名串行准入，每次取剩余额度和设备空闲 MiB 的较小值，空闲未知按零处理。权重按整个 GGUF 大小向上取整，部分卸载也不打折。加载时检查至少一个上下文的余量。创建 context 时按配置估值扣费，空闲会话继续计费。释放 native 对象后归还，失败路径同样归还。超限返回 ErrBusy，目录重载失败保留原快照，不驱逐在途请求。Runtime.Status 和 /healthz 的 vram 中 reserved_mib 是该设备共享账本的预留总额，不代表实际分配量。

这是准入估算，不能限制驱动分配。外部并行分配、统一内存、GGML 临时工作区都可能造成差异。TestVRAMBudget 用模拟设备覆盖并发争用、释放与空闲量不足，实卡峰值待测。

## 按步动态批处理

```mermaid
flowchart LR
  A[准入与模板] -->|普通请求| B[Infer 分配序列号]
  A -->|显式会话| K[独立 KV 上下文]
  B --> C[按步收集就绪序列]
  C --> D[stepExecutor]
  D --> L[llama.Batch 和 Decode]
  L --> R[按序列复制 logits]
  K --> S[每请求采样与工具约束]
  R --> S
  S -->|下一步普通请求| C
  S -->|结束或取消| F[归还序列或会话]
```

启动示例为 `-lib "$YZMA_LIB" -model "$TINGLY_QWEN" -parallel 2 -batch -sessions 1`。TB 原生启动设置 TINGLY_INFER_PARALLEL=2 和 TINGLY_INFER_BATCH=true。默认关闭。llama 的支持列表同 KV。GPU 并发需要开启批处理。显式会话占用相同的准入槽位，走独立 context，不参与合批。GoInfer CPU 继续复用上游的批处理。

[调度器](../batching.go) 通过泛型 stepExecutor 交付 token、序列号和绝对位置，接收每路可独立修改的 logits。替换计算库只需为这层提供串行执行、清序列及关闭操作，另行适配权重与分词。每路最多一个待处理步骤。单路立即执行，多路从首个就绪步骤起设置 250 微秒收集定时器，收齐提前执行。实际等待受系统定时精度影响。新请求可在其余请求生成途中加入。慢回调只占自身执行槽。

[llama 执行器](../llama_batch.go) 为普通请求预建一个共享 context，按 Parallel 份上下文估值记账，逐序列校验容量。每路每步最多 256 个预填充 token 或一个生成 token。按提交顺序提取每路末行并复制到请求自己的缓冲。取消时等待已提交的步骤完成，清除该序列后再归还序列号。底层合批或清理失败时隔离整个共享 context，后续普通请求报错，须关闭并重新打开模型。显式会话不使用这个 context。

capabilities.dynamic_batch 表示调度已启用。batch_stats.calls 统计成功的 Decode 次数，combined 统计其中包含多个序列的次数，不计单独清理。TestBatcherIsolation 用虚拟时钟检查收集、取消和关闭。TestLlamaBatch 用 Qwen2.5 比较长短输入与独立 context 的输出，并在取消后重新使用槽位。合批次数不能证明吞吐提升，仍需测不同并发下的首 token 延迟、吞吐和实卡峰值。
