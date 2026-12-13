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
