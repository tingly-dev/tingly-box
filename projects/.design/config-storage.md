# 配置与状态的存储位置

> 适用范围：Projects 新增一个用户可配置项、或一个新的持久化实体之前，先按本文判断它放在文件、`projects` 列还是独立表。新增设置卡片不应自动等于新增一张表。

Projects 同时使用项目目录里的文件、`projects` 表的列和独立表。三者不是历史遗留，而是按**谁消费、怎么查询、是否独立变化**划分的。

## 判据

| 类型 | 判据 | 现有例子 |
| --- | --- | --- |
| **文件**（`$DATA/projects/<id>/`） | 消费方是用户或 Claude Code 本身，以文件为接口；允许人直接读、改、复制或用别的 agent 工具读；内容以文档、技能、附件为主 | `memory/MEMORY.md` 与记忆文件；`library/`；自定义命令/技能 `.agents/skills/<name>/SKILL.md`（兼容读取 `.claude/commands/*.md`、`.claude/skills`，但编辑器只写前者）；线程的 `threads/<id>.settings.json`。宿主的 `config.json` 全局命令由宿主持有，不属于项目存储 |
| **`projects` 列** | 只属于一个项目、随项目一起读取；没有跨项目查询，也没有独立于项目的运行时状态；新增它只是多一个字段 | `name`、`goal`、`instructions`、`repos`；coordinator/thread 的 profile、model、effort；权限模式；sandbox 与配额；`github_auto`；`disable_worktree`；`max_running_threads`；`paused`、`starred`、`archived_at` |
| **独立表** | 有独立身份，需要按它自己的字段跨项目查询，或每次事件都要单独更新它的运行时字段 | `threads`、`thread_events`、`channel_bindings`、`coordinator_inputs`、`coordinator_settings_deliveries`、`schedules`；`conversations`/`messages`（Chats）和 `settings`（应用级）同理 |

注：Usage 不是项目配置。它由线程上的用量字段与 `usage` 事件汇总而来；「用量」卡片只是读取这些数据，不把汇总值再存成项目列。

## schedules 为什么是独立表

它是用户配置，但仍有三个只有表才成立的性质：

- **跨项目查询**：调度器每次唤醒和每个 tick 都要在全部项目上找 `enabled = true AND next_run_at <= now ORDER BY next_run_at` 的行，表上有索引；若放在 `projects` JSON 列或文件里，每次都要扫全部项目并解析，60s 唤醒上限内做的都是无用功。
- **原子领取**：一次触发是一条条件 `UPDATE`（`running_at` 的租约）。表提供单行事务；文件没有跨文件事务，两个请求/进程会重复触发。
- **独立运行时字段**：每次触发只改 `next_run_at`、`last_*`、`running_at`，不重写项目行，也不碰 `projects.updated_at`。编辑用行上的 `version` 做乐观并发，和调度器的运行时写入互不干扰。

详见 [project-schedules.md](project-schedules.md)。

## 未来新增配置时

按顺序问三个问题：

1. **用户或 Claude Code 会把它当文件消费吗？** 会 → 文件。典型是需要被别的 agent 工具读取、或用户希望直接编辑/同步的内容。
2. **后台循环会跨项目查询它，或每个事件独立更新它的运行时字段吗？** 会 → 独立表。
3. 都不是 → 加 `projects` 列，不要为一张设置卡片新建表。

文件不是省事的捷径：并发写、备份一致性、没有事务和原子领取，都要自己做；内容确实以文件为接口时才选它。

如果未来「简单设置」多到 `projects` 行本身成了负担，正确做法是**一次性**把它们收进一个带类型访问器的 `settings` JSON 列（仍随项目读写），而不是每加一个设置就多一张表。任何真正需要索引或独立运行时状态的项，仍应留在独立表。

这个宽字段已经落地：`projects.config_json`（`db.ProjectConfig`，稀疏 JSON、读取合并默认、未知键保留），第一个入住的是项目通知设置。见 [notification-settings.md](notification-settings.md)；后续的简单设置按同一方式迁入，不再新增列。
