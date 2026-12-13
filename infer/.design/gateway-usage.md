# M11 · TB 原生启动与缓存用量

```mermaid
flowchart LR
  O[OpenAI Chat] <--> TB[TB 鉴权、协议转换、SSE]
  A[Anthropic Messages] <--> TB
  TB <-->|同一原生 provider| C[TB nativeClient]
  C -->|完整消息、Scope、可选 SessionID| R[Infer Runtime.Chat]
  R --> P[同模型、同范围前缀匹配]
  P --> B[GoInfer CPU 或 llama.cpp]
  B -->|实际读取与保留长度| R
  R -->|增量回调与最终 Result| C
```

[task tb:start](../NATIVE.md#一键启动) 先构建带 infer 标签的 TB，注册时探测 GGUF、试生成一个 token 并释放。服务阶段只加载一个模型，两个协议共享进程内 Runtime。注册与服务使用同一组环境变量。设备选择和托管库校验共用 [profile](../profile/profile.go)。独立 worker 仍可单独启动。

## 身份与隔离

[TB 鉴权](../../internal/middleware/auth.go) 成功后在请求上下文中传递带类别的身份摘要。全局模型密钥对应一个本地范围，验证过的企业上下文再区分用户，团队共享密钥按团队、用户和令牌 ID 区分。缺失必要身份时绕过缓存。共用本地密钥的多个客户端能复用共同前缀，彼此不信任时应关闭复用或分开部署。

[原生客户端](../../internal/client/native.go) 仅把 TB 已解析的会话头或 Anthropic 用户字段当作匹配长度相同情况下的提示。IP 不参与。客户端无法指定 Scope。Infer 只接收 [PrefixKey](prefix.md)，不解析协议。此阶段没有实现 Anthropic cache_control 断点或按块 TTL。

## 统计口径

[归还缓存时](../sessions.go) 计算本次写入。设 P 为完整输入长度，R 为实际跳过的输入位置，K 为成功解码后保留的 token 数。W = max(0, min(P, K) − R)。生成部分不计入 W，取消、失败、丢弃或未取得缓存的请求不记写入。显式会话也返回这组数字，PrefixStats 只累计自动前缀池。

| 含义 | Infer Result | OpenAI Chat | Anthropic Messages |
|---|---|---|---|
| 输入 | PromptTokens | prompt_tokens = P | input_tokens = P − R − W |
| 读取 | CachedTokens | prompt_tokens_details.cached_tokens | cache_read_input_tokens |
| 写入 | CacheWriteTokens | prompt_tokens_details.cache_write_tokens（TB 扩展） | cache_creation_input_tokens |

这些数字描述本地 KV 工作量，不能据此推算云端账单。零值字段可能省略。流式以最终用量为准，OpenAI 需设置 stream_options.include_usage，Anthropic 读取 message_delta。相同提示重复时重算最后一个位置获取 logits，例如 62 个输入 token 读 61、写 1，此时 Anthropic 的 input_tokens 为 0。更换协议也可能命中相同模板前缀。

## 验收

运行 [双协议测试](../gateway_tools_test.go) 比较同一提示的普通响应、重复响应和 SSE 末帧。Linux amd64、llama.cpp CPU、Qwen2.5 Q4 实测两种协议都得到上例的重复请求计数。单元测试另覆盖身份摘要、不同范围、丢弃、失败和生成 token 排除。
