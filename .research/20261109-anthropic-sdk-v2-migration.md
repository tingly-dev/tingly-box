---
date: 2026-11-09
updated: 2026-12-16
---

# Research: anthropic-sdk-go v1 → v2 升级

## Summary

Submodule 已切至 `tingly-dev-v2.18.1`(上游 v2.18.0 + fork 补丁;其中 `804868c` 在 v2.18.1 撤销,见下表)。迁移落在 `upstream/anthropic-sdk-v2` 分支:升级与导入路径重写是最底层的两个 commit,其后依次为语义适配、测试迁移、采样参数修复、classic wire 锁定、V2 Client 组(实现但未启用)、`go mod tidy`、版本一致性 lint 脚本、本文档。

## 决策(用户拍板,2026-11-09)

1. **保留老版本行为为默认**:`anthropic-version: 2023-06-01`(官方之外的三方兼容生态都还是老版本)。
2. **新建一组 Client V2**(`xxxV2` 命名)面向新 API 版本 `2026-10-21`;官方 Provider 实现 V2 支持,**通用版本实现 V2 备用**。
3. 被删参数(temperature/top_p/top_k)通过 `SetExtraFields`/`option.WithJSONSet` 以旧 flag 方式填充。
4. 认证头新旧交替(`x-api-key` vs `Authorization: Bearer`)。
5. **V2 暂不启用**(2026-11-10):官方 API 目前仍接受旧 wire,pool 一律走 classic,`TODO(v2-rollout)` 标注启用点。

## v1 → v2 差异与影响面

| v2 变更 | 影响点 | 处理 |
|---|---|---|
| 模块路径 `+/v2` | 全仓库 283 文件 | 机械替换(纯导入行,334+/334-) |
| `MessageParam`/`BetaMessageParam` → 角色联合类型(无 `.Role`/`.Content`) | internal/protocol、token、round、request 转换器、afk、~434 处构造点(大半是测试) | shim:`internal/protocol/msgparam`(afk 有一份本地拷贝 `afk/msgparam`,因其不依赖根模块) |
| `Temperature`/`TopP`/`TopK` 从 params 删除 | thinking/reconcile.go、*_to_responses 转换器、afk/engine.go | params extras 机制:`req.ExtraFields()` 读 / `req.SetExtraFields()` 写 / `param.Omit` 删(`internal/protocol/request/sampling_extra.go`);解码侧由 `protocol.RestoreSamplingExtras` 从原始 bytes 补回(见下) |
| 默认 API 版本 `2026-10-21` | 所有 SDK egress | classic Client 显式 `anthropic-version: 2023-06-01`(通用 Client、claude_round_tripper.go、projects `internal/llm`);V2 Client 组用新默认 |
| `WithAPIKey` 改发 `Authorization: Bearer` | 通用 Client、projects 独立 llm client、afk | classic 直接设 `x-api-key` 头(Bedrock/Vertex 多字段凭证跳过);ClaudeClient 显式设头;kimi 用 `WithAuthToken`;V2 组用 Bearer 默认;afk 只连本网关(两种认证都接受),保持 `WithAPIKey` |
| beta 端点不再带 `?beta=true` | 通用 Client 的 Beta Messages 调用 | classic 逐调用补回(部分兼容 Provider 依赖它路由);ClaudeClient 在 client 级设置,Claude V2 保留(CC wire 指纹) |
| TextCompletions 移除 | 无使用 | 无影响 |

## Fork 补丁(`tingly-dev-v2.18.1`,基于上游 `release: 2.18.0`)

| commit | 内容 |
|---|---|
| `5d2d52c` | `fix(param)`:extras 按 key 排序编码,同一请求字节稳定(否则 prompt caching 前缀失配) |
| `afbfaad` | 测试:interleaved accumulate、adaptive thinking 解码回归 |
| `6a4e67c` | 测试:beta 字符串 content 解码(解码器已进上游 unmarshalcompat.go) |
| `804868c` | `fix(apijson)`:param 解码时把未声明的顶层 key 保留为 extras。上游 v2 只对带 `JSON` metadata 字段的响应结构体收集 extras,请求 params 没有该字段,`temperature`/`top_p`/`top_k` 会被静默丢弃。**在 `tingly-dev-v2.18.1` 已撤销**:它把**所有**未知顶层 key 都留成 extras(与上游 `TestParamUnmarshalUnknownFieldsIgnored` 矛盾),Claude Code 成员与 `tags`/`safeguards` 泄漏到上游。采样恢复改由代理在请求解码点做(见进度)。 |
| `4c7dee4` | `fix(otel)`:复制 span 字符串,避免排队中的 span 持有整个请求/响应 body(tingly-box#2899,v1 修复的 v2 移植) |

## 进度

- [x] submodule → tingly-dev-v2.18.0 + .gitmodules/Taskfile/go.mod/go.work wiring
- [x] /v2 导入路径重写(纯机械,283 文件,334+/334-)
- [x] 语义适配:`msgparam` shim(含 afk 本地拷贝)、采样参数改走 extras、root 全部包(request 转换器、guardrails、toolengine、vision、vmodel)及 afk/agentboot/projects
- [x] 测试文件迁移(51 文件,go vet 全绿)
- [x] 采样参数解码丢失修复(G1,2026-12-16):撤销 fork 补丁 `804868c`;`protocol.RestoreSamplingExtras` 在四个请求解码点(两个 wrapper + 一对 v1↔beta 转换器)从原始 bytes 补回 `temperature`/`top_p`/`top_k`;Beta→V1 降级 guard 改为按字段声明判定(golden 同步更新)
- [x] classic wire 锁定:`anthropic-version: 2023-06-01` + `x-api-key` + beta 出口 `?beta=true`;projects 独立 llm client 同样锁定(`TestAnthropicClassicWire`)
- [x] Client V2 组:`AnthropicClientV2` + `ClaudeClientV2`(`AnthropicWire` 枚举 `WireV1`/`WireV2`;2026-10-21 / Bearer / 剥离采样 extras;Claude V2 保留 `?beta=true`),实现+测试,未启用
- [x] 版本一致性 lint:`script/lint/anthropic-sdk-version.sh`(不进 CI,升级与每次 rebase 后手动跑)
- [x] 各 module 构建轮测:root/afk/agentboot/projects/remote/imbot/ai/swagger/gui-wails3 全过
- [x] harness `matrix --mode=all`:6375 用例,Fail 0(2 个迁移前已知 gap)(2026-12-06,rebase 到 main `0778c687c` 后重跑)
- [x] `go test ./...`(root/afk/agentboot/projects/remote):剩余失败在 main 上同样失败(shortcut/HOME、projects git worktree、vmodel openai-go HTTPS 限制),与迁移无关
- [x] `stream` 不再进 extras:`804868c` 撤销后 SDK 解码即丢,wrapper 的 `dropStreamExtra` 随之删除(此前它是补丁的补偿)
- [x] fork 补丁推到 `origin/tingly-dev-v2.18.0`;G1 的撤销推到 `origin/tingly-dev-v2.18.1`(分支命名,非 tag)
- [ ] 真机回归(用户后续完成):V2 路径、历史回放新限制、旧响应字段核对
- [ ] V2 启用时的通用 Provider 备用开关设计
- [ ] V2 启用前:采样 extras 剥离改为作用于副本(当前就地改写调用方请求,failover 重试到 classic Provider 会丢 temperature/top_p/top_k;见 `TODO(v2-rollout)`)

## 风险与注意

- 反序列化成功 ≠ 兼容:旧响应字段可能被忽略、旧请求字段 v2 类型无法表达——需核对实际发送 JSON 与业务依赖的返回字段。
- 新版 API 对 assistant document、user 非空 citations 有新限制,重点测历史消息回放。
- Beta system 消息 content 是不同联合(text/tool-addition/tool-removal),shim 里只保留 text 往返。
- 采样参数能否往返现在依赖代理自己的四个解码点(`protocol.RestoreSamplingExtras`);新增直接 decode Anthropic 请求的代码必须显式调用它,否则 classic wire 会静默丢 `temperature`/`top_p`/`top_k`。`anthropic_v1_beta_equivalence_test.go` 与两个转换器的测试已覆盖。
- G1 之后未声明的顶层 key 在解码时直接丢弃(v1 行为),不再按 gateway protocol 透传;需要透传的新字段必须显式建模或加入 `RestoreSamplingExtras` 的白名单。
- Claude Code 的 typed 成员(`thread`/`fallback_credit_token`/`fallbacks`)必须由发送层按配对 beta 门控;`typ.ForwardedAnthropicBetas` 是给传输层(如 #3201 的 `scope`)补 beta 的 hook,目前没有生产者。
- main 仍会带进旧 major 的导入(#2961 的两个 websearch 文件即是);光靠 build 不够——`go mod tidy`/gopls 会从 proxy 把旧 major 补回 go.mod,编译通过但混入不带 fork 补丁的上游 SDK。每次 rebase 后跑 `script/lint/anthropic-sdk-version.sh`。

## 升级流程(下一次,如 v3)

1. bump submodule,同步 `.gitmodules` branch 与 Taskfile `ANTHROPIC_SDK_GO_VERSION`(当前 `tingly-dev-v2.18.1`;fork 用分支命名,不是 tag)。
2. 跑 `script/lint/anthropic-sdk-version.sh`:它以 `libs/anthropic-sdk-go/go.mod` 的 module path 为准,列出所有旧路径导入、go.mod/go.sum/go.work 残留、版本不一致与缺失的 replace。
3. 依次修到通过;导入改写与 go.mod/go.sum 各自单独成 commit,作为分支最底层的两个 commit。
4. fork 独有的版本(如 `v2.18.1`,上游没有这个 tag)在 module proxy 上不存在:每个 require 或经测试间接依赖 SDK 的模块都要有自己的 `replace github.com/anthropics/anthropic-sdk-go/v2 => <相对路径>/libs/anthropic-sdk-go`,否则 `go-deps` 的 `GOWORK=off go mod tidy` 会去拉这个版本而失败。`v2.18.1` 时补了 `afk`、`agentboot`、`projects`、`remote`(`remote` 经 `agentboot` 的测试依赖到 SDK)。
