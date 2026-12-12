# tingly-infer 技术决策与验收计划

2026-12-12 · 实验分支 experiment/tingly-infer

## 决策

采用局部复用。Go 实现服务、模型生命周期、调度、采样策略、取消和观测。
通过可替换的低层绑定复用 GGUF、分词、量化算子、设备执行和 KV 存储。
默认构建保留可独立运行的纯 Go 参考模型。两个后端共用请求协议和计量。
Qwen 路径含 C/C++ 动态库，部署时需明确标注。若目标平台禁止原生依赖，
目前只能运行 TinyStories，需单独推进 Go 量化内核。

| 路线 | 收益 | 代价和决定 |
| --- | --- | --- |
| 纯 Go 从零实现各模型 | 可调试每个算子，跨平台构建简单 | 工作量集中在分词一致性、量化、SIMD、GPU 和模型变体。先作小模型数值基准 |
| 整体集成 [Ollama](https://github.com/ollama/ollama) | 已有模型分发和设备管理 | 与 Box 的服务管理职责重合。适合作对照提供商 |
| [GoMLX](https://github.com/gomlx/gomlx) | Go 图计算及不同执行后端 | 仍需逐架构适配权重、KV、量化。后续用于新算子原型 |
| [yzma v1.35.0](https://github.com/hybridgroup/yzma/tree/v1.35.0) + [llama.cpp b13171](https://github.com/ggml-org/llama.cpp/releases/tag/b13171) | Go 直接控制每批输入、每步解码和停止，使用已有 GGUF 算子 | 选用。FFI 有 ABI 和崩溃风险，采用独立工作进程、固定版本组合和模型哈希 |

当前只导入 yzma 的 pkg/llama。为隔离其传递依赖，模块使用独立 go.work。
上游升级先跑固定样本和性能基线。只有性能剖析确认热点、上游接口无法解决时
才维护小型补丁，记录基线提交、上游讨论、移除条件。打包前核查 yzma
Apache-2.0、llama.cpp MIT、各平台运行库与模型的许可和声明。当前不随仓库分发二进制或权重。

## 模型边界

| 模型及依据 | 架构差异 | 验收状态 |
| --- | --- | --- |
| [Qwen2.5-0.5B-Instruct](https://huggingface.co/Qwen/Qwen2.5-0.5B-Instruct/blob/main/config.json) | 24 层，14 个查询头，2 个 KV 头，头维 64，模型上下文 32768 | 官方 [Q8_0](https://huggingface.co/Qwen/Qwen2.5-0.5B-Instruct-GGUF) 中文单轮通过，服务限制 2048 |
| [Qwen3-0.6B](https://huggingface.co/Qwen/Qwen3-0.6B/blob/main/config.json) | 28 层，16 个查询头，8 个 KV 头，头维 128；需处理思考模板 | 待独立验证分词、停止和思考输出 |
| [Qwen3.5-0.8B](https://huggingface.co/Qwen/Qwen3.5-0.8B/blob/main/config.json) | 线性注意力与全注意力混合，涉及循环状态 | 待验证状态恢复，不能套用全注意力内存公式 |
| [Inkling 2 Mini](https://huggingface.co/thinkingmachines/Inkling-2-Mini) | 26.4B 总参数，24 层中间 12 层执行三次，每 token 共 48 次层计算，128 选 8 专家 | 已调研，尚未加载 |

[Inkling 配置](https://huggingface.co/thinkingmachines/Inkling-2-Mini/blob/main/config.json)
包含局部 1024 窗口、全局注意力和视觉编码器。共享权重的各轮必须区分缓存状态。
3.4B 激活参数无法代表权重驻留成本。官方混合 NVFP4/MXFP8 权重约 20 GB，
建议先在 32 GB 以上设备测试 [GGUF](https://huggingface.co/ggml-org/Inkling-2-Mini-GGUF) 文本路径，
核查所选版本的循环层、模板和停止符，随后验证图像投影和多模态对齐。
当前机器 16 GiB，未验证 Inkling，也未假定某种量化能达到目标质量。

## 资源预算与本轮实测

全注意力 KV 字节数约为 2 × 层数 × KV 头数 × 头维 × 元素字节数 × 上下文 × 并发序列数。
Qwen2.5 FP16 每 token 12 KiB，2048 对应 24 MiB，32768 对应 384 MiB。
Qwen3-0.6B 每 token 112 KiB，8192 对应 896 MiB。实际准入还要加权重、运行时、
计算缓冲、其他进程和安全余量。混合模型按层类型和运行库实测值独立估算。

Linux amd64，Xeon Platinum 8573C，CPU 配额 4 核，内存上限 16 GiB。
Qwen 服务加载一次，逐请求新建上下文。日志显示权重映射 638.74 MiB、KV 24 MiB、
计算缓冲 153.76 MiB。三次请求后进程 VmHWM 760860 KiB。
映射、预留和实际驻留不同，不能直接相加推算 RSS。

用 Box 的 internal/client.NewOpenAIClient 请求本机 /v1，输入“中国的首都是哪里？请简短回答。”，
max_tokens 为 48。三次均返回“中国的首都是北京。”，总用量各 45 token。
客户端记录 2003、1593、1273 ms。这是非流式短请求样本，未覆盖网关入口、鉴权、
路由规则或负载均衡，不能当作首 token 延迟、稳定吞吐或质量评测。

## 深度优化顺序与验收

1. **可重复基线**。固定模型哈希、模板、系统提示、硬件和线程。建立中英文、代码、特殊符号、
   截断、取消样本。与同版本 llama.cpp 对比输入 token、首步 logits 和贪心输出。
   每组预热后测 30 次，分开记录加载、排队、首 token、预填充吞吐、解码吞吐、
   P50/P95、峰值 RSS。当前只完成小模型五个 logits 对照及 Qwen 冒烟测试。
2. **Go 调度和内存**。将当前单请求限流扩展为有界队列，按 token 预算准入。
   比较新建上下文和复用后清空 KV 的成本。交错运行两个租户样本，要求结果与独立请求一致，
   取消后容量可回收。先做分块预填充和 SSE 背压，再按不同序列 ID 做连续批处理。
   前缀缓存键包含租户、模型摘要、模板、适配器和 token 前缀。禁止跨租户复用。
3. **量化与设备**。对比 Q8_0、Q4_K_M 和平台原生后端。固定输入 128/1024、输出 128、
   并发 1/2/4。先比较正确率与内存，再选择 CPU 线程和 GPU 卸载层数。
   只有同条件吞吐提升且尾延迟、质量与内存符合目标时才默认启用优化。
4. **网关和管理服务**。沿用 provider API Base。由管理服务按需拉起独立进程，
   启动校验后注册，健康检查走真实生成，停机先摘除路由再排空。加入本机鉴权、
   动态端口、失败退避和禁用开关。端到端测试覆盖客户端断连、429、崩溃重启和用量去重。
5. **大模型验收**。依次扩展 Qwen3、Qwen3.5、Inkling 文本和视觉。每个模型单独记录
   格式、模板、停止规则、设备、资源预算和回归样本。未验收的能力不在模型列表宣告。
