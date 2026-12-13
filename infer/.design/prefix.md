# M10 · 调用方指定范围的 KV 前缀复用

```mermaid
flowchart LR
  A[调用方决定 Scope 与可选 SessionID] --> B[Runtime.Chat]
  B --> C[渲染模板并编码完整历史]
  C --> D{启用且有范围和足够 token}
  D -->|否| E[普通解码]
  D -->|是| F[同模型同范围内挑选空闲 KV]
  F -->|全部占用| E
  F -->|命中或分配新槽| G[后端核对前缀并计算剩余输入]
  G --> H[成功保留，取消或错误丢弃]
```

## 接口和责任

调用方负责鉴权、租户隔离、是否允许缓存以及 ID 的来源和生命周期。TB 在[原生调用](gateway-usage.md)时填入这些字段。Infer 不读取 Agent 的会话头，不从 IP、消息或凭据推断范围，不向 OpenAI 或 Anthropic 协议添加身份字段。

```go
r, err := infer.Open(path, infer.CPUOptions{
    Backend: "llama", Library: lib, PrefixSlots: 2, MinPrefixTokens: 16,
})
if err != nil { return err }
defer r.Close()
opt := infer.ChatOptions{
    MaxTokens: 64,
    Prefix: infer.PrefixKey{Scope: trustedScope, SessionID: optionalSessionID},
}
result, err := r.Chat(ctx, fullHistory, opt, nil)
if err != nil { return err }
fmt.Println(result.CachedTokens)
```

- Scope 是共享边界。不同范围永不匹配。空白范围跳过查询和写入。同一范围允许跨会话复用。要严格隔离会话，调用方应为每个会话提供独立 Scope。请勿将提供商名称或所有人共用的 API key 当作用户边界。
- SessionID 是可选提示。相同 ID 也要逐 token 核验，缺省时直接查找最长前缀。缓存池只持有两个标识的 SHA-256 摘要，KV 和 token 仍属于敏感数据。
- 不填 ChatOptions.Prefix 可逐请求跳过。Runtime.ForgetPrefixes(scope) 删除已空闲条目，已租用条目归还时销毁。它不阻止未来请求重新创建缓存。原有 ChatSession 和 HTTP 显式会话优先，拥有独立池和原来的失效语义。

## 执行与限制

[前缀池](../prefix.go) 默认关闭。PrefixSlots 为 1 至 8 时启用，复用 [sessionPool](../sessions.go) 的 TTL、LRU 与释放路径。独立池共享模型预算，满足 (Parallel + Sessions + PrefixSlots) × Context ≤ 8192。每实例最多扫描 8 个候选，直接比较后端已解码 token，无需复制整份历史或维护前缀树。

模板、工具定义、思考模式都经过实际分词。至少保留最后一个输入位置重算 logits。可复用长度达到 MinPrefixTokens（默认 16）才选取该条目，优先最长，相同长度时优先相同 SessionID。输入过短时直接跳过。无匹配时申请新槽，满时淘汰最久未使用的空闲项。命中后独占并更新该槽，旧分支不会另外保存。全部忙时使用普通路径。显存预算不足仍按原有准入规则拒绝。

GoInfer CPU 和 llama.cpp 使用相同选择逻辑，各自负责回退及实际命中计数。当前限支持序列回退的白名单模型。llama.cpp 租用的 KV 使用独立 context，计入显存预留，不参与共享批处理。Status.PrefixCache 仅报告配置、条目数、成功命中次数与累计实际复用与写入的输入 token。

[测试](../prefix_test.go) 覆盖阈值、无范围、同 ID 不同范围、跨会话、最长前缀、忙时绕过、过期、主动清理、取消以及显式会话优先。设置 TINGLY_QWEN 和 YZMA_LIB 后运行 `go test -count=1 -v -run '^TestPrefix' .`。
