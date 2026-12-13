# M0–M7 技术决策与验收计划（历史记录）

当前接口、能力与限制以[设计索引](README.md)中的主题文档为准。
2026-12-13 · 实验分支 experiment/tingly-infer

## 决策

Qwen 和 Inkling 默认使用纯 Go CPU 后端。Tingly Infer 负责请求校验、上下文预算、流式协议、
取消、限流和计量。通过 GoInfer 的公开 chat、tokenizer 和 decoder 包复用模板、
分词、量化算子、逐 token 生成和 KV 存储。包内可调用 OpenCPU 和 CPU.Chat。
[原生模式](../NATIVE.md) 通过 Runtime.Chat 接入 TB。独立进程通过现有 OpenAI Provider 接入 Box。TinyStories 保留为可逐层调试的数值基准。

GoInfer v0.27.0 要求 Go 1.27。infer 自带 go.work，与根模块的 Go 1.26 隔离。
Qwen CPU 默认使用 int8int8，直接加载校验过的 GGUF，避免在模型目录生成约 610 MiB 的
.giw 文件。代价是每次启动都需重新加载和转换。默认构建无需原生动态库。
指定 -backend llama -lib 选择 llama.cpp，默认 CPU，见 [GPU 配置](../LLAMA.md)。

| 路线 | 收益 | 代价和决定 |
| --- | --- | --- |
| [GoInfer v0.27.0](https://github.com/townsendmerino/goinfer/tree/v0.27.0) | 静态 CPU 构建，已有 Qwen 和 Inkling 算子 | 默认方案。锁版本并做真实模型回归，暂不 Fork |
| 纯 Go 从零实现各模型 | 可调试每个算子，跨平台构建简单 | 工作量集中在分词一致性、量化、SIMD、GPU 和模型变体。先作小模型数值基准 |
| 整体集成 [Ollama](https://github.com/ollama/ollama) | 已有模型分发和设备管理 | 与 Box 的服务管理职责重合。适合作对照提供商 |
| [GoMLX](https://github.com/gomlx/gomlx) | Go 图计算及不同执行后端 | 仍需逐架构适配权重、KV、量化。后续用于新算子原型 |
| [yzma v1.35.0](https://github.com/hybridgroup/yzma/tree/v1.35.0) + [llama.cpp b13171](https://github.com/ggml-org/llama.cpp/releases/tag/b13171) | Go 直接控制每批输入、每步解码和停止，使用已有 GGUF 算子 | 可选 CPU 和 GPU 后端。锁定动态库版本和模型哈希，需故障隔离时用独立工作进程 |

分发时需保留 GoInfer 和 aikit 的 MIT 声明，并核查其 NOTICE 与第三方许可。
上游升级先跑固定样本和性能基线。只有性能剖析确认热点、上游接口无法解决时
才维护小型补丁，记录基线提交、上游讨论、移除条件。打包前核查 yzma
Apache-2.0、llama.cpp MIT、各平台运行库与模型的许可和声明。当前不随仓库分发二进制或权重。

## 模型边界

| 模型及依据 | 架构差异 | 验收状态 |
| --- | --- | --- |
| [Qwen2.5-0.5B-Instruct](https://huggingface.co/Qwen/Qwen2.5-0.5B-Instruct/blob/main/config.json) | 24 层，14 个查询头，2 个 KV 头，头维 64，模型上下文 32768 | 官方 [Q8_0](https://huggingface.co/Qwen/Qwen2.5-0.5B-Instruct-GGUF) 中文单轮通过，默认窗口 2048 |
| [Qwen3-0.6B](https://huggingface.co/Qwen/Qwen3-0.6B/blob/main/config.json) | 28 层，16 个查询头，8 个 KV 头，头维 128；需处理思考模板 | 官方 Q8_0 已通过直接回答、开启思考和截断测试，默认窗口 2048 |
| [Qwen3.5-0.8B](https://huggingface.co/Qwen/Qwen3.5-0.8B/blob/main/config.json) | 线性注意力与全注意力混合，涉及循环状态 | 社区 Q8_0 交错请求、会话续聊和改写末轮均通过 |
| [Inkling 2 Mini](https://huggingface.co/thinkingmachines/Inkling-2-Mini) | 26.4B 总参数，24 层中间 12 层执行三次，每 token 共 48 次层计算，128 选 8 专家 | 社区 UD-IQ2_XXS 完整权重通过短文本冒烟测试 |

[Inkling 配置](https://huggingface.co/thinkingmachines/Inkling-2-Mini/blob/main/config.json)
包含局部 1024 窗口、全局注意力和视觉编码器。共享权重的各轮必须区分缓存状态。
3.4B 激活参数无法代表权重驻留成本。官方混合 NVFP4/MXFP8 权重约 20 GB，
本机使用约 7.9 GiB 的 [Unsloth GGUF](https://huggingface.co/unsloth/Inkling-2-Mini-GGUF)。
GoInfer 打开 DirectLoad 和 NativeExperts，保留支持的原始专家量化布局，
其余适用权重走 int4 路径。首次实验仅关闭思考时，32 个生成 token 内没有可见回答。
现在由服务端在模板末尾添加受信任的文本通道头，同时初始化对应的回复解析器。
限制 512 个位置、单并发、无持久 KV。原版混合精度、视觉、长上下文质量仍需单独验证。

## M3 调度、会话和网关

HTTP 层按模型分配执行槽和等待队列容量。队满、等待超限或同一会话正在执行时返回 429。
总期限包括排队和生成。取消经 context 传递，无法强制抢占正在执行的底层算子。
直接调用 CPU.Chat 的嵌入方自行控制并发。按模型限制 (并发数 + 会话数) × 窗口 ≤ 8192，
独立模型的预算相加，需额外考虑权重和切换期间的峰值。

默认不缓存。显式创建的随机会话句柄绑定当前模型实例与请求凭证摘要，
由解码器比较实际 token 前缀。空闲项按最近使用顺序淘汰，五分钟过期。
网关共享的提供商凭证无法区分终端用户，网关多租户接入前需由 Box 绑定调用身份，
禁止将可猜测的外部会话名直接用作缓存键。当前仅建议可信客户端直连时开启。

现有 Box OpenAI 路由已实测临时别名、模型令牌鉴权、普通请求和流式请求。
工作进程由使用者显式启动，/healthz 只报告状态。自动托管前仍需启动探测、崩溃恢复和排空策略。

## M2 模型目录和资源管理

模型 ID 由固定 SHA-256 决定，一个 ID 对应一个摘要。引入新量化版本时需要分配新 ID，
或改用摘要作为重用键。GoInfer 的内存检查与请求预算按配置窗口估算，Qwen 默认 2048，
避免 Qwen3 按完整窗口预估 8.89 GiB KV。这个配置没有限制整个进程的 RSS。

目录扫描先校验全部文件，再加载新增模型，保留已有模型和它们的并发限制。
遇到错误时只关闭新加载的部分。所有模型就绪后一次性更新路由和模型列表。
请求在互斥锁内取得当前版本并登记引用，推理期间不持有该锁。
重载线程等旧版本的全部请求结束后再关闭移除的模型。这样会短时间同时保留新旧权重，
需要预留额外内存。不同重载和关闭操作串行执行。服务未开放远程加载或文件管理接口。

## M1 实测

Linux amd64，Xeon Platinum 8573C，4 核配额，Go 1.27，CGO_ENABLED=0。
官方 Qwen2.5-0.5B-Instruct Q8_0 在纯 Go 后端通过中文多轮、取消、采样、长度和回调中断测试。
Box internal/client 的 TestTinglyInferChat 验证普通与 SSE 两种请求返回同一文本和总用量。
客户端传入完整历史，每次生成独立创建 KV。SSE 按可解码的 UTF-8 片段输出，
completion_tokens 统计解码器发出的 token，不计未发出的 EOS。对照后端会计入 EOS。

BenchmarkCPUChat 使用 37 token 的英文提示，生成 48 tokens，连续三次。
排除加载后平均首段可读文本 187.9 ms，单次总耗时 1.97 s，含预填充平均每秒输出 24.34 tokens。
本机直接运行 Go API 的小样本，不包含 HTTP 和排队。未测试 GPU 或多租户吞吐。
M1 时 Inkling 只在上游小型测试权重上验证了 Transformers 参考数值，未加载完整模型。

## 资源预算与早期 llama.cpp 对照实测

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
   P50/P95、峰值 RSS。已完成小模型五个 logits 对照、Qwen 客户端回归和三次 CPU 基准。
2. **Go 调度和内存**。已实现有界队列、按配置窗口准入和可选批解码。
   比较新建上下文和复用后清空 KV 的成本。交错运行两个租户样本，要求结果与独立请求一致，
   取消后容量可回收。保留已实现的同步 SSE 写入与取消，验证慢客户端背压，再做分块预填充，评估跨序列连续批处理。
   前缀缓存键包含租户、模型摘要、模板、适配器和 token 前缀。禁止跨租户复用。
3. **量化与设备**。对比 Q8_0、Q4_K_M 和平台原生后端。固定输入 128/1024、输出 128、
   并发 1/2/4。先比较正确率与内存，再选择 CPU 线程和 GPU 卸载层数。
   只有同条件吞吐提升且尾延迟、质量与内存符合目标时才默认启用优化。
4. **网关和管理服务**。沿用 provider API Base。由管理服务按需拉起独立进程，
   启动校验后注册，健康检查走真实生成，停机先摘除路由再排空。沿用已有工作进程鉴权，加入
   动态端口、失败退避和禁用开关。端到端测试覆盖客户端断连、429、崩溃重启和用量去重。
5. **大模型验收**。继续扩展 Qwen3.5、Inkling 文本和视觉。每个模型单独记录
   格式、模板、停止规则、设备、资源预算和回归样本。未验收的能力不在模型列表宣告。

## M4 量化与 GPU 接入决策

继续复用 GoInfer v0.27.0 与 aikit v2.2.1 的算子，通过配置选择投影和输出表布局。
当前 CPU 的 INT8 点积已经进入 AVX-512 VNNI。先验证降低权重带宽和驻留成本的收益。
三种模式均通过小样本，4 位权重可明显降低内存，但速度排序随运行轮次改变。
继续以 W8A8 为 CPU 默认值。分布式部署前应在目标机器固定频率、线程和内存条件，
分别测预填充、逐 token 解码和多并发排队，并增加罕见词、代码与长文本质量集。

GPU 后端随构建标签显式链接，版本与 decoder 一致。默认 CPU 二进制不加载驱动。
设备注册、驱动可用、模型驻留是不同状态。显式指定 CUDA 或 Metal 后，
加载必须满足实际后端一致、驻留成功、窗口足够。Go API 和 HTTP 均限制 GPU 同模型单并发，
避免争用时改走 CPU。禁用跨请求设备 KV 续用。不同模型仍可争用同一设备，
目前没有设备级显存调度。设备端预填充和部分算子仍可能使用主机。
保留已有 CPUOptions 与 OpenCPUWithOptions 的接口名，新增 Backend、Quant。
GPU 验收必须以真机 TestDeviceCheckpoint 和同条件基准为准。

Box 通过 infer connect 注册已启动的工作进程。预检只访问本机，禁用代理和重定向，
校验鉴权、就绪、后端及一次实际生成后，复用 Box 原有提供商存储和规则服务。
配置冲突直接拒绝。创建规则失败时尝试移除本次新增的提供商。提供商和规则跨存储，
无法保证进程崩溃时的事务原子性，不应并发修改同一份配置。
连接检查发生在注册时。自动拉起、运行时故障摘除及重启仍留给进程管理层。

## M5 工具调用解析与协议边界

识别工具调用要和模型的分词器、对话模板及结束标记一起处理。在 Infer 里保留一个
生成循环。聊天请求先将工具定义、历史调用及返回结果映射成 GoInfer 的 chat.Tool、
chat.Turn 和 chat.ToolCall。模板生成带可信标记的分段提示，工具描述、参数和返回值均为内容。
历史按 tool_call_id 匹配函数，拒绝重复 ID、未知结果和未完成的工具轮次。

| 阶段 | 复用能力 | Infer 的职责 |
| --- | --- | --- |
| 提示 | chat.RenderToolsSegments、tokenizer.EncodeSegments | 选择模板、校验历史、计算上下文预算 |
| 生成 | constrain.ToolCallsGrammar、Masker | 强制调用时为单次请求创建语法状态，按模型延迟缓存只读词表 |
| 回复 | tokenizer.Stream、chat.ReplySplitter、ProseStreamer、ParseToolCallsFor | 隔离推理通道，缓存不完整标记，校验调用并分配 ID |
| 输出 | 现有 eventStream、Box 的 OpenAI 与 Anthropic 转换器 | 普通与流式共用一次解析，按 index 关联函数和参数，统一计量和取消 |

Qwen 的自动模式优先使用检查点声明的原生格式，支持 Hermes JSON 和 Qwen XML。
强制模式选用可约束的 Hermes JSON。Inkling 使用独立的调用通道，函数参数键为 args。
GoInfer 公开的 server.NewHandler 会自行加载模型。这里复用其公开的 chat、constrain 和
decoder 包，保留已有工作进程的权重校验、队列、会话隔离和重载排空。

流式响应在首个生成 token 到达后提交角色事件。正文增量发送，工具片段先由模板解析器
收集。ChatML 解析器本身能容忍缺失尾标签，Infer 额外要求闭合后才发布调用。
参数验证成功后按调用发送标识和参数两个事件，不逐字节暴露可能无效的 JSON。
裸 JSON 和独立协议通道在回复末尾确认。流式事件发出后无法撤回，消费者应等整轮成功
结束再执行。生成或回调失败时沿用原有取消路径，已开始的流返回错误事件，不发送成功终止帧。

Box 的 OpenAI SDK 可能在重放时附带空 refusal、audio、function_call 和 custom。
只接受这些字段的空值，未声明字段仍拒绝。Anthropic 客户端走 Box 的 Messages 路由，
Infer 不启动第二个 HTTP 协议实现。执行工具的权限和副作用由调用方管理。
