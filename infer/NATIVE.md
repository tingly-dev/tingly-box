# Tingly Infer 原生调用

Go 1.27，CGO_ENABLED=0。用 Open(path, CPUOptions{}) 创建 Runtime，
通过 Backend.Chat(ctx, messages, options, emit) 传入完整历史及正数 MaxTokens。
emit 接收可见文本，ChatOptions.OnToolCall 接收校验后的函数调用。
回调返回错误会停止解码。最终 Result 包含全文、调用、用量和停止原因，流式调用方不要重复输出全文。
同一个 Runtime 的 Handler 和 Chat 共享排队与并发额度。停止接收请求后在回调外调用 Close，等待在途调用退出。
