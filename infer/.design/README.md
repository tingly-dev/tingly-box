# Tingly Infer 设计索引

M11 · 2026-12-13 · 实验分支 experiment/tingly-infer

TB 管理身份、路由和对外协议。Infer 决定模型何时可用、哪些请求能执行、使用哪个设备、缓存保留多久。计算引擎加载权重、执行模型图并管理物理缓冲区。GoInfer 的生成循环与 llama.cpp 的逐步解码分工不同，见[计算后端](execution.md)。

```mermaid
flowchart TB
  A[OpenAI Chat / Anthropic Messages] --> TB[TB 鉴权与路由]
  TB -->|原生 provider| N[Runtime.Chat]
  TB -.独立部署.-> H[Infer HTTP / SSE]
  G[Go 应用] --> N
  G --> S[Runtime.ChatSession]
  subgraph I[Tingly Infer]
    N --> R[endpoint.run]
    H --> R
    S --> R
    D[目录快照 / 单模型 Open] --> E[模型实例与能力]
    E --> R
    P[资源配置与请求策略] --> R
    R --> Q[准入与 KV 租用]
    Q --> T[模板与输入编码]
    T --> C[GoInfer Generate]
    T -->|独立上下文| L[yzma / llama.cpp Decode]
    T --> B[Infer 动态批处理] --> L
    V[显存预算] --> E
    V --> L
    C --> O[增量解码与工具校验]
    L --> O
  end
  O -->|Result 与回调| TB
  O -->|独立模式| H
```

| 主题 | 维护范围 | 对应阶段 |
|---|---|---|
| [控制面](control.md) | 能力、策略、有效配置、拒绝语义和验收 | M6–M8 |
| [生命周期](lifecycle.md) | 目录、重载、排队、会话所有权与释放 | M2、M3、M8 |
| [计算后端](execution.md) | 自研参考模型、量化、GPU、FFI 和模型适配 | M0、M1、M4、M6、M7 |
| [生成与协议](generation.md) | 模板、思考、工具、流式报文和原生接入 | M1、M2、M5、M6 |
| [历史决策](decisions.md) | 早期选型、模型差异、阶段性限制和验收计划 | M0–M7 |

[运行说明](../README.md) · [原生构建](../NATIVE.md) · [llama.cpp 设备与模型](../LLAMA.md) · [提交与实测记录](../HISTORY.md)

[M9 资源管理](resources.md) · llama.cpp 会话、显存和调度
[M10 KV 前缀复用](prefix.md) · 调用方指定范围，Infer 匹配与释放
[M11 TB 原生启动与缓存用量](gateway-usage.md) · 共享模型、身份范围与双协议统计

## 尚未实施的管理能力

| 候选工作 | 需要底层暴露什么 | 最低验收条件 |
|---|---|---|
| 实测显存校准与模型淘汰 | 设备分配量、可释放对象、上下文峰值 | 两个模型争用资源时不驱逐在途请求，退让后可以恢复 |
| 批处理调优与优先级 | 可控单步执行、逐序列取消 | 混合长短请求比较首段延迟及吞吐，取消一个请求不影响其他序列 |
| TB 终端会话映射 | 可信租户、用户和会话标识 | 同一提供商下不同终端用户无法共享句柄 |

新能力须同时记录后端支持范围、策略拒绝路径、状态字段和验收证据。上游支持、构建成功与本机实测分别记录。
