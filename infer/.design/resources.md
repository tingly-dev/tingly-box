# M9 · 资源管理

## 跨请求 KV

[会话池](../sessions.go) 只依赖 cacheState.dispose。认证域、租用、TTL、LRU、失败丢弃和主动释放遵循[生命周期](lifecycle.md)。GoInfer 状态由 Go 回收，llama.cpp 在池删除条目时释放 context。关闭实例先排空请求、关闭池，再释放模型。普通 Chat 不查找会话，TB 默认走这条路径。

[llama 适配](../llama_kv.go) 为每个显式会话延迟创建一个 context。保存成功 Decode 的 token ID，包括已回送的生成 token。最后一次采样可能尚未回送。每轮重新编码完整历史，取与已解码序列的最长相同前缀，最多保留新输入长度减一。移除后缀再计算最后一个输入位置以刷新 logits。不能局部删除时清空重算，底层报错时废弃会话。采样和工具约束每轮重建。CachedTokens 只记实际跳过的位置。

适用 Qwen2.5（含 Q4）、Qwen3、SmolLM。新架构须确认支持回退，Qwen3.5 和 Inkling 未开放。设置 -sessions 1 后按[会话协议](lifecycle.md)显式传句柄。运行 YZMA_LIB 和 TINGLY_QWEN 指向本地库与模型的 go test -run TestLlamaReuse，核对重复、改写和缩短历史与冷启动输出。b13171 CPU 已验证 Qwen2.5。

## 单设备显存预算

显式开启 llama GPU 卸载时，可配 -vram-mib 8192 -vram-context-mib 512。两项必须成对设置，示例值需要按模型、窗口和设备实测校准。TB 使用 TINGLY_INFER_VRAM_MIB 和 TINGLY_INFER_VRAM_CONTEXT_MIB。默认不限制。Go 调用方通过 NewVRAMBudget 创建账本，给多个 Open 传同一个 CPUOptions.VRAM 指针可共享限额。目录及其热更新自动共享。独立账本和其他进程只能通过设备空闲量间接感知。

[账本](../vram.go) 按设备名串行准入，每次取剩余额度和设备空闲 MiB 的较小值，空闲未知按零处理。权重按整个 GGUF 大小向上取整，部分卸载也不打折。加载时检查至少一个上下文的余量。创建 context 时按配置估值扣费，空闲会话继续计费。释放 native 对象后归还，失败路径同样归还。超限返回 ErrBusy，目录重载失败保留原快照，不驱逐在途请求。Runtime.Status 和 /healthz 的 vram 中 reserved_mib 是该设备共享账本的预留总额，不代表实际分配量。

这是准入估算，不能限制驱动分配。外部并行分配、统一内存、GGML 临时工作区都可能造成差异。TestVRAMBudget 用模拟设备覆盖并发争用、释放与空闲量不足，实卡峰值待测。
