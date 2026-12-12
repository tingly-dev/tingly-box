# tingly-infer

Tingly Box 的实验性本地推理引擎。独立 Go 模块，进入 infer 目录后使用自己的 go.work。设计、实测与路线见 [DESIGN.md](DESIGN.md)。

## 本地中文对话 · Qwen2.5

Go 负责请求、ChatML、分批预填充、逐 token 调度和停止条件。可选的 gguf 构建通过 yzma 加载 llama.cpp 原生库。当前只验收下列 Linux x86-64 CPU 组合。动态库具有本机代码执行权限，仅从可信来源获取，在私有目录解压并核对哈希。

```sh
cd infer
mkdir -p .local
cd .local
curl -fL https://github.com/ggml-org/llama.cpp/releases/download/b13171/llama-b13171-bin-ubuntu-x64.tar.gz -o llama.tar.gz
echo "9dfd06783e12d2d03db426fa77497f380acea847b8b3ce1c24b9d6b11b401e9b  llama.tar.gz" | sha256sum -c - && tar xzf llama.tar.gz
curl -fL https://huggingface.co/Qwen/Qwen2.5-0.5B-Instruct-GGUF/resolve/main/qwen2.5-0.5b-instruct-q8_0.gguf -o qwen.gguf
cd ..
export YZMA_LIB="$PWD/.local/llama-b13171" TINGLY_QWEN="$PWD/.local/qwen.gguf"
go test -count=1 -tags gguf ./...
go run -tags gguf ./cmd/tingly-infer -lib "$YZMA_LIB" -model "$TINGLY_QWEN"
```

另开终端运行以下命令。

```sh
curl -fsS http://127.0.0.1:18191/v1/chat/completions \
  -H "Content-Type: application/json" \
  -d '{"model":"qwen2.5-0.5b-instruct","messages":[{"role":"user","content":"中国的首都是哪里？请简短回答。"}],"max_tokens":48}'
```

## 纯 Go 验证模型 · TinyStories

默认构建用标准库在 CPU 上运行
[karpathy/tinyllamas](https://huggingface.co/karpathy/tinyllamas/tree/main/stories260K)
中的 stories260K。适合验证英文故事续写和网关协议。它没有经过指令微调。

从仓库根目录启动，两个示例使用同一端口，请分别运行。

需要 Go 1.26 和 curl。两份文件合计约 1 MiB，首次下载后可离线运行。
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

## 接入 Tingly Box

在同一网络命名空间内运行两个进程。添加 OpenAI 兼容提供商，API Base 填
`http://127.0.0.1:18191/v1`，模型填 `stories260K`。若客户端要求密钥，
可填占位符 `local`。创建单独的实验路由指向此模型，使用上面的请求体测试。
服务仅监听回环地址，无鉴权，适用于可信本机环境。启动参数支持
`-port`、`-model` 和 `-tokenizer`。网关不会自动启动该进程。

当前只接受一条 user 文本消息。Qwen 自动添加固定 ChatML 模板，TinyStories 直接续写。使用贪心解码，
stream 为 false，temperature 为 0。max_tokens 与 max_completion_tokens
二选一，默认 64。Qwen 含模板的总预算为 2048 个 token，TinyStories 含 BOS 的预算为 512 个 token。
未知字段会被拒绝。Qwen 同时处理一个生成请求，TinyStories 最多两个，繁忙时返回 HTTP 429。

## 实现和后续实验

- model.go 加载 llama2.c v0 格式的固定权重，执行 BPE 分词、预填充和逐 token 解码。
- transformer.go 实现 RMSNorm、RoPE、分组查询注意力和 SwiGLU。权重只读，每次请求单独分配 KV 缓存。
- http.go 提供协议适配。也可直接在 Go 中使用 Load 和 Model.Generate。

测试已对照独立的 NumPy 全序列计算检查五个 logits。下一步记录首 token 延迟、吞吐和内存基线，
再扩展可配置模型结构、量化和流式输出。网关侧后续可接入模型生命周期管理、
健康检查和端到端路由测试。
