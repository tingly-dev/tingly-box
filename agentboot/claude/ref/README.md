# Claude Code 参考资料（`agentboot/claude/ref`）

实测或采集到的 Claude Code CLI 事实，供 `agentboot/claude` 适配层查对。只记事实，每条注明 CLI
版本；设计决定在 [`.design/agentboot-runtime.md`](../../../.design/agentboot-runtime.md)。

## 文件

| 文件 | 内容 | 谁在用 |
| --- | --- | --- |
| [`live-control.md`](./live-control.md) | 常驻进程的实测行为：轮中插入、控制请求、`apply_flag_settings`、`initialize`、`session_state_changed`、空闲与结果分开的情形 | 代码注释引用；对应的流录在 `../testdata/claude-2.1.337-session-state*.jsonl`，被测试读 |
| [`live-control-spike.py`](./live-control-spike.py)、[`live-settings-spike.py`](./live-settings-spike.py) | 复现上面事实的脚本（要 `claude` 和凭证；探测时按项目约定隔离 HOME、关闭自动更新） | 手工 |
| [`stream-json.schema.json`](./stream-json.schema.json) | stream-json 消息的 JSON Schema（draft-07），宽松、向前兼容 | 只作参考，没有代码或测试加载它 |
| [`assistant.json`](./assistant.json) | 一条 `assistant` 消息的完整结构样本（由 Go Anthropic SDK 序列化） | 只作参考 |

## schema 的来源

Anthropic 没有正式文档化完整的 stream-json schema（[issue #24612](https://github.com/anthropics/claude-code/issues/24612)），
字段都是观察到的、可能随版本变化，所以 schema 一律宽松（`additionalProperties: true`、subtype
用字符串）。来源优先级：本地样本 > 官方文档（[CLI reference](https://code.claude.com/docs/en/cli-reference)、
[Agent SDK](https://code.claude.com/docs/en/agent-sdk/python)、
[Messages API streaming](https://platform.claude.com/docs/en/build-with-claude/streaming)）>
社区整理（[takopi cheatsheet](https://takopi.dev/reference/runners/claude/stream-json-cheatsheet/)）。

## 约定

1. 新字段默认可选；只有多个来源确认了取值集合才用 `enum` 收紧。
2. 新的实测事实写进 `live-control.md`，注明 CLI 版本和探测方式；要被测试用的流，录进 `../testdata/`。
3. 不放带真实账号、聊天 id 或个人路径的原始日志。
