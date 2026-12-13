# Tingly Infer 实验记录

在仓库根目录用 `git show <提交号>` 查看对应实现。当前运行方式见 [README](README.md)，
技术取舍见 [DESIGN](DESIGN.md)。后续实验请追加记录，保留原有测量条件。

| 日期 | 提交 | 验证范围 |
| --- | --- | --- |
| 2026-12-12 | `6f6158838` | M0，TinyStories 纯 Go 前向计算，llama.cpp 对照后端加载 Qwen2.5 |
| 2026-12-12 | `c436fcc54` | M1，GoInfer CPU 接入 Qwen2.5，多轮对话、采样、SSE 与 Box 客户端回归 |
| 2026-12-13 | `0ac8dfa62` | M2，摘要识别 Qwen3-0.6B，按请求启用思考，验证输出截断 |
| 2026-12-13 | `9df45a30c` | M2，双模型并行、目录重载、失败回滚、在途请求排空 |

## 2026-12-13 · M2

Linux amd64，CPU 配额 4 核，16 GiB 内存上限。Go 1.27.0，GoInfer v0.27.0，
int8int8 直接加载。权重为官方 Q8_0。未随仓库分发。

- Qwen3 单轮测试使用“只回答数字：1+1等于几？”。默认模式生成 7 tokens 后停止。
  开启思考，预算 2 时返回 length 和空文本，预算 256 时生成 206 tokens，
  返回可见答案 2 后停止。这里只验证模板、预算与输出处理。
- 独立进程从 Qwen2.5 启动，加入 Qwen3 后通过 SIGHUP 重载。Box 客户端的普通与
  SSE 请求均通过。两个模型并行回答“中国的首都是哪里？请简短回答。”，均答出北京。
  此时 /proc 中进程 VmHWM 为 1,395,228 KiB（约 1.33 GiB），包含加载过程。
  短请求的进程峰值不能代表满上下文或持续并发的内存需求。
- 损坏文件触发重载失败，两个原有模型仍列在 /v1/models 中。移除损坏文件及 Qwen2.5 后
  再次重载，Qwen2.5 请求返回 404，Qwen3 继续答出北京。SIGTERM 后退出码为 0。
- 自动化覆盖重复权重、部分加载失败清理及 SSE 排空。竞态检测仅运行目录、回滚和
  流式准入相关测试。网关验证范围为 internal/client，尚未经过完整鉴权与路由链路。

### 复查命令

在 infer 目录按 README 准备权重。设置 TINGLY_QWEN、TINGLY_QWEN3、
TINGLY_INFER_ASSETS 和 YZMA_LIB，缺少对应变量时真实模型用例会跳过。
可选对照构建需要 README 中指定版本的原生库。竞态检测需要本机 C 工具链。

```sh
CGO_ENABLED=0 go test -count=1 -v ./...
CGO_ENABLED=0 go test -count=1 -tags gguf ./...
CGO_ENABLED=0 go vet ./...
CGO_ENABLED=0 go vet -tags gguf ./...
CGO_ENABLED=1 go test -race -run 'TestDirectorySwap|TestDirectoryRejects|TestPrepare|TestStreamAdmission' .
```

下一步优先记录长上下文内存曲线与 P95 延迟，再决定 KV 复用和有界队列策略。
Qwen3.5 与完整 Inkling 权重仍待验收。

## M3 · 2026-12-13

| 提交 | 验证范围 |
| --- | --- |
| `7b83bef56` | Qwen3.5-0.8B 社区 Q8_0，中文、算术、重复中文独立请求 |
| `ae02b39f1` | Box 临时配置，真实路由与 OpenAI 工作进程，错误令牌拒绝、普通和流式回答 |
| `d99864f7c` | 并发、等待容量、取消、按模型监控和可选 CPU 批解码 |
| `f91ce8a39` | 工作进程鉴权、按模型与凭证隔离的 KV 会话、用量与前缀实验 |
| `f5f7a050a` | 请求截止时间覆盖排队和生成 |
| `9fdc9577c` | 单次长输入样本不输出百分位数 |
| `663541486` | Inkling 2 Mini 社区低比特权重、文本回答通道和真实生成 |
| `f78bf0046` | Qwen3.5 续聊与改写末轮的状态一致性 |
| `0d8023797` | 修复网关遗漏的独立流式用量事件，验证别名和用量禁用开关 |

### Qwen2.5 前缀与并发

Linux amd64，Xeon Platinum 8573C，4 核配额，Go 1.27，CGO_ENABLED=0。
固定 Q8_0，模型已加载，重复相同输入。计时包括模板、编码、预填充和生成一个 token，
不含 HTTP、排队和加载。每组先执行一次带缓存的基准请求，再交替运行无缓存和复用请求。
相同输入几乎完全命中前缀，是有利于缓存的特例。

| 输入 / 复用 | 对数 | 无缓存 | 复用 | Go 堆快照 |
| --- | --- | --- | --- | --- |
| 128 / 127 | 30 | 中位 572.06 ms，P95 720.64 ms | 中位 67.99 ms，P95 89.16 ms | 1119 MiB |
| 1056 / 1055 | 1 | 5.303 s | 84.35 ms | 841 MiB |
| 3032 / 3031 | 1 | 31.20 s | 299.55 ms | 1098 MiB |

最后一组与 Inkling 加载部分重叠。长输入只有单次观测，Go HeapAlloc 是采样时的堆占用，
不能推导 KV 字节数或进程峰值。另一次真实会话测试复用 38/39 tokens，回答一致。

两路并发各生成 32 tokens，独立执行 2.410 s，批解码 2.445 s。
合并 31 步共 62 tokens，贪心输出一致。仅一次对照，当前没有收益证据，保留默认关闭。

在 infer 目录按 README 设置 TINGLY_QWEN 后单独执行，避免其他推理作业干扰。

```sh
TINGLY_PROFILE=1 CGO_ENABLED=0 go test -count=1 -timeout 10m -run '^TestPrefixProfile$' -v .
CGO_ENABLED=0 go test -count=1 -run '^TestParallelCheckpoint$' -v .
CGO_ENABLED=1 go test -race -run 'TestWorkerAuth|TestHTTPDeadline|TestBoundedQueue|TestValidateCapacity|TestSessionOwnership|TestDirectorySwap|TestStreamAdmission|TestPrepareRollback' ./...
```

### 混合注意力与专家模型

Qwen3.5-0.8B 逐次对比使用会话与全新解码的回答、生成长度和结束原因。
首问 21 tokens，续聊 47 tokens 复用 23，替换最后一个问题后 47 tokens 复用 0。
三次结果与独立计算相同。改写历史允许退回重新计算，不能假设共享文本必然命中。

Inkling 2 Mini 使用 README 指定的 26.4B 参数社区量化文件，在 16 GiB 级 CPU 环境
独立运行。输入 28 tokens，生成 2 tokens，结果恰为数字 2，回调拼接相同，结束原因为 stop。
两次含校验及加载分别耗时 126.47 s、123.81 s。第二次以一秒间隔采样 /proc 中
VmHWM，最后一次读到 5,923,472 KiB，退出前最后一秒可能漏采。GoInfer 预估
加载预算 8.87 GiB。文件映射页可回收，短输入观测不能作为最低部署内存。
没有验证原版混合精度、图像、GPU、长文或任务准确率。

### 网关联调和验证范围

工作进程启用测试密钥 local，用临时 Box 配置将 local-chat 路由至 Qwen2.5。
错误模型令牌返回 401。修复前网关已计算用量，但提前跳过 choices 为空的尾部事件。
修复后普通和 SSE 文本一致，include_usage 请求只收到一条用量，合计与普通响应相同，
随后收到 [DONE]。内部协议测试还覆盖禁用输出时保留内部计量。此修复适用于
Box 的 OpenAI Chat 透传路径，未改变跨协议转换逻辑。

infer 默认及 gguf 构建均通过测试和 vet。三款 Qwen 使用真实权重，Inkling 单独执行。
新增的 Qwen3.5 会话测试单独复跑通过。竞态检测仅覆盖上列调度、鉴权和生命周期用例。
根模块运行 internal/protocol/stream 包与 README 的真实网关用例，未跑根仓库全量测试。

## M4 · 2026-12-13

| 提交 | 改动 |
| --- | --- |
| `4a2cb3ab7` | W8A8、W4A8 与 4 位输出表的算子选择和真实模型基准 |
| `aa03cde1f` | 可选 CUDA / Metal 后端、驻留检查与设备测试 |
| `347ce7bfd` | 禁用 GPU 跨请求隐式 KV 续用 |
| `e162d0c72` | Box infer connect、预检、幂等注册与真实网关联调 |
| `931e1a11e` | 验证加载后投影权重的实际精度 |

### CPU 量化对比

Linux amd64，Xeon Platinum 8573C，GOMAXPROCS=4，Go 1.27，CGO_ENABLED=0。
Qwen2.5-0.5B 官方 Q8_0。BenchmarkCPUChat 的 CPU 采样包含加载过程，
dotI8AVX512VNNI 占 62.93%，quantizeF32AVX2 占 12.58%。
下表的推理计时排除加载，37 个输入 token，48 个输出 token，计入预填充。
正序为同进程按表格顺序执行，反序为倒序逐个启动测试进程，各测 4 次。
单独启动三次 HTTP 工作进程，用相同输入和输出预算，完成一次生成后读取
/proc/PID/status 的 VmHWM。每个配置的内存数据只有一次观测。

| 配置 | 正序 tokens/s | 反序 tokens/s | 首段文本 ms 正序 / 反序 | 峰值 RSS KiB |
| --- | ---: | ---: | ---: | ---: |
| w8a8 | 20.59 | 30.04 | 213.8 / 151.2 | 683152 |
| w4a8 | 27.66 | 21.90 | 215.6 / 214.8 | 529444 |
| w4a8-head4 | 26.98 | 26.94 | 171.8 / 214.4 | 406528 |

短请求下峰值下降约 22.5% 和 40.5%。吞吐排名不稳定。三种配置的北京、巴黎问答
均通过，未验证困惑度或通用任务准确率。复测见 README，历史轮次使用 -benchtime=4x。

### GPU 和 Box 复查

Linux amd64 CUDA 与 Darwin arm64 Metal 均以 CGO_ENABLED=0 构建。
当前环境无 GPU，CUDA 二进制列出 cpu, cuda，但由于找不到 libcuda.so.1，
驻留失败，工作进程返回退出码 1。Metal 仅交叉编译。没有 GPU 吞吐或精度数据。

启用鉴权的 W4A8 工作进程和临时 Box 配置完成两次相同 CLI 注册。
另用新配置运行 infer connect 后启动独立 Box 前台进程，客户端用 Box 模型令牌
访问 local-chat，普通与 SSE 均返回“中国的首都是北京。”，总用量均为 44 tokens。
真实路由测试另覆盖无效模型令牌 401。模拟后端测试覆盖未启用鉴权、密钥错误、
重定向、设备不匹配、生成失败、别名冲突和重复注册。未修改用户的既有配置。

infer 默认和 gguf 套件、选定竞态检查、默认及 cuda 和 gguf 的 vet、
Box 的 internal/usecase、internal/command、cli/tingly-box 包测试通过。
本轮未复跑 Inkling 大权重或整个根仓库。硬件验收与 Box 真实路由复测命令见 README。

## M5 · 2026-12-13

| 提交 | 验证范围 |
| --- | --- |
| `8f459d2d4` | 工具定义、历史匹配、约束采样、结构化调用和 OpenAI 流式事件 |
| `e999f68d2` | 通过 Box 复用两种协议，验证普通调用、流式调用和工具结果回传 |
| `4e7c8c39f` | 工具选择、严格参数类型、XML 类型恢复、裸 JSON 与普通文本 |
| `e5ed85456` | 首 token 角色帧、Qwen3.5 原生 XML 和 Inkling 原生通道的强制调用 |

### 模型和网关实测

Qwen2.5-0.5B、Qwen3-0.6B 和 Qwen3.5-0.8B 使用各自固定摘要的真实权重，
均能生成 get_weather 调用和 Paris 参数。三者通过 required、流式指定函数、5 token
预算截断和结果回传。在用户消息与 assistant 调用后补入模拟的 25 摄氏度结果，
模型均在自然语言续答中使用该数值。Qwen3.5 另验证自动选择工具，检查点声明原生 XML。
这些是协议样例，不衡量工具选择准确率。测试没有连接天气服务。

单元测试对 Hermes JSON 与 Qwen XML 的每个字节切分点进行验证，另覆盖两个连续调用、
中途停止回调、错误名称、严格模式类型错误、无效历史、裸 JSON 和推理通道分离。
默认构建的离线测试、选定 race 检查、带 gguf 标签的三款 Qwen 真实权重套件和三种
构建配置的 vet 通过。CUDA 和 Metal 构建成功，未做设备推理测试。

使用临时目录和回环端口启动两个独立进程。Box 配置相同别名 local-chat 的 OpenAI 和
Anthropic 规则，均指向同一 Qwen2.5 工作进程。TestBoxToolBridge 通过两个路由，
检查普通报文、SSE 函数名与参数、结束事件和工具结果续答。首次联调遇到 SDK 回填
空 refusal 导致 400，加入空值兼容后使用原始 assistant 响应重放通过。复现见 README。

Inkling 2 Mini UD-IQ2_XXS 的自动模式在 3 分钟 HTTP 请求期限内未完成，未验收。
单独启动 TestInklingForcedTool，在原生 JSON 调用通道预填函数名，经语法约束生成
25 tokens，严格校验后得到 get_weather 和 {"city":"Paris"}。含加载 506.53 秒，
部分时间与 Qwen 回归共享 4 核配额。该用例验证 Go API 下的一次强制调用。
没有验证 Inkling 通过网关的完整多轮工具链路，默认网关超时也不适合该负载。

## M6 · 2026-12-13 · 原生后端与 TB 直连

| 提交 | 结果 |
| --- | --- |
| `2aa602c29` | Runtime.Chat 与 HTTP 共享并发、排队和关闭语义。GoInfer Qwen2.5 工具回归通过 |
| `5dc16c22b` | llama.cpp b13171 CPU 接入。Linux amd64，CGO_ENABLED=0，Qwen2.5、Qwen3、Qwen3.5 通过 TestLlamaTools。独立 worker 的健康检查和真实文本 SSE 通过 |
| `cf6168ec2` | TB 原生提供商。Qwen2.5-0.5B-Instruct Q8_0 分别选用 GoInfer 和 llama.cpp，通过 TestBoxToolBridge 的 OpenAI Chat 与 Anthropic Messages，覆盖普通、流式工具调用和多轮回传。未启动 Infer HTTP 服务 |

构建与复现见 [NATIVE.md](NATIVE.md)。TB 和独立 Infer 的 CGO 开关分开验证。
同一临时目录对照，原有 CGO_ENABLED=1 的 TB 两次均能打开数据库，CGO_ENABLED=0 的 TB
在 mattn/go-sqlite3 v1.14.47 的 static_mock.go 返回固定错误。保留原驱动和发布设置。
Go 1.26 默认工作区的注册测试、Go 1.27 native.work 的客户端和注册专项测试通过。
GPU 仅验证 CUDA 构建，未进行设备实测。

## M7 · 2026-12-13 · llama.cpp GPU 配置与权重扩展

| 提交 | 变更与实测 |
|---|---|
| `86bf678ac` | Inkling 2 Mini IQ2_XXS 强制工具调用返回 Paris，SmolLM2 135M Q8_0 流式文本返回 Paris，Qwen2.5 0.5B Q4_K_M 通过工具调用及结果回传 |
| `b2bab19ab` | 单设备选择、层数、KQV 与算子卸载开关，独立 Infer 与 TB 原生模式均拒绝缺失设备。新增 CPU/GPU 对照基准 |

Linux amd64，yzma v1.35.0，llama.cpp b13171 CPU。Infer 使用 CGO_ENABLED=0，单元测试和 go vet 通过。
设置六份权重后执行 TestQwen 和 TestLlama 系列，四个 Qwen 权重、SmolLM2 和 Inkling 均通过对应测试。
TB 使用 CGO_ENABLED=1、原 SQLite 驱动与 native.work，原生客户端专项测试通过。
Q4_K_M 在 TB 上运行 TestBoxToolBridge，OpenAI Chat 与 Anthropic Messages 的普通、流式和结果回传均通过。

BenchmarkLlamaChat/cpu-4 的 Qwen2.5 Q8_0 样本，Xeon Platinum 8573C、GOMAXPROCS=4、两次请求，
首段文本平均 303.7 ms，含初始化和预填充的输出速率 16.02 token/s，权重加载不计入。
这是本机短样本。机器没有可用 GPU，未验证实际卸载比例、数值一致性、显存峰值或加速比。
设备与模型复验见 [LLAMA.md](LLAMA.md)。

## M8 · 2026-12-13 · 控制面与能力声明

`a44414824` 统一 Runtime、CPU.Chat 和 HTTP 准入，增加后端能力、策略、状态和带身份的原生会话管理。设计入口见 [模块索引](.design/README.md)。

- Linux amd64，CGO_ENABLED=0，go test ./...、go vet ./... 通过。Qwen2.5 Q8_0 原生与 HTTP 会话第二次请求均复用 38 个 token。llama.cpp 的 Qwen2.5 工具测试、SmolLM2 流式问答通过。
- 独立 worker 配置 15 秒空闲期、最大输出 16 和禁用工具。/healthz 正确区分工具能力与禁用策略。预算 17 和带工具的流式请求均在首帧前返回 400。
- 启用竞态检测复测会话过期、策略准入、共享槽位、目录切换及有界排队。TB 沿用 CGO_ENABLED=1 的 native.work 构建，原生客户端专项测试和 Q4_K_M 双协议 TestBoxToolBridge 通过。
- 本轮没有增加 llama.cpp 跨请求会话、TB 用户身份映射或 GPU 真机结论。

## 2026-12-13 · M9

Linux amd64 CPU，Go 1.27.0，yzma v1.35.0，llama.cpp b13171。设计、开关和限制见 [.design/resources.md](.design/resources.md)。

| 提交 | 验证范围 |
|---|---|
| e111d4204 | Qwen2.5 Q8_0 显式 KV 会话。重复、缩短、修改、追加历史和冷启动输出相同。取消生成后句柄失效 |
| 74d45809f | 模拟设备验证并发预算、空闲量不足、设备隔离、LRU 与关闭归还。实际设备列表为空，验证了请求不存在的 GPU 时拒绝加载 |
| 72c0452af | Qwen2.5 Q8_0 双路长短输入，取消一路再复用。一次运行 23 次成功 Decode 中 8 次合批。次数随调度变化。TB 开启双路批处理，Q4_K_M 通过 OpenAI Chat 与 Anthropic Messages 工具回传 |

Infer 使用 CGO_ENABLED=0 运行 go test ./...、go vet ./... 和构建 CLI。竞态检查使用 CGO_ENABLED=1 go test -race ./...，未加载原生模型。真实模型测试单独运行。TB 沿用 CGO_ENABLED=1 和 native.work。尚未测量吞吐收益、CUDA 或 Metal 的显存峰值。

## 2026-12-13 · M10

[调用方指定范围的 KV 前缀复用](.design/prefix.md)。Linux amd64，GoInfer CPU 和 llama.cpp b13171 CPU 分别运行 TestPrefixCheckpoint，使用 Qwen2.5 0.5B Q8_0、512 token 窗口与 2 个前缀槽。同一测试输入首次复用 0 token，重复 46，改写 42，其他范围 0。对照冷启动文本一致。显式会话、取消和 llama 合批回归通过。无模型单元测试、go vet、竞态检查通过。未接入 TB 的身份策略，未在 GPU 上实测。

## 2026-12-13 · M11

[原生网关与缓存用量](.design/gateway-usage.md)。Linux amd64，task tb:start 加载 Qwen2.5 0.5B Q4 和托管 llama.cpp CPU 库，同配置重复启动成功。TestBoxCacheUsage 验证两个协议的普通响应和 SSE，62 个输入 token 重复请求均读 61、写 1。TestBoxToolBridge 工具与结果回传通过。Infer 单元测试、go vet、竞态检查与 TB 原生客户端、鉴权及注册相关测试通过。未做 cache_control 断点，未实测 GPU。
