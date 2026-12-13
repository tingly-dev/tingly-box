# 生成、工具和协议

## 端到端边界

| 调用路径 | 数据如何到达引擎 | 谁生成最终协议 |
|---|---|---|
| TB 原生 | [客户端池](../../internal/client/pool.go) 识别 infer://local，[nativeClient](../../internal/client/native.go) 规范化 SDK 请求，直接调用 Backend.Chat | TB 现有的 OpenAI 和 Anthropic 处理器 |
| 独立 worker | [HTTP](../http.go) 接收 OpenAI Chat 子集，通过同一模型端点调用生成逻辑 | 独立服务输出 OpenAI JSON 或 SSE，经 TB 时由 TB 做客户端协议适配 |
| Go 应用 | 传入完整 []Message、ChatOptions 和回调 | 调用者自行消费 Result |

原生提供商保留 OpenAI SDK 数据类型以复用现有网关。输入在内存中通过 JSON 规范化 SDK union 和额外字段，限制 32 KiB。非流式工具结果恢复 SDK union 的原始字段，流式文本与工具调用经类型化迭代器送给 TB。Anthropic 仍经过 TB 内部协议映射。原生路径无需监听 worker 端口。

[注册](../../internal/usecase/infer.go) 先校验模型 ID 和真实单 token 生成，再创建或复用提供商与规则。原生模式预检两种场景的别名冲突，创建失败尝试回滚本次新增项。独立模式默认只建 OpenAI 规则，接入 Anthropic 须另配规则。[服务启动和退出](../../internal/server/server_lifecycle.go) 管理原生实例。模型路径和动态库目录来自服务运行环境，单个请求不能指定本地文件。

## 从历史到输出

1. [对话与工具](../tools.go) 校验角色顺序、函数名、参数对象及调用 ID，工具结果要匹配未结束的调用。模型模板决定系统提示、工具定义和历史布局。模板标记与用户文本分段编码，SmolLM2 使用 libllama 词表处理其预分词规则。
2. [生成入口](../cpu.go) 在编码后检查输入与生成总预算。Qwen3 系列按请求配置思考模式，回复分离器只发送可见文本，隐藏思考仍计入生成预算。启用思考不代表客户端可获取原始推理链。
3. 自动调用遵循已适配的模型模板。强制工具调用使用 JSON 语法约束，Inkling 使用独立的工具通道。完整解析后检查允许的名称和参数，严格模式额外验证 schema。通用结构化输出仍未实现。
4. 文本以增量回调发出。工具参数通过校验后才触发 OnToolCall，截断时不下发未完成的参数。上层按索引分开发送函数名和参数。Infer 不执行工具。客户端执行后须带调用 ID 和完整历史重入。
5. Result 返回全文、工具列表、提示和生成 token 数、缓存命中数以及 stop、length 或 tool_calls。已消费回调的客户端应避免重复输出全文。

## 流式失败处理

[独立 SSE](../stream.go) 推迟到首个生成 token 或完成时才提交响应。首帧前保留 HTTP 状态码，提交后失败发送错误帧，不伪造正常结尾。原生客户端使用无缓冲通道提供反压，消费者关闭迭代器会取消上下文，终止错误通过迭代器返回。TB 控制对外认证和用量统计，独立服务的可选 bearer 仅保护本地服务。

[工具解析测试](../tools_test.go) 覆盖标签跨片段、截断和参数类型。[真实模型测试](../tools_live_test.go) 验证强制调用和结果回传。[双协议回归](../gateway_tools_test.go) 检查 OpenAI 的 tool_calls、Anthropic 的 tool_use 与 input_json_delta、结束事件以及第二轮答案。
