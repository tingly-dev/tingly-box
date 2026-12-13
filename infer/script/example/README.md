# Qwen2.5 本地示例

在 infer 目录执行，需要 Go 1.27 和 Task v3。首次运行可下载官方 Qwen2.5-0.5B-Instruct Q8_0，约 645 MiB。已有文件可跳过下载。

```sh
task example:qwen:fetch
task example:qwen -- -prompt "中国的首都是哪里？"
```

模型默认在 .local/qwen.gguf。可通过 MODEL 覆盖，也可设置 TINGLY_QWEN。下载先写入同目录临时文件，核对 [catalog.go](../../catalog.go) 中的 SHA-256 后以硬链接发布，不覆盖已有文件。文件系统需支持硬链接。

```sh
task example:qwen MODEL=/path/to/qwen.gguf
# 无 Task 时直接运行
go run ./script/example/qwen -model /path/to/qwen.gguf -prompt "介绍一下北京。"
```

[示例程序](qwen/main.go) 用 GoInfer CPU 打开权重，在临时回环端口挂载 Runtime.Handler，调用 OpenAI Chat 接口，打印回答后关闭。无需预先启动服务或安装 llama.cpp。需要常驻服务时用 [task start](../../README.md#task-构建与启动)。
