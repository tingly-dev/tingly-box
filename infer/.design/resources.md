# M9 · 资源管理

## 跨请求 KV

[会话池](../sessions.go) 只依赖 cacheState.dispose。认证域、租用、TTL、LRU、失败丢弃和主动释放遵循[生命周期](lifecycle.md)。GoInfer 状态由 Go 回收，llama.cpp 在池删除条目时释放 context。关闭实例先排空请求、关闭池，再释放模型。普通 Chat 不查找会话，TB 默认走这条路径。

[llama 适配](../llama_kv.go) 为每个显式会话延迟创建一个 context。保存成功 Decode 的 token ID，包括已回送的生成 token。最后一次采样可能尚未回送。每轮重新编码完整历史，取与已解码序列的最长相同前缀，最多保留新输入长度减一。移除后缀再计算最后一个输入位置以刷新 logits。不能局部删除时清空重算，底层报错时废弃会话。采样和工具约束每轮重建。CachedTokens 只记实际跳过的位置。

适用 Qwen2.5（含 Q4）、Qwen3、SmolLM。新架构须确认支持回退，Qwen3.5 和 Inkling 未开放。设置 -sessions 1 后按[会话协议](lifecycle.md)显式传句柄。运行 YZMA_LIB 和 TINGLY_QWEN 指向本地库与模型的 go test -run TestLlamaReuse，核对重复、改写和缩短历史与冷启动输出。b13171 CPU 已验证 Qwen2.5。
