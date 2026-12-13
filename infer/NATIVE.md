# Tingly Infer 原生调用

Go 1.27，CGO_ENABLED=0。用 Open(path, CPUOptions{}) 创建 Runtime，
通过 Backend.Chat(ctx, messages, options, emit) 传入完整历史及正数 MaxTokens。
emit 接收可见文本，ChatOptions.OnToolCall 接收校验后的函数调用。
回调返回错误会停止解码。最终 Result 包含全文、调用、用量和停止原因，流式调用方不要重复输出全文。
同一个 Runtime 的 Handler 和 Chat 共享排队与并发额度。停止接收请求后在回调外调用 Close，等待在途调用退出。

## llama.cpp

Open 的 CPUOptions{Backend:"llama", Library:dir} 默认选择 llama.cpp CPU。可用 GPULayers、GPUDevice 配置 [GPU 卸载](LLAMA.md)。单文件和目录模式都校验权重。
yzma 在同一进程中固定一个可信库目录，升级动态库后需重启。释放模型和请求上下文时保留进程级函数表。
SmolLM2 使用 libllama 分词。其他模型使用 GoInfer 分词。GoInfer 提供模板、采样、约束与工具解析，llama.cpp 负责加载 GGUF、构图和计算 logits。
读取 logits 后直接采样，下一次 Decode 前结束借用。取消在每批预填充和每个解码步骤间检查。
使用现有 Qwen 三个权重，设置 YZMA_LIB、TINGLY_QWEN、TINGLY_QWEN3、TINGLY_QWEN35 后运行
CGO_ENABLED=0 go test -run TestLlamaTools -count=1 . 验证强制调用、结果回传和增量文本。

## TB 进程内调用

```mermaid
flowchart LR
  O[OpenAI Chat] --> TB[TB 鉴权、路由与协议适配]
  A[Anthropic Messages] --> TB
  TB <-->|Go 方法与增量回调| R[Infer Runtime]
  R --> G[GoInfer]
  R --> L[yzma + llama.cpp CPU / GPU]
  TB -.可选 HTTP.-> W[独立 Infer worker]
```

### 构建边界

Infer 在 Linux amd64 下可用 CGO_ENABLED=0 编译和运行两种 CPU 后端。
llama.cpp 仍需要配套原生动态库。TB 沿用 Taskfile.yml 的 CGO_ENABLED=1 和
mattn/go-sqlite3。关闭 CGO 会选中该驱动的 static_mock.go，打开数据库直接失败。
原生构建使用根目录 native.work 和 Go 1.27，普通 TB 保留原 go.work 与构建流程。
在仓库根目录运行下列命令，先按 [README](README.md) 准备权重和经过校验的动态库。

```sh
(cd infer && CGO_ENABLED=0 go test ./... && CGO_ENABLED=0 go build -o tingly-infer ./cmd/tingly-infer)
GOWORK="$PWD/native.work" CGO_ENABLED=1 go build -tags infer -o ./box-native ./cli/tingly-box
export TINGLY_INFER_MODEL="$PWD/infer/.local/qwen.gguf"
# 选择 llama.cpp 时设置下行。使用 GoInfer CPU 时 unset TINGLY_INFER_LIB
export TINGLY_INFER_LIB="$PWD/infer/.local/llama-b13171"
cfg="$(mktemp -d)"
./box-native --config-dir "$cfg" infer connect --native --model qwen2.5-0.5b-instruct --alias local-chat
./box-native --config-dir "$cfg" start --no-daemon --browser=false --port 18477 --host 127.0.0.1
```

注册先做一次真实生成，然后写入 infer://local 提供商和两条场景规则，冲突时拒绝覆盖。
模型和动态库路径仅来自启动环境，两次命令及后续重启都需要设置。提供商 local 字段为本地占位值。
客户端仍需使用 TB 的模型令牌，原生路径无需 worker 密钥或 18191 端口。
单个 TB 实例加载一个模型，默认窗口 2048（Inkling 限 512），单并发，等待队列 4，超过 10 秒停止排队，
推理请求上限 3 分钟。服务退出时停止分派并释放模型。共享进程意味着原生库崩溃会影响网关。
如需进程隔离或多模型热加载，继续使用独立 worker 和不同别名。

### 数据流和验收

提供商沿用 TB OpenAI 类型，Anthropic 复用 TB 现有转换。SDK 输入在内存中做一次 JSON 规范化，
保留 union 字段及 32 KiB 限制。Runtime.Chat 直接返回 Result，文本和已校验的工具回调
由 SDK 的 BetaIterator 交给 TB 输出，无内部 HTTP 或 SSE。仅支持文本 Chat 和工具调用。
工具由调用方执行。请求取消、模型不匹配和推理失败均不得转发到网络。

在独立的本地测试配置上启动 TB 后，在另一个终端把 TINGLY_TOOL_BOX_TOKEN 设置为该配置的模型令牌，
然后运行下列命令。对两种后端分别执行，覆盖 OpenAI 与 Anthropic 的流式和非流式工具调用及结果回传。

```sh
GOWORK="$PWD/native.work" CGO_ENABLED=1 go test -tags infer -run 'Test(NativeStream|ConnectLocalInference|RegisterNativeInference)' ./internal/client ./internal/usecase
(cd infer && TINGLY_TOOL_BOX_PORT=18477 CGO_ENABLED=0 go test -count=1 -run '^TestBoxToolBridge$' -v .)
```
