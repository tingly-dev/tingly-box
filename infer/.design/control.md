# 控制面与能力契约

## 当前实现

[Backend](../runtime.go) 要求 ID、Capabilities、Chat、Close。已有外部实现升级时要补充 Capabilities 方法。
Runtime 额外提供 Status、ChatSession、ForgetSession 和独立服务入口。CPUOptions 是沿用的加载配置名，两个正式后端都使用它。

| 决策时点 | Infer 掌握的决定 | 引擎负责的动作 |
|---|---|---|
| 加载前 | 识别权重，校验上下文、并发、会话、设备和量化组合 | 报告可用设备、模板和加载结果 |
| 加载后 | 针对当前模型发布能力，配置准入与缓存池 | 持有模型、分配权重和计算资源 |
| 每次请求 | 策略检查、队列、KV 租用、输出预算 | 执行预填充和解码 |
| 结束或取消 | 释放槽位，决定 KV 保留、淘汰或丢弃 | 结束计算，释放或保留相应上下文 |

[control.go](../control.go) 的 resolve 固定单次加载的策略。newEndpoint 在后端初始化成功后组合模板和实例配置。Runtime.Chat、CPU.Chat、ChatSession、HTTP 共用 endpoint.run。
策略只会收紧已有能力。修改策略需要重建实例，目录 SIGHUP 沿用原配置。

## 能力与状态

- Capabilities.Streaming、Tools、Thinking 描述模型的可用接口。Tools 表示存在工具处理路径，不能保证任意 schema 或自动选工具的质量。Thinking 表示支持显式开关。
- SessionCache、DynamicBatch、CPUBatch 和 LayerOffload 描述该实例已经配置的功能。LayerOffload 表示已选择 llama 设备并提交了非零请求，实际放置需看 GGML 日志。
- Runtime.Status()、Directory.Status() 和 GET /healthz 的 models 条目共用 Status。读取时复制值，动态计数仅供观察。接口保留原有 backend、quant、resident 等字段。会话仅显示数量、容量和空闲期限。
- policy 与 capabilities 分开报告。例如 tools=true 且 disable_tools=true 时，请求会收到 ErrPolicy。查看能力不能代替实际准入。

## 启动配置

| Go 字段 | Worker 参数 | TB 原生环境变量 | 默认 |
|---|---|---|---|
| Policy.MaxOutputTokens | -max-output-tokens | TINGLY_INFER_MAX_OUTPUT_TOKENS | 0，使用模型窗口 |
| Policy.DisableTools | -disable-tools | TINGLY_INFER_DISABLE_TOOLS | false |
| Policy.DisableThinking | -disable-thinking | TINGLY_INFER_DISABLE_THINKING | false |
| SessionTTL | -session-ttl | 未开放 | 0，启用 sessions 后默认 5m |
| Parallel / Batch | -parallel / -batch | TINGLY_INFER_PARALLEL / TINGLY_INFER_BATCH | 1 / false |
| VRAM | -vram-mib / -vram-context-mib | TINGLY_INFER_VRAM_MIB / TINGLY_INFER_VRAM_CONTEXT_MIB | 不启用 |

正的输出上限必须小于有效窗口。Inkling 先将窗口收紧到 512。输入和输出总预算仍在分词后校验。超额请求被拒绝，调用方须显式调低 max_tokens。HTTP 和 TB 缺省请求预算为 64，部署更低上限时也要相应设置请求预算。
禁用工具同时拒绝工具定义、assistant 的调用历史和 tool 回传。禁用思考拒绝显式打开开关，不能保证模型内部没有推理过程。

## 失败与验证

策略及能力检查早于占用槽位，因此被策略拒绝的请求不会排队或驱逐 KV。模板、历史和实际 token 数的检查发生在准入后。
独立 HTTP 对 ErrPolicy、ErrUnsupported 返回 400，ErrBusy 返回 429，ErrStale 返回 409。提交首帧后只能终止流并发送错误。TB 使用自己的转发错误处理。
验证入口见 [control_test.go](../control_test.go)、[runtime_test.go](../runtime_test.go)、[TB 原生客户端测试](../../internal/client/native_test.go)。
