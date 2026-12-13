# tingly-infer

Tingly Box 的实验性本地推理引擎。独立的 Go 1.27 模块，进入 infer 目录后使用自己的 go.work。
根项目保留原有工具链。架构和验收计划见 [模块设计索引](.design/README.md)，提交索引和实验结果见 [HISTORY.md](HISTORY.md)。

[M7 llama.cpp GPU 与模型清单](LLAMA.md) · [M6 原生直连 · 构建、注册、双协议验收](NATIVE.md) · [架构导读 · TB 如何调用本地模型、解析工具和回传结果](OVERVIEW.md)

[M5 独立工作进程架构图](architecture.svg)

## Task 构建与启动

[通过 TB 同时提供 OpenAI 和 Anthropic](NATIVE.md#一键启动) · [缓存用量口径](.design/gateway-usage.md)

进入 infer 后执行，或从仓库根目录用 `task -d infer`。需要 Go 1.27 和 Task v3（已验证 3.45.5）。

```sh
task --list
task tb:start                       # 原生 TB 双协议，默认使用 .local/qwen.gguf，需先准备模型
task example:qwen:fetch             # 可选，下载约 645 MiB 的 Q8_0 权重
task example:qwen                   # CPU 单轮问答，执行后退出
task llama:fetch                    # 按本机配置安装到 lib/b13171/
task llama:check                    # 无需模型，检查库和目标设备
task build                          # 本机默认配置
task start                          # 构建并启动，默认 127.0.0.1:18191
```

| 平台 | 默认构建 | 其他构建 |
|---|---|---|
| Windows | `task win` 或 `task win:cpu` | `task win:amd`、`task win:cuda` |
| macOS | `task mac` 或 `task mac:metal` | `task mac:cpu` |
| Linux | `task linux` 或 `task linux:cpu` | `task linux:amd`、`task linux:cuda` |

上述平台任务只构建。启动时用 TARGET 选择本机配置。模型路径按 MODEL、TINGLY_QWEN、.local/qwen.gguf 的顺序选择。LIB 可通过 YZMA_LIB 提供。

```sh
task llama:fetch TARGET=win:amd
task llama:check TARGET=win:amd
task start TARGET=win:amd MODEL=C:/models/qwen.gguf
# macOS 默认 Metal，在 Mac 上运行 task llama:fetch 后可直接 task start
task start TARGET=linux:cpu MODEL=/path/to/qwen.gguf -- -port 18192 -sessions 1
task build TARGET=mac:cpu CPU_ARCH=amd64
```

task start 自动发现 [lib/ 内的对应动态库](LLAMA.md#动态库安装)。CPU 未安装时使用 GoInfer，已安装时可用 LIB=none 强制使用 GoInfer。GPU 默认请求卸载全部层。AMD 指显卡，支持 HIP/ROCm 或能识别 Radeon/AMD 的 Vulkan 设备。找不到匹配设备时启动报错。更多说明见[平台设计](.design/execution.md#task-平台构建)和[示例](script/example/README.md)。

## M8 管理策略

[控制面与能力声明](.design/control.md) · [模型、队列与原生会话](.design/lifecycle.md)

独立服务示例参数为 `-sessions 1 -session-ttl 2m -max-output-tokens 256 -disable-tools`。
在支持会话的 GoInfer CPU 或 llama.cpp 模型上使用。GET /healthz 查看 capabilities、policy、sessions 和 queue。
Go 调用者可用 Runtime.Status() 和 Directory.Status()。TB 原生端支持环境变量
TINGLY_INFER_MAX_OUTPUT_TOKENS、TINGLY_INFER_DISABLE_TOOLS、TINGLY_INFER_DISABLE_THINKING。
TB 原生模式可按鉴权范围自动复用前缀，显式 KV 会话仍由调用方管理。
Go 调用方可用 [PrefixSlots 和 ChatOptions.Prefix](.design/prefix.md) 在指定范围内自动复用 KV。Scope 由调用方确定，SessionID 可选。默认关闭。

## 纯 Go 运行 Qwen2.5

从仓库根目录执行。使用官方 Qwen2.5-0.5B-Instruct Q8_0 GGUF（约 645 MiB）。
启动时校验文件哈希。GoInfer 直接加载权重，不写入 .giw 缓存。CPU 路径使用 Go 和汇编，
无需 llama.cpp、CGO 或外部推理服务。Linux amd64 已验证。

```sh
cd infer
mkdir -p .local
cd .local
curl -fL https://huggingface.co/Qwen/Qwen2.5-0.5B-Instruct-GGUF/resolve/main/qwen2.5-0.5b-instruct-q8_0.gguf -o qwen.gguf
cd ..
export TINGLY_QWEN="$PWD/.local/qwen.gguf"
CGO_ENABLED=0 go test -count=1 ./...
CGO_ENABLED=0 go build -o tingly-infer ./cmd/tingly-infer
./tingly-infer -model "$TINGLY_QWEN"
```

另开终端验证多轮对话与流式用量。去掉 stream_options 并设置 stream=false 可获得普通 JSON。

```sh
curl -fsS http://127.0.0.1:18191/v1/models
curl -fsSN http://127.0.0.1:18191/v1/chat/completions \
  -H 'Content-Type: application/json' \
  -d '{
    "model":"qwen2.5-0.5b-instruct",
    "messages":[
      {"role":"system","content":"你是助手。"},
      {"role":"user","content":"我的名字是小明。"},
      {"role":"assistant","content":"你好，小明。"},
      {"role":"user","content":"我的名字是什么？只回答名字。"}
    ],
    "max_tokens":12,"stream":true,"stream_options":{"include_usage":true}
  }'
```

每次传入完整对话，可选一条开头的 system。普通对话由 user 和 assistant 交替，末条为 user。
仅支持文本。默认贪心解码，可设置 temperature（0–2）、top_p（0–1，0 关闭）和 seed。
max_tokens 与 max_completion_tokens 二选一，默认 64。模板、历史和输出预算合计最多
2048 tokens，HTTP 请求体上限 32 KiB。默认每个模型同一时刻执行一个 Qwen 请求，繁忙返回 429。
工具接口见下节。暂不支持图像。跨请求 KV 复用默认关闭。未知字段返回 400。

Go 调用方可直接使用 OpenCPU 和 CPU.Chat。回调收到完整 UTF-8 文本片段，返回错误可中止生成。
传 nil 回调只读取最终 Result。请求结束后再关闭模型。基准测试在 infer 目录执行，
需设置 TINGLY_QWEN，排除权重加载，吞吐包含预填充。

```sh
CGO_ENABLED=0 go test -run '^$' -bench CPUChat -benchtime=3x .
```

## 工具调用和流式响应

GoInfer 后端使用 `POST /v1/chat/completions`。Infer 只生成结构化调用，
调用方负责权限检查、执行、超时和结果回传。TinyStories不支持工具。
下例在已启动、配置了鉴权的 Qwen2.5 工作进程上运行，测试不访问天气服务。

```sh
curl -N http://127.0.0.1:18191/v1/chat/completions \
  -H "Authorization: Bearer $TINGLY_INFER_API_KEY" \
  -H 'Content-Type: application/json' -d '{
    "model":"qwen2.5-0.5b-instruct",
    "messages":[{"role":"user","content":"Call get_weather with city Paris. Use the tool."}],
    "tools":[{"type":"function","function":{
      "name":"get_weather","description":"Get current weather in a city.",
      "parameters":{"type":"object","properties":{"city":{"type":"string"}},"required":["city"]}
    }}],
    "tool_choice":"required","max_tokens":80,
    "stream":true,"stream_options":{"include_usage":true}
  }'
```

普通响应请删除 stream_options 并将 stream 设为 false。纯调用的 message.content 为 null，
message.tool_calls 的 function.arguments 为 JSON 字符串。下一轮保留原 tools 和 messages，
追加完整的 assistant 消息及每个调用对应的工具结果，把 tool_choice 切换为 auto。
下面的 ID 必须替换为本轮响应里的实际 ID。

```json
[
  {"role":"assistant","content":null,"tool_calls":[{"type":"function","id":"call_example","function":{"name":"get_weather","arguments":"{\"city\":\"Paris\"}"}}]},
  {"role":"tool","tool_call_id":"call_example","content":"Paris: 25 degrees Celsius."}
]
```

- tool_choice 默认 auto，允许文本或函数调用。none 仅适用于无工具历史的请求。
  required 或 `{"type":"function","function":{"name":"get_weather"}}` 将生成限制为一次调用，
  需要关闭 enable_thinking。强制模式不支持的语法或配置会返回 400。
- 最多 64 个不同名的 function，名称限 1–64 个英文字母、数字、下划线或连字符。
  参数必须是 JSON 对象。默认检查名称和参数形状，调用方仍须验证业务字段。
  function.strict 为 true 时使用 GoInfer JSON Schema 子集校验最终参数，
  仅支持闭合对象等可编译约束。声明无法编译时拒绝请求。
- 多个调用按 index 区分。parallel_tool_calls 为 false 时拒绝第二个调用。
  同一对话的调用 ID 不能重复。每个调用都要有一个对应结果，允许乱序回传。
- 首个解码 token 到达时发送角色帧。普通文本持续发送，可能构成标签的后缀暂存。
  ChatML 每个调用闭合并校验后发送名称和参数两个 delta。Inkling 通道与裸 JSON
  在回复结束时解析。按 index 拼接 arguments，使用首片的 id 和 name。
  收到 finish_reason=tool_calls 和正常终止标记后再执行。请求用量时，最后一条 JSON
  事件的 choices 为空，随后是 [DONE]。length、错误事件或断流均不应触发执行。
- Go 调用方使用 ChatOptions.Tools、ToolChoice、OnToolCall 和 Result.ToolCalls。
  文本回调只接收可见正文。回调返回错误会停止本次生成。Message 已扩展，Go 代码请用具名字段。

### 通过 Box 使用 Anthropic Messages

Infer 提供 OpenAI Chat 报文。Box 复用已有的请求转换和 SSE 转换，同一工作进程服务两种客户端。
按下文的 infer connect 注册后，在 Box 启动前为同一个提供商再建一条 Anthropic 规则。
以下命令沿用接入示例的 cfg、端口和模型。已有同名规则时跳过。

```sh
"$cfg/tingly-box" --config-dir "$cfg" rule add --scenario anthropic \
  --request-model local-chat --provider tingly-infer-18191 --model qwen2.5-0.5b-instruct
```

客户端向 Box 的 `/tingly/anthropic/v1/messages` 发送 tools 和 input_schema，
通过 tool_use / input_json_delta 读取调用，将 tool_result 放入下一条 user 消息。
OpenAI 客户端使用 `/tingly/openai/v1/chat/completions`。两者都用 Box 模型令牌，
不向终端客户端分发工作进程密钥。联调时在 infer 目录执行下列命令，端口为 Box 服务端口。
仅指定隔离的测试网关，令牌由环境变量传入。缺少权重变量时测试会跳过对应模型。

```sh
CGO_ENABLED=0 go test -count=1 -run '^TestToolCheckpoint$' -v .
# 预先设置 TINGLY_TOOL_BOX_TOKEN 为临时 Box 的模型令牌
TINGLY_TOOL_BOX_PORT=18477 CGO_ENABLED=0 go test -count=1 -run '^TestBoxToolBridge$' -v .
```

## 纯 Go 运行 Qwen3

从仓库根目录执行。使用 [Qwen3-0.6B 官方 GGUF](https://huggingface.co/Qwen/Qwen3-0.6B-GGUF)。
文件名可更改，SHA-256 和模型 ID 在 catalog.go 中绑定。仅从可信来源加载，运行期间请勿替换文件。

```sh
cd infer
mkdir -p .local
export TINGLY_QWEN3="$PWD/.local/qwen3.gguf"
curl -fL https://huggingface.co/Qwen/Qwen3-0.6B-GGUF/resolve/main/Qwen3-0.6B-Q8_0.gguf -o "$TINGLY_QWEN3"
CGO_ENABLED=0 go test -count=1 -run TestQwen3Checkpoint -v .
CGO_ENABLED=0 go run ./cmd/tingly-infer -model "$TINGLY_QWEN3"
```

请求使用模型 ID `qwen3-0.6b`。默认关闭思考，可按请求启用。只返回最终答案。
生成预算与用量包括模型的思考 token。若预算在思考时耗尽，响应可能为空并标记
`finish_reason=length`，此时可增大 max_tokens 或关闭思考。Qwen2.5 不接受开启思考。

```sh
curl -fsSN http://127.0.0.1:18191/v1/chat/completions \
  -H 'Content-Type: application/json' \
  -d '{"model":"qwen3-0.6b","enable_thinking":true,"max_tokens":256,
       "messages":[{"role":"user","content":"只回答数字：1+1等于几？"}],
       "stream":true,"stream_options":{"include_usage":true}}'
```

## Qwen3.5 文本模型

使用 [Unsloth 的 Qwen3.5-0.8B Q8_0](https://huggingface.co/unsloth/Qwen3.5-0.8B-GGUF) 社区量化文件，接口 ID 为 `qwen3.5-0.8b`。仅支持文字，使用与 Qwen3 相同的思考开关。以下命令在 infer 目录执行。

```sh
mkdir -p .local
export TINGLY_QWEN35="$PWD/.local/qwen35.gguf"
curl -fL https://huggingface.co/unsloth/Qwen3.5-0.8B-GGUF/resolve/main/Qwen3.5-0.8B-Q8_0.gguf -o "$TINGLY_QWEN35"
CGO_ENABLED=0 go test -count=1 -run TestQwen35Checkpoint -v .
CGO_ENABLED=0 go run ./cmd/tingly-infer -model "$TINGLY_QWEN35"
```

## Inkling 2 Mini 文本实验

只接受 [Unsloth 社区量化](https://huggingface.co/unsloth/Inkling-2-Mini-GGUF) 的
UD-IQ2_XXS 单文件（8,486,237,632 字节）。在 infer 目录执行，先确认磁盘和内存余量。
SHA-256 与 catalog.go 中的值一致才可加载。运行时不得原地覆盖映射文件。

```sh
mkdir -p .local/inkling
export TINGLY_INKLING="$PWD/.local/inkling/ink.gguf"
curl -fL https://huggingface.co/unsloth/Inkling-2-Mini-GGUF/resolve/main/Inkling-2-Mini-UD-IQ2_XXS.gguf -o "$TINGLY_INKLING.part" &&
  echo "2f953a44281cf861b19ccfdb2ce65f7648e1e92bda4af3729893604fd907c544  $TINGLY_INKLING.part" | sha256sum -c - &&
  mv "$TINGLY_INKLING.part" "$TINGLY_INKLING"
CGO_ENABLED=0 go test -count=1 -timeout 15m -run '^TestInklingCheckpoint$' -v .
CGO_ENABLED=0 go build -o tingly-infer ./cmd/tingly-infer
./tingly-infer -timeout 15m -model "$TINGLY_INKLING"
```

建议单独启动，避免与其他权重争用内存。使用 `inkling-2-mini-iq2-xxs`，
输入模板和生成合计最多 512 tokens，要求 `-parallel 1 -sessions 0`，不支持批处理、
开启思考或图像。预填文本回答通道以减少短生成预算下的空响应。
首次加载可能需要几分钟，-timeout 仅约束请求。短算术样本验证加载、文本回调和停止，
请勿据此推断低比特模型的任务质量。

## 量化和设备选择

在 infer 目录运行。默认构建仅链接 CPU。显式选择设备，未编入后端、加载后未驻留或
设备窗口不足时拒绝启动。`-list-backends` 列出已编译的实现，设备可用性要通过实际加载确认。
`/healthz` 的每个模型都包含 backend、resident 和 quant。resident 表示 GPU 解码器已驻留，
CPU 返回 false。以下选项适用于 GoInfer 的单文件和目录模式。

| -quant | 用途 |
| --- | --- |
| auto | CPU 上的 Qwen 用 w8a8，GPU 上的 Qwen 用 w4a8，Inkling 保留原始专家布局 |
| w8a8 | INT8 权重和激活，CPU 默认精度。Metal 不接受该选项 |
| w4a8 | 4 位投影权重，CPU 使用 W4A8 算子，保留 8 位嵌入与输出表 |
| w4a8-head4 | 嵌入与输出表也用 4 位，可能降低罕见词准确率 |

这些选项控制加载时的布局。磁盘上的 GGUF 摘要和模型 ID 不变。
GPU 使用各自的设备内核，quant 表示加载配置，不保证每个算子均使用同种精度。
Inkling 仅接受 auto 或 w4a8，状态中显示 w4a8-native-experts，目前仅支持 CPU。

```sh
# Linux NVIDIA 主机，需要可用的驱动与 libcuda.so.1
CGO_ENABLED=0 go build -tags cuda -o tingly-infer ./cmd/tingly-infer
./tingly-infer -list-backends
# 在 Apple Silicon Mac 上改用下列构建
CGO_ENABLED=0 go build -tags metal -o tingly-infer ./cmd/tingly-infer
```

GPU 限制为单模型单执行槽，不开启 CPU 批处理和跨请求会话，可设置等待队列。
设置好上文的 TINGLY_QWEN 后，在目标设备选择 cuda 或 metal 进行验收。
测试会检查实际后端、驻留与中文回答。对比时使用相同的 w4a8，保持模型和输入相同。

```sh
export TINGLY_GPU=cuda
CGO_ENABLED=0 go test -count=1 -tags "$TINGLY_GPU" -run '^TestDeviceCheckpoint$' -v .
CGO_ENABLED=0 go test -tags "$TINGLY_GPU" -run '^$' -bench '^BenchmarkGPU$' -benchtime=10x .
CGO_ENABLED=0 go test -run '^TestQuantProfiles$' -bench '^BenchmarkQuant$' -benchtime=10x .
```

## 使用 Box CLI 接入

在仓库根目录构建本分支的 Box，并在 infer 目录按上节构建对应设备的工作进程。
下面以 CPU 为例，CUDA 或 Metal 时将两处 cpu 同时改成对应后端。
只向受信任的本机进程提供密钥。示例使用临时配置，密钥会作为提供商凭证保存在该配置中。

```sh
cfg=$(mktemp -d)
go build -o "$cfg/tingly-box" ./cli/tingly-box
(cd infer && CGO_ENABLED=0 go build -o tingly-infer ./cmd/tingly-infer)
export TINGLY_INFER_API_KEY="$(openssl rand -hex 32)"
./infer/tingly-infer -model "$TINGLY_QWEN" -backend cpu -quant w4a8 -queue 2 &
worker=$!
# 等待 serving 启动日志后执行
"$cfg/tingly-box" --config-dir "$cfg" infer connect --model qwen2.5-0.5b-instruct --alias local-chat --backend cpu --quant w4a8
unset TINGLY_INFER_API_KEY
"$cfg/tingly-box" --config-dir "$cfg" start --no-daemon --browser=false --host 127.0.0.1
# 结束 Box 后关闭工作进程
kill -TERM "$worker"
```

`infer connect` 只连接 127.0.0.1，默认端口 18191，可用 --port 指定。
它要求未鉴权访问返回 401，再核对模型、可选后端和量化约束，并执行一次单 token 生成。
成功后创建或复用 tingly-infer-端口号 提供商，添加 OpenAI 规则。相同配置可重复执行，
冲突时不会覆盖原绑定。后端和量化约束只在注册时检查，更换工作进程后应再次验证。
持久使用时指定自己的配置目录，在启动 Box 前注册。工作进程需要单独管理。
客户端用 Box 模型令牌调用 `/tingly/openai/v1/chat/completions`，模型填写 `local-chat`。

## 同时提供多个模型

将需要的权重放入 infer/.local 目录。从 infer 目录启动独立二进制，便于向服务进程发送信号。
目录模式与 -model、-lib 互斥。仅加载目录顶层的 .gguf 普通文件，忽略其他扩展名。
请使用单独的可信目录，避免在扫描和加载过程中修改文件。支持的模型如下。

| 权重 | 接口模型 ID | 思考模式 |
| --- | --- | --- |
| Qwen2.5-0.5B-Instruct Q8_0 | qwen2.5-0.5b-instruct | 关闭 |
| Qwen3-0.6B Q8_0 | qwen3-0.6b | 默认关闭，可逐请求开启 |
| Qwen3.5-0.8B Q8_0 | qwen3.5-0.8b | 默认关闭，可逐请求开启 |
| Inkling 2 Mini UD-IQ2_XXS | inkling-2-mini-iq2-xxs | 固定文本回答，单并发，禁用会话 |

```sh
CGO_ENABLED=0 go build -o tingly-infer ./cmd/tingly-infer
./tingly-infer -model-dir "$PWD/.local" &
worker=$!
```

等待启动日志出现后执行 `curl -fsS http://127.0.0.1:18191/v1/models`。
按返回的 ID 发送请求。默认每个模型可同时处理一个请求，超过该模型的并发限制返回 429。
所有已加载的权重都驻留在内存中。

Unix 上可在同一终端执行 `kill -HUP "$worker"` 重新扫描目录。先将下载完成的文件从
.part 改名为 .gguf，或把待移除的 .gguf 改名为 .disabled。收到成功日志后再进行下一次修改。
空目录、重复模型、符号链接、未知摘要和加载错误都会拒绝本次变更，旧服务继续工作。
已移除模型的新请求返回 404，进行中的请求可继续完成。其他系统可重启服务，
或在 Go 中使用 OpenDirectory 和 Directory.Reload。结束进程用 `kill -TERM "$worker"`。

双模型集成测试会在临时目录中创建硬链接，跨文件系统时复制文件，最多需要约 1.3 GiB 临时空间。

```sh
export TINGLY_QWEN="$PWD/.local/qwen.gguf" TINGLY_QWEN3="$PWD/.local/qwen3.gguf"
CGO_ENABLED=0 go test -count=1 -v -run '^TestDirectoryCheckpoints$' .
```

## 接入 Tingly Box

服务仅监听回环地址，默认未启用鉴权，适用于可信本机环境。网关不会自动启动该进程。
在同一网络命名空间内添加 OpenAI 兼容提供商，API Base 填
`http://127.0.0.1:18191/v1`，模型填 `qwen2.5-0.5b-instruct`，若客户端要求密钥可填
占位符 `local`。在仓库根目录运行以下测试验证 Box 客户端对普通与流式响应的解析。
需要已在默认端口提供纯 Go Qwen2.5 模型。

```sh
TINGLY_INFER_LIVE=1 go test -count=1 -run '^TestTinglyInferChat$' ./internal/client
```

## llama.cpp 后端

通过 yzma 动态加载 llama.cpp b13171，默认 CPU，支持白名单内的 Qwen、SmolLM2 和 Inkling，详见 [模型与 GPU 配置](LLAMA.md)。关闭默认服务后，在 infer 目录执行。
动态库具有本机代码执行权限，仅从可信来源获取，核对哈希后在私有目录解压。

```sh
# Linux x64 示例
task llama:fetch TARGET=linux:cpu
task llama:check TARGET=linux:cpu
export YZMA_LIB="$PWD/lib/b13171/linux-amd64-cpu" TINGLY_QWEN="$PWD/.local/qwen.gguf"
CGO_ENABLED=0 go test -count=1 -run "TestQwen|TestLlama" .
CGO_ENABLED=0 go run ./cmd/tingly-infer -backend llama -lib "$YZMA_LIB" -model "$TINGLY_QWEN"
```

llama 支持多轮、流式、工具和 -model-dir。使用 GGUF 原始量化，默认每次创建独立上下文，显式会话可复用 KV，见 [.design](.design/resources.md)。GPU 卸载通过 -gpu-layers 显式开启。

TinyStories 仅支持单条 user 消息、贪心解码、非流式请求。
TinyStories 使用模型名 stories260K，最大总预算为 512 tokens，支持两个并发请求。

## 纯 Go 验证模型 · TinyStories

默认构建用标准库在 CPU 上运行
[karpathy/tinyllamas](https://huggingface.co/karpathy/tinyllamas/tree/main/stories260K)
中的 stories260K。适合验证英文故事续写和网关协议。它没有经过指令微调。

从仓库根目录启动，两个示例使用同一端口，请分别运行。

需要 Go 1.27 和 curl。两份文件合计约 1 MiB，首次下载后可离线运行。
加载时校验 SHA-256，仅接受下列配套文件。使用或分发模型前请查阅上游许可。

```sh
cd infer
base=https://huggingface.co/karpathy/tinyllamas/resolve/main/stories260K
curl -fL "$base/stories260K.bin" -o stories260K.bin
curl -fL "$base/tok512.bin" -o tok512.bin
TINGLY_INFER_ASSETS="$PWD" go test ./...
TINGLY_INFER_ASSETS="$PWD" go test -bench=Stories -benchmem .
go run ./cmd/tingly-infer
```

另开终端验证模型发现与生成。

```sh
curl -fsS http://127.0.0.1:18191/v1/models
curl -fsS http://127.0.0.1:18191/v1/chat/completions \
  -H 'Content-Type: application/json' \
  -d '{"model":"stories260K","messages":[{"role":"user","content":"Once upon a time"}],"max_tokens":48}'
```

续写应以 `, there was a little girl named Lily.` 开始，输入 5 个 token，输出 48 个。
不设置 TINGLY_INFER_ASSETS 时，测试会跳过需要真实权重的用例。

## 调度与容量

独立 CPU 服务与目录模式都接受下列选项。示例命令在 infer 目录运行。

```sh
./tingly-infer -model .local/qwen.gguf -parallel 2 -queue 4 -queue-timeout 10s -context 4096
curl -fsS http://127.0.0.1:18191/healthz
```

- `-parallel` 每个模型 1–4 个并发请求，默认 1。不同模型各有独立容量。
- `-queue` 每模型最多等待 0–128 个请求，默认 0。队列满或等待超时返回 429 和 Retry-After。
  默认等待 10 秒，最长 1 分钟。客户端取消会释放等待位置。
- `-context` 包含模板的上下文预算，默认 2048。每个模型最多预留 8192 个 token 位置。
  这是逻辑准入上限，不能替代操作系统内存限制。
- `-batch` 显式合并同模型并发请求的解码步骤，需要至少两个执行位置。GoInfer 独立预填充，llama.cpp 支持分块预填充与生成合批，显式会话单独执行。
  遇到不支持的架构会拒绝加载。小模型默认关闭，先实测再启用。

/healthz 返回每个模型当前执行数、等待数、并发及队列上限、上下文和批处理状态，
不执行生成。执行端到端测试需在仓库根目录设置 TINGLY_INFER_LIVE=1，
并在隔离环境以 TINGLY_INFER_API_KEY=local 启动默认端口的 Qwen2.5 服务。
可选 TINGLY_TEST_BACKEND 和 TINGLY_TEST_QUANT 检查实际加载配置。

```sh
TINGLY_INFER_LIVE=1 go test -count=1 -run '^TestLocalInferenceGateway$' ./internal/servertest
```

## 会话缓存和鉴权

对接网关前，建议在工作进程的环境中配置 `TINGLY_INFER_API_KEY`，并在 Box 的提供商密钥中使用同一值。
设置后所有路由要求匹配的 Bearer 凭证。空值拒绝启动。公开的本机示例默认未设置该变量。
网关联调测试使用临时配置和占位符 local，隔离测试进程必须使用相同值。

```sh
./tingly-infer -model .local/qwen.gguf -sessions 2 -parallel 2 -queue 4
```

客户端首次请求加 `X-Tingly-Infer-Session: new`，保存响应同名头中的随机句柄。
后续请求携带该句柄、相同授权凭证和完整历史。仅重用相同 token 前缀。
缓存命中数见 `usage.prompt_tokens_details.cached_tokens`，流式请求需开启 include_usage。
无会话头时不使用缓存。句柄属于敏感凭证，不要记录或跨用户共享。网关转发此头并非默认能力。

每个模型最多保留 -sessions 指定数量的会话，含正在执行的会话。
容量不足时淘汰最久未使用的空闲项，全部在用或同一会话并发访问返回 429。
空闲达到 -session-ttl（默认五分钟）、模型卸载或生成失败后缓存失效。收到 409 时使用 new 重试。
模型限制为 `(parallel + sessions) × context ≤ 8192`。仅在可信本机按需开启。

### 手动配置 Box 路由

以下示例会在当前 Box 配置中增加提供商和规则。只在独立测试配置中使用示例占位密钥，
生产凭证请通过受保护的配置界面填写。使用已存在的提供商时，跳过第一条命令。
路由示例指向默认端口的 Qwen2.5。模型切换后请相应更新绑定。

```sh
tingly-box provider add tingly-infer http://127.0.0.1:18191/v1 local openai
tingly-box rule add --scenario openai --request-model local-chat --provider tingly-infer --model qwen2.5-0.5b-instruct
```

客户端向 Box 的 `/tingly/openai/v1/chat/completions` 发送请求，选择 `local-chat`，
使用 Box 模型令牌。网关使用提供商凭证访问推理工作进程，两种令牌用途不同。
`TestLocalInferenceGateway` 在临时配置里建立同样的规则，并验证错误令牌、普通响应、SSE 和用量。
未配置模型的 404、过载的 429 和超时均应由调用方处理。

### 请求超时

`-timeout` 控制队列与生成的总时限，默认 3m，可取 1s 到 1h。
超时发生在流式输出前会返回 HTTP 504，已开始的 SSE 返回错误事件。
调整耗时较长的模型时，请同步设置网关和应用侧超时。

### Inkling 工具调用实验

使用上文的 TINGLY_INKLING 权重运行
`CGO_ENABLED=0 go test -count=1 -timeout 15m -run '^TestInklingForcedTool$' -v .`。
在本机仅验证了原生通道的单工具 required 调用，含加载约 507 秒。
auto 实测触发 3 分钟请求期限。暂不建议在默认网关时限下使用 Inkling 工具调用。
