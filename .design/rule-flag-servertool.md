# 在 rule flag 上直接选择并配置 Web Tool

> 状态：已实现（PR #2885，2026-12-02）。相关：`rule-flags.md` §4.1（`web_tool` 运行时语义，
> 权威）、`mcp-settings-ia.md`、`arch/web-server-tools-arch.md`、`deepseek.md`、
> `ux-principles.md` §2/§11/§12。截图在 `pr-assets` 分支的 `pr2885/`。

## 1. 问题

`web_tool` rule flag 能按 rule 按需开启内置 Search / Fetch，但它要的 key 只能在另一个页面
（Power-ups → Server Tools → Web tool settings 抽屉）里填。rule 弹窗里只有两个复选框，
不说需要 key，也不显示 key 是否已配。没有 token 的 DeepSeek 在抽屉里还显示
`Configuration ready`（`webtools.Ready` 有意不把它当作注入门槛），用户只能等模型调用工具
失败时才发现缺 key。另外 `GET /mcp/config` 会把 key 明文下发，旧表单把它预填进输入框。

旧路径（约 10 步，跨 2 个页面）：rule `⋯` → Plugins → Tools → 勾选 → Save → 离开到
Power-ups → Server Tools → Web tool settings → 选来源、粘贴 token → Save → 回 Agent 页。

![旧：rule 弹窗只有复选框](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr2885/before-rule-catalog.png)

![旧：key 在另一个页面的抽屉里填，没 token 也显示 ready](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr2885/before-server-tools.png)

## 2. 方案取舍

| 方案 | 结论 |
|---|---|
| **A. 就地配置，key 全局一份**（采用） | 无迁移、运行时零改动；rule 上不存 secret；与 #2862 “直接粘贴一个 token，Search/Fetch 共用”一致 |
| B. key 跟着 rule 存 | secret 进 rule JSON（导出、Probe overlay 都要脱敏）；stdio 子进程按 source env 启动，按 rule 换 key 要改运行时；同一账号复制 N 份。没有人提出按 rule 分账号的需求 |
| C. rule 上选一个 DeepSeek provider 的 key | #2862 刚因“confusing”删掉这条路；Serper 没有对应 provider |

初版设计是“勾选后展开设置面板 + 独立保存 token + 从 provider 填入 + rule 头部警告”，
用户认为太复杂，收敛为下面的“每个工具一行”。

## 3. 实现

### 3.1 每个工具一行

```
[✓] Web Search  [DeepSeek ▾]  [sk-…3f9a · saved   ×]  Ready      Test
[ ] Web Fetch   [DeepSeek ▾]  [sk-…3f9a · saved   ×]             Test
    Source and token are shared by every rule and agent (stored once in Server Tools). Save applies both.
```

- **勾选**：始终显示这条 rule 实际拿到的工具。rule 自己没选时，勾选是灰色的，表示跟随
  agent 的 Web Tool 开关（开着时）或全局 Server Tools 开关，说明文字写明跟随谁。第一次改动
  先把继承来的集合复制成 rule 自己的选择再应用这次点击（看到什么存什么）；之后出现“仅对这条
  规则生效 · 恢复跟随全局/Agent”。取消最后一个勾：继承集合非空时存 `none`（rule 主动退出），
  否则存空（跟随，本来就没有）。
- **来源**：Search `DeepSeek / Serper`，Fetch `DeepSeek / Jina Reader`；全局一份。
- **Token**：绑定所选来源需要的 key（DeepSeek → `DEEPSEEK_API_KEY`，Serper →
  `SERPER_API_KEY`，Jina 不需要）。已存的 key 只显示 hint；两行都用 DeepSeek 时是同一个
  token。输入即替换；清空输入 = 不变；`×` = 保存时删除。
- **状态**：按草稿计算，`Ready` / `Needs key` / `Invalid source`；只对 rule 实际用到的工具
  （包括继承来的）显示。
- **Test**：用这一行当前（可未保存）的来源和 key 真实调用一次，结果显示在下方。保存时不自动
  调用（会计费）。
- **保存**：弹窗的一个 Save。先写共享的来源 / key，成功后再写 rule；共享设置失败则 rule
  也不写。Cancel 什么都不写。

同一组行（不带勾选列）替换了 Server Tools 抽屉里的旧表单。agent Plugins 面板不变，仍是
Off/On 加跳转到 Server Tools。

![rule 没选时跟随全局：灰色勾，缺 key 照样提示](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr2885/after-5-follow-global.png)

![取消一个勾后变成仅此 rule，可恢复跟随全局](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr2885/after-6-rule-only.png)

![取消最后一个勾：这条规则不使用 Web Tool（存为 none）](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr2885/after-7-rule-none.png)

![勾选后同一行显示 Needs key](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr2885/after-1-needs-key.png)

![粘贴 token 后 Ready，Test 结果就地显示](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr2885/after-2-typed-tested.png)

![另一条 rule：已存 token 只显示 hint](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr2885/after-3-saved-hint.png)

![Server Tools 抽屉用同一组行](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr2885/after-4-server-tools.png)

新路径：rule `⋯` → Plugins → Tools → 勾选 → 粘贴 token（可 Test）→ Save，5 步、一个弹窗。
之后的 rule 已带出 hint，勾上即 `Ready`。

### 3.2 后端 API（`internal/server/module/mcp/webtool_setup.go`）

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/v1/server-tools/web/setup` | 每个工具的 `backend` / `backends` / `state` / `global_enabled`（全局开关，用于跟随显示），每个 key 的 `set` / `hint`；不返回 key |
| PUT | `/api/v1/server-tools/web/setup` | `{backends, keys}`：缺省不变，key 为 `""` 删除；key trim 后不得含空白、≤ 512 |
| POST | `/api/v1/server-tools/web/test` | `{tool, backend?, key?}`：用候选配置调用一次，不保存；错误里出现的 key 替换为 `***` |

- `state` 由 `webtools.KeyState` 计算：与 `webtools.Ready` 不同，DeepSeek 无 token 是
  `needs_key`。注入仍用 `Ready`（不变，沿用 #2860/#2862）；`GET /mcp/catalog` 的展示用
  `ready` 改为两者都满足，修掉抽屉里的假 ready。
- hint = 前 3 + `…` + 后 4，key 短于 12 字符或是 `${VAR}` 引用时不给 hint。
- 写入走 `UpdateMCPRuntimeConfig`，之后照常 `configChanged → Reconcile`（stdio 子进程按新
  env 重连）。

### 3.3 脱敏与兼容

- `GET /mcp/config` 及所有 `MCPRuntimeConfigResponse` 把 `server-webtools` 的
  `DEEPSEEK_API_KEY` / `SERPER_API_KEY` 换成 `__set__`（`${VAR}` 引用原样保留）。
- `PATCH /mcp/sources/server-webtools`、`PUT /mcp/config` 收到 `__set__` 时保留原值（原来
  没有就丢弃）；其余写语义不变。
- 只有直接从 `GET /mcp/config` 读明文 key 的脚本受影响。rule 上没有 secret，rule 导出、
  Probe overlay 不受影响。无数据迁移。

### 3.4 `none`

`web_tool` 新增取值 `none`（`typ.WebToolNone`，只能单独出现），让 rule 在 agent / 全局开着时
也能退出。改动只在 `ValidateWebTool`：运行时把任何非空选择当作“只用这些”，`none` 不匹配任何
工具，所以既不注入也不允许执行；scenario 继承只在 rule 为空时发生，`none` 不会被覆盖。

## 4. 验证

- Go：`KeyState` 表驱动；catalog 缺 token 时 `ready=false` 但仍可注入；setup 三个接口（不回显
  key、三态 key、非法输入 400、`${VAR}`、Test 用候选 key 且不保存、错误脱敏）；config 脱敏与
  `__set__` 回写保留。8 个变异全部被杀死。
- 前端：`webToolRows` 纯函数；`WebToolRows`（hint、共用 token、清空 / 删除、Test 用未保存
  输入、未勾选不显示状态）；`FlagCatalogDialog`（一次 Save、先 setup 后 rule、失败不写 rule、
  无改动不调 setup）。6 个变异全部被杀死。
- 隔离 HOME 下新二进制启动正常；用该实例的登录 token 做浏览器端到端被 auto-mode 拦截，未做。

## 5. 以后

- 按 rule / team 分账号：具名 key + rule 引用 key 名，rule 上仍只存引用。
- `none` 不在 registry 的 Options 里，所以 Probe 的 flag overlay 不接受它。
- 第二个 Server Tool 进入 rule flag 时，把前端常量 `WEB_TOOL_FLAG` 提升为 registry 字段。
- 所有 MCP source env 的脱敏、MCP runtime 配置的静态加密。
