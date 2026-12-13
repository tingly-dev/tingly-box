# Tingly Infer 原生调用

Go 1.27，CGO_ENABLED=0。用 Open(path, CPUOptions{}) 创建 Runtime，
通过 Backend.Chat(ctx, messages, options, emit) 传入完整历史及正数 MaxTokens。
emit 接收可见文本，ChatOptions.OnToolCall 接收校验后的函数调用。
回调返回错误会停止解码。最终 Result 包含全文、调用、用量和停止原因，流式调用方不要重复输出全文。
同一个 Runtime 的 Handler 和 Chat 共享排队与并发额度。停止接收请求后在回调外调用 Close，等待在途调用退出。

## llama.cpp

Open 的 CPUOptions{Backend:"llama", Library:dir} 选择 llama.cpp CPU。单文件和目录模式都校验权重。
yzma 在同一进程中固定一个可信库目录，升级动态库后需重启。释放模型和请求上下文时保留进程级函数表。
GoInfer 提供分词、模板、采样、约束与工具解析，llama.cpp 负责加载 GGUF、构图和计算 logits。
读取 logits 后直接采样，下一次 Decode 前结束借用。取消在每批预填充和每个解码步骤间检查。
使用现有 Qwen 三个权重，设置 YZMA_LIB、TINGLY_QWEN、TINGLY_QWEN3、TINGLY_QWEN35 后运行
CGO_ENABLED=0 go test -run TestLlamaTools -count=1 . 验证强制调用、结果回传和增量文本。
