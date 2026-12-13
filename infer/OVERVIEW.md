# Tingly Box 如何调用本地推理引擎

当前版本支持 [TB 原生直连](NATIVE.md) 和 [llama.cpp GPU 卸载](LLAMA.md)。以下保留独立 worker 的 M5 实现快照 · 2026-12-13 · `experiment/tingly-infer` · `3a8a23b1b`

**TB 决定请求交给哪个模型，Infer 在本机计算下一批 token，客户端决定是否执行工具。**
一台机器上可以只运行 Infer，也可以让已有的 TB 网关把它作为 OpenAI 提供商。两者分别构建、分别启动，通过本机 HTTP 通信。工作站或其他应用只要是 TB 的 API 客户端，就能通过模型别名使用这条路径。

![网关与 Infer 的注册、请求、推理依赖和验收状态](architecture.svg)

## 从注册到一次工具调用

以“巴黎天气如何”为例。下述联调使用的是模拟天气结果。

1. **先注册。** 启动带 `TINGLY_INFER_API_KEY` 的 Infer，加载已校验的权重。在 Box 启动前运行 `tingly-box infer connect --model qwen2.5-0.5b-instruct --alias local-chat`。Box 验证匿名请求被拒绝，带密钥检查 `/healthz`，再请求生成一个 token。通过后写入或复用提供商和 OpenAI 规则。Anthropic 需要另加一条场景规则。相同配置可重复执行，冲突时拒绝覆盖。
2. **客户端发起请求。** 客户端把 `get_weather` 的参数定义和问题发到 TB，选择 `local-chat`。客户端使用 Box 模型令牌。TB 选择实际模型，改用提供商密钥访问 Infer。客户端不需要接触工作进程密钥。
3. **Infer 生成调用。** 请求通过限流和上下文检查后，Infer 使用模型模板渲染工具和历史，调用 GoInfer 解码。Qwen3.5 自动模式可输出 XML，强制模式使用可约束的 JSON。Inkling 使用独立调用通道。Infer 统一提取函数名和参数，生成调用 ID。
4. **结果逐步返回。** 首个生成 token 触发角色帧。可见正文可以增量发送，未完成的标签留在解析器里。ChatML 的调用闭合并校验后才发送名称和参数两帧，参数不会逐字节外发。裸 JSON 和 Inkling 调用在本轮末尾确认。普通响应使用同一份解析结果。
5. **客户端完成工具轮次。** 正常结束后，客户端检查权限并执行工具，将模拟结果“巴黎 25°C”与对应 ID 一起回传。第二轮携带完整历史和工具定义，模型据此组织回答。收到截断、错误事件或断流时放弃执行。

| 客户端协议 | 访问 TB 的入口 | 接收调用 | 回传结果 |
| --- | --- | --- | --- |
| OpenAI Chat | `/tingly/openai/v1/chat/completions` | `tool_calls`，按 index 拼接 arguments | `role=tool`，关联 tool_call_id |
| Anthropic Messages | `/tingly/anthropic/v1/messages` | `tool_use`，流式参数为 input_json_delta | user 消息中的 tool_result |

两条路径最终都到达 Infer 的 `POST /v1/chat/completions`。直接连接 Infer 的客户端还可以访问 `GET /v1/models` 查看已加载模型，访问 `GET /healthz` 查看后端、量化、驻留、队列和并发状态。健康接口不执行生成。注册探测只反映当时的状态。

## 哪些能力由谁提供

| 责任方 | 能力与边界 | 实现入口 |
| --- | --- | --- |
| Tingly Box | 模型令牌、场景规则、别名、提供商凭证、协议转换和用量统计 | [注册逻辑](../internal/usecase/infer.go) · [协议转换](../internal/protocol/stream/) |
| Infer 模型管理 | 以 SHA-256 识别支持的 GGUF，支持单文件或目录。Unix 目录模式接收 SIGHUP，新增权重加载成功后才切换，旧请求结束后释放移除的模型 | [目录管理](directory.go) · [权重清单](catalog.go) |
| Infer 服务层 | 请求校验、限流、取消、超时、显式会话、工具历史和流式响应 | [HTTP](http.go) · [调度](schedule.go) · [会话](sessions.go) · [工具解析](tools.go) · [SSE](stream.go) |
| GoInfer v0.27.0 与 aikit v2.2.1 | 对话模板、分词、语法约束、KV 状态、量化算子与自回归解码。Infer 通过 Go 包直接调用，默认 CPU 构建无需 CGO 或外部模型服务 | [依赖版本](go.mod) · [生成循环](cpu.go) · [设备检查](backend.go) |
| 独立实验路径 | TinyStories 用于排查逐层数值。显式使用 gguf 标签和 -lib 时，yzma 调用 llama.cpp 做对照。两者仅提供简化的单轮接口 | [参考模型](transformer.go) · [原生对照](qwen.go) |

## 现阶段如何选型

| 已实测的权重 | 适合验证的能力 | 限制 |
| --- | --- | --- |
| Qwen2.5-0.5B-Instruct Q8_0 | 首选联调基线。TB 双协议、流式工具回传、量化和前缀复用均有测试 | 不提供思考模式 |
| Qwen3-0.6B Q8_0 | 思考开关、工具调用、短预算截断 | 强制调用时关闭思考 |
| Qwen3.5-0.8B Q8_0 | 混合注意力、修改历史、XML 自动调用与 JSON 强制调用 | 当前只处理文字 |
| Inkling 2 Mini UD-IQ2_XXS | 真实低比特权重的短文本、单工具强制调用 | CPU 单并发，窗口上限 512，禁用会话。一次强制调用含加载约 507 秒，自动模式曾在 3 分钟超时 |

- **资源默认值。** Qwen 默认窗口 2048，包含模板、历史和输出预算。每模型默认单并发、无等待队列，忙时返回 429。请求总期限默认 3 分钟。目录重载时新旧权重可能同时占用内存。
- **复用与隔离。** 显式 KV 会话默认关闭，直接调用时以凭证和模型实例隔离，空闲五分钟过期。TB 使用共享提供商凭证，不能据此区分终端用户，当前没有默认透传会话头。
- **量化选择。** 默认 CPU 采用 W8A8。Qwen2.5 单次短请求的进程峰值约 667 MiB，W4A8 约 517 MiB，输出表也量化后约 397 MiB。两轮速度排序不同，不能据此保证加速。
- **设备选择。** CUDA 与 Metal 是可选构建，显式选择 GPU 时检查驻留和窗口，不满足条件就拒绝启动。本轮只有构建与无驱动路径记录，尚无 GPU 真机吞吐或正确性结论。

## M5 工作进程模式待定事项与建议验收顺序

| 优先问题 | 当前缺口 | 建议如何判断完成 |
| --- | --- | --- |
| TB 是否托管 Infer | 目前手动启动，注册后没有自动摘除或恢复 | 在模型加载失败、进程崩溃和停机时，分别验证路由状态、退避重试和请求排空 |
| 哪些优化值得默认启用 | GPU 真机、长上下文、CPU 批解码和量化收益仍缺少稳定对照 | 固定模型、输入、硬件与并发，比较正确性、首字延迟、P95、吞吐及内存峰值 |
| 能否让多个用户复用缓存 | 工作进程看不到 TB 终端身份 | 建立与身份绑定的会话映射，验证同用户命中，跨用户和过期句柄均无法命中 |
| 如何扩大模型与协议覆盖 | Inkling 自动调用和完整网关轮次未验收，通用结构化输出、图像输入尚未实现 | 先测多工具选择、长历史和超时恢复，再分别验收通用 JSON Schema 输出与图像输入 |

运行示例见 [README](README.md)，技术取舍见 [DESIGN](DESIGN.md)，提交与测量条件见 [HISTORY](HISTORY.md)。双协议回归在 [TestBoxToolBridge](gateway_tools_test.go)。
