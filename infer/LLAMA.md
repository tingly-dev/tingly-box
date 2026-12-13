# llama.cpp 后端

TB 保留现有 SQLite 驱动和 CGO 构建。Infer 使用 yzma v1.35.0 动态加载 llama.cpp b13171，支持 CGO_ENABLED=0。
按 [README](README.md) 准备可信库目录。单文件、目录及 TB 原生模式均以 [catalog.go](catalog.go) 中的 SHA-256 验证模型，文件名不影响选择。

## M7 新增权重

| 模型 ID | 权重来源 | Linux amd64 CPU 验收 |
|---|---|---|
| smollm2-135m-instruct-q8-0 | [SmolLM2 135M Q8_0](https://huggingface.co/bartowski/SmolLM2-135M-Instruct-GGUF/resolve/09816acd5d99df7be770d85ea30822623dab342c/SmolLM2-135M-Instruct-Q8_0.gguf) | 流式文本。采用 libllama 的 smollm 分词，只有模板控制段解析特殊标记。未开放工具 |
| qwen2.5-0.5b-instruct-q4-k-m | [Qwen2.5 0.5B Q4_K_M](https://huggingface.co/Qwen/Qwen2.5-0.5B-Instruct-GGUF/resolve/9217f5db79a29953eb74d5343926648285ec7e67/qwen2.5-0.5b-instruct-q4_k_m.gguf) | 工具调用、结果回传及流式文本，与 Q8_0 分开注册 |
| inkling-2-mini-iq2-xxs | [Inkling 2 Mini 准备说明](README.md) | 512 token 窗口、单并发，验证单个强制工具调用。自动工具选择未验收 |

继续支持原有 Qwen2.5、Qwen3、Qwen3.5 三个 Q8_0 权重。前两项新增权重只在 llama 后端识别。
在 infer 目录设置 YZMA_LIB、TINGLY_SMOL、TINGLY_QWEN_Q4 和 TINGLY_INKLING 为对应目录或文件的绝对路径后复验，未配置权重的用例会跳过。

```sh
CGO_ENABLED=0 go test -timeout 15m -count=1 -v -run '^TestLlama(Smol|Tools|InklingTool)$' .
```
