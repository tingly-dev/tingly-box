# 会话命令：`/compact`、`/btw`、`/clear` 和斜杠命令的解析

> 状态：已实现。原语的定义见 [agentboot-primitives.md](https://github.com/tingly-dev/agentboot/blob/main/.design/agentboot-primitives.md)
> （命令是用户输入的语法，不是原语）；engine 怎么执行压缩、侧问见
> [agentboot-runtime.md](https://github.com/tingly-dev/agentboot/blob/main/.design/agentboot-runtime.md) §3。自定义命令和 skill 见
> [custom-composer-commands.md](../../.design/custom-composer-commands.md)、
> [composer-skills.md](../../.design/composer-skills.md)。CLI 的证据见
> [agentboot `.design/claude-code-slash-commands.md`](https://github.com/tingly-dev/agentboot/blob/main/.design/claude-code-slash-commands.md)。

## 0 背景

用户在 web 和 IM 里打 `/xxx`。Projects 把一行字翻译成一条消息或一个控制，agent 永远看不到
`/xxx`。本文记 Projects 一侧的规则：哪些字算命令、怎么解析、命令的卡片和边界。

## 1 解析

| 决定 | 理由 |
|---|---|
| 只解析人发的消息（来源是 web 或 IM 的 `user` 事件）；线程汇报、协调者转给线程的话、系统提醒、MCP 输出从不当成命令；服务端按来源判断，不按文字 | 转述的文字里出现 `/compact` 不能触发压缩 |
| 整条消息才算命令（`/name 参数`），名字不分大小写 | 句子里的路径（`/etc/hosts`）照常是文字 |
| 先匹配的先用：① IM 自己的会话命令（`new`、`stop`、`clear`……，不下发）；② 命令表里的（`/compact`、`/btw`、`/clear`、自定义命令和 skill）→ 对应的控制或展开成消息；③ Claude Code 里有、我们不支持的一组固定名字（`/model`、`/context`、`/usage`……）→ 拦下，回一句不可用；④ 其余 → 普通文字，前面加一个空格发出 | ③ 堵住"这类文字被 CLI 当命令执行"的口子；④ 让 CLI 不会把它当未知命令吞掉，记录里保留用户原文 |
| ③ 是固定列表（`commands.go` 的 `unsupportedCommands`），不从 CLI 的 `init.slash_commands` 读 | 一个列表就够，不值得为它读会话 |
| 解析和拦截只在 `Service.Send` / `SendWith` 一处；不支持时 web 返回 400 和原因，IM 回 "Could not do that: …" | 一个入口，两端一致 |
| 输入框的 `/` 菜单和 IM 的 `/help` 列同一组命令；线程的命令列表由 `GET /threads/{id}/commands` 给出 | web 和 IM 共用 `remote/agent` 的命令表 |

## 2 `/compact`

| 决定 | 理由 |
|---|---|
| 线程和文件夹会话：`/compact [说明]` 走正常队列；正在跑时作为"这一轮之后"排着，空闲时调 `Engine.Compact` | 不打断正在跑的轮；CLI 本来也会等到轮后 |
| 协调者：`/compact` 作为普通的协调者输入排队，轮到时调压缩而不拼信封提示；压缩后下一轮重发项目上下文 | 压缩后的摘要里可能没有项目上下文 |
| 一次压缩一张卡（`command` 事件，原地更新：开始、完成、失败、停止）；没人要求的自动压缩也是同一张卡，标 `auto`；轮结束还开着的卡标为停止，启动时把遗留的"进行中"卡收掉 | 卡片总会结束，不会留一张一直转圈的卡 |
| 压缩后状态卡的上下文用量改用压缩后的数字（或 `get_context_usage`） | 压缩那一轮不记用量，否则状态卡一直停在旧数字 |
| 压缩调用本身的用量不计入线程合计（Claude 不报），只有网关看得到 | 不伪造数字；已知并说明 |
| 压缩那一轮不向协调者汇报，也不留汇报事件 | 它不是线程的工作结果 |

## 3 `/btw`

| 决定 | 理由 |
|---|---|
| `/btw 问题` 必须是整条消息；作为消息发会被拒绝，绝不以文字到达 agent | 它是控制，不是对话 |
| `POST /threads/{id}/btw` 返回答案；HTTP 请求的上下文就是取消信号；成功后在来源主机将问答成对写入 `thread_events`（`btw_user`、`btw_assistant`），不动队列 | 侧问不进对话 |
| 输入框里的 `/btw` 在轮进行中也能发（绕过轮次门）；答案显示在输入框上方的卡里，可关闭，刷新后消失；问答始终保留在来源线程，不进入主会话；可分别[加书签](../../.design/session-message-bookmarks.md)，取消只清空 `starred_at` | 侧问本来就是为了"边跑边问" |
| IM：`/btw` 是 `remote/agent` 的会话命令，回一条 `btw · <答案>`，同样保存侧问事件；还没开始会话的聊天提示先发一条消息 | IM 用最简单的形式表达同一个接口 |

## 4 `/clear`

| 决定 | 理由 |
|---|---|
| 工作区（项目线程、文件夹会话、协调者的主线程）的 `/clear` 在**当前线程里**换一个新会话：不带参数，不发给 agent；旧记录和事件都留着，加一张记两个会话 id 的分界卡；下一条消息不续接，开新会话 | 线程的身份、目录、分支、文件、设置和累计用量都不该因为清上下文而丢 |
| 有轮在跑、有排队的消息、有后台任务或挂着的审批时拒绝，不停也不丢它们 | 清上下文不能顺手杀掉正在做的事 |
| 会话轮数、上下文和上一轮的数字归零；失败或等待的旧状态变为空闲（有未合并的提交时为待审）；会话范围的授权不带过去 | 新会话从干净的状态开始 |
| 协调者的 `/clear` 走 `Coordinator.NewSession`，规则相同，另外不让排着的输入、需要恢复的中断输入被跳过；新会话重发项目上下文，不迁移旧对话 | 与协调者自己的忙碌规则一致 |
| IM 的 `/new`、`/clear` 保持原意（停掉当前线程，下次再开新线程），与工作区的 `/clear` 不同 | IM 聊天绑定的是线程，换线程是它的习惯用法 |

## 不采用

- 从 CLI 读 `init.slash_commands` 来决定拦哪些：一个固定列表够用，读会话的代价不值。
- 把 `/btw` 作为一条提示发出：CLI 在 print 模式里拒绝它，而且会进对话。
- 只读命令 `/context`、`/usage`：目前没有需要；它们在拦截列表里。
- 在审批或命令里改写 `.claude/settings.local.json`：授权规则由 Projects 持有。

## 待定

- 自动压缩成功路径的事件、`post_tokens` 到底算什么：只在脚本化模型上看过，没有真实模型的记录。
- 侧问本身的用量：控制应答里没有用量字段，只有网关看得到。
