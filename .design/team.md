# Team and Sharing Key Authorization

> Status: **implemented decision** · Date: 2026-08-19
>
> Scope: Team identity, Team-scoped routing, Sharing Key authorization,
> lifecycle and migration. This document is the source of truth for future
> changes to Team or Sharing Key behavior.

## 1. Decision summary

**Sharing Key 是某一个 Team 的模型访问凭证，不是用户的通用 API Key。**

- 每个 Sharing Key 在任意时刻必须且只能绑定一个 Team。
- Sharing Key 只允许访问 `/tingly/team` 与 `/tingly/team/v1` 模型表面。
- Key 对应的 Team 由服务端从已认证 token 记录中取得，客户端不能选择 Team。
- Key 不能访问其他 Team、其他 `/tingly/*` scenario、`/virtual/*` 或管理 API。
- 管理员可以把 Key 原子地移动到另一个已启用 Team；移动后旧 Team 权限立即失效。
- Team 停用后，其所有 Sharing Key 立即失效；重新启用后恢复。
- 不提供 Global Sharing Key、Legacy Global Key 或逐 Key scope picker。
- 全局 model token 是另一类已有凭证，继续承担跨 scenario 的管理者级模型访问。

用户量有限，因此选择一次性收紧旧语义，不引入永久兼容分支。现存 Sharing Key
自动归入 `default` Team，并从升级后开始遵守相同的 Team 范围限制。

## 2. Why this model

“属于 Team 的 Sharing Key”如果还能访问任意 scenario，会造成权限错觉：用户看到的是
Team 归属，实际拿到的却是全局模型权限。它还会使 Team 停用、Key 移动、用量归属和审计
记录无法从资源关系直接推导。

本设计坚持三个不变量：

1. **名称与权限一致**：Team Key 只能代表一个 Team。
2. **最小权限**：泄漏一个 Sharing Key 的影响面不超过其 Team。
3. **服务端决定范围**：请求路径或参数不能扩大 token 已认证的 Team 身份。

不保留 Legacy Global Key，是因为用户规模尚小，迁移成本低；增加第二套 Sharing Key
语义会永久增加鉴权分支、UI 概念和测试矩阵。

## 3. Vocabulary

| Term | Definition | Must not mean |
|---|---|---|
| **Team** | Sharing Key、Team rules 与 usage 的授权和路由边界 | 用户组织或通用 RBAC role |
| **Sharing Key** | 绑定一个 Team 的模型访问凭证，前缀为 `tb-share-` | 通用 model token、管理 API token |
| **Global model token** | 实例级模型凭证，可访问既有模型表面 | Team Key |
| **Team ID** | 持久 UUID；用于 token、rules、usage 和鉴权上下文 | 用户可编辑标识 |
| **Team slug** | 系统生成的可见编号，如 `t1`、`t2` | 授权主键、用户自定义字段 |
| **Team name** | 用户可编辑的显示名称 | 路由或鉴权标识 |

## 4. Team identity

默认 Team 使用稳定身份：

```text
ID:   00000000-0000-0000-0000-000000000001
slug: default
name: Default
```

新增 Team 的 slug 复用 Profile 编号模式：系统分配最小可用编号 `t1`、`t2`……；
删除 Team 后编号可以复用。用户只能修改 name，不能创建或修改 slug。

授权、routing 和 usage 永远保存不可复用的 UUID，不保存 slug。因而即使删除旧 `t2`
后新 Team 再获得 `t2`，旧规则、Key 或审计记录也不会被错误关联到新 Team。

## 5. Access matrix

| Credential | `/tingly/team[/v1]` | Other `/tingly/*` | `/virtual/*` | Management API |
|---|---:|---:|---:|---:|
| Sharing Key | Allow, bound Team only | Deny | Deny | Deny |
| Global model token | Allow, default Team | Allow | Allow | Not its responsibility |
| User/control-plane auth | Not a model credential | Not a model credential | Not a model credential | Allow by control-plane policy |

Sharing Key 对 `/tingly/team` 的授权不表示访问 bare `team` rules。鉴权后，服务端将请求映射为：

```text
default Team       → rule scenario "team"
non-default Team   → rule scenario "team:<stable-team-uuid>"
```

外部 URL 始终保持 `/tingly/team`；内部 scenario 由认证上下文派生，客户端不能请求
`/tingly/team:<id>` 来选择或冒充另一个 Team。

`/tingly/team[/v1]` 暴露完整的 mixin 端点集，Team scenario 因此声明
`openai`、`anthropic`、`imagegen` 三种 transport。其中 `imagegen` 必须显式
声明：image gen/edit 端点只按 `TransportImageGen` 判定，漏掉即整体不可用。

## 6. Request authorization flow

```text
tb-share-* credential
  → validate token exists and is enabled
  → load token.TeamID
  → require Team exists and is enabled
  → require registered model route is /tingly/:scenario[/v1]
  → require bare scenario == "team"
  → write auth_kind, user_id and team_id to request context
  → derive internal Team rule scenario from authenticated team_id
  → route and record usage with the same team_id
```

鉴权必须 fail closed。新增模型表面不会自动接受 Sharing Key；只有明确符合 Team route
shape 的请求才允许继续。仅验证 token 是否有效而不验证 route，不是合法实现。

## 7. Lifecycle rules

### Create

- 创建 Key 时必须提供一个存在且已启用的 Team。
- 未显式提供 Team 的旧控制面调用归入 `default` Team。

### Move

- 管理员可将 Key 移动到另一个已启用 Team。
- 移动更新原 token 的单一 `team_id`，不产生多 Team membership。
- 当前实现不旋转 raw token；存储和内存 cache 在操作返回前完成更新，因此下一次请求立即使用新 Team。
- 若未来威胁模型要求移动即轮换，应作为单独 breaking decision 记录。

### Disable

- 禁用 Key 只影响该 Key。
- 禁用 Team 会通过运行时校验立即拒绝该 Team 的全部 Key，而不逐条修改 token。

### Delete

- `default` Team 不可删除。
- Team 仍拥有 Sharing Key 时不可删除；必须先移动或删除这些 Key。
- Team 删除后 slug 编号可复用，UUID 不可复用。

## 8. Migration

Team schema 初始化时创建稳定的 `default` Team。所有历史 `api_tokens.team_id` 为空或
NULL 的 Sharing Key 自动回填为 `DefaultTeamID`，raw token 不轮换。

迁移完成后立即应用新权限边界：历史 Sharing Key 不再访问其他 scenario 或 virtual model。
这是刻意接受的安全性 breaking change，不保留 Legacy Global Key。需要跨 scenario 的现有
调用应改用全局 model token，或把所需 routing rules 迁移到对应 Team 后调用
`/tingly/team[/v1]`。

## 9. Product and UX contract

**Team 已作为智能网关正式内置功能，始终可用，无需开启全局开关。**

- 桌面 rail 的[智能网关](./ui-redesign.md#智能网关导航)那一块里有常驻的 Team 项，打开 `/agent/team`，侧栏只列 Team 行（无组头）；原位编辑不能隐藏。[手机](./mobile-ui.md)仍是完整导航树，Team 分组在 Agents 与 API 之间，组头折叠支持记忆。
- `Team Keys` 始终排第一，其后是实际存在的默认团队、其他团队（名称和 slug），桌面末尾是 `Add Team`。列表为空时不虚构或自动创建团队。没有默认团队时，`/agent/team` 回到 `/agent/team/keys`；具体团队仍可通过 `/agent/team/:teamSlug` 打开。
- 不使用某个团队时，在该团队页停用它，或按 §7 的限制删除。停用后仍能进入其管理页，但对应密钥不可用。功能常驻不改变团队状态、密钥及授权校验。

> **历史（已取代）**：#3163 曾用 `feature.teamEnabled` 和旧版隐藏列表控制管理入口和路由。现已移除该门禁和总开关，不读取或同步旧开关值，隐藏列表中的 `team` 不再生效。

- `Add Team` 位于 layout，用户只输入 name，slug 由系统生成。
- Team 页面、Sharing Key 列表和 Key 创建弹窗必须持续说明权限边界。
- 提示必须展示真实允许端点 `/tingly/team`、`/tingly/team/v1`，并明确排除其他 Team、
  scenario 与管理 API。
- 不提供“允许其他端点”开关；需要更高权限时应选择另一种凭证，而不是扩大 Team Key。
- Sharing Key 只在 Team 下管理，不在 Credentials 下另设独立入口：没有 Team 语义的全局列表
  会重新制造“通用分发令牌”的权限错觉，创建时也会把 Key 悄悄归入 `default` Team。
  - 单个 Team：Team 页标题下可折叠的 Team Keys 区域（`TeamKeysOverview`）。
  - 全部 Team：智能网关 Team 分组首项的 `Team Keys`
    （`/agent/team/keys`）。按 Team 分组，每组的创建按钮只会创建到该 Team，跨 Team 只能
    通过移动。旧的 `/tingly-box-token` 路由重定向到这里。
  - 全部 Team 页桌面使用 `SharingKeysTable`
    （固定列宽，多组表格列对齐）和 `CreateSharingKeyButton`（停用 Team 禁用并说明原因）。
    手机使用 `SharingKeysList`。新建 Key 后立即显示明文，方便直接复制。
  - 其他选择 Sharing Key 的地方同样按 Team 分组，例如 Dashboard 的 Identity 筛选
    （`utils/team.ts` 的 `groupByTeam`；Team 顺序、Team 路由同在该文件）。

这对应 `.design/ux-principles.md` 的命名统一、展示具体值、合理默认、内嵌教育和降低视觉噪声。

## 10. Non-goals

- 通用组织、成员或角色 RBAC。
- 一个 Sharing Key 同时属于多个 Team。
- 用户自定义 Team slug。
- 每个 Key 自定义 endpoint allowlist。
- 用 Sharing Key 调用控制面管理 API。
- 在 Team 体系中取代全局 model token。

## 11. Key implementation files

| Layer | File | Responsibility |
|---|---|---|
| Persistence | `internal/db/team_store.go` | Team identity、编号、生命周期 |
| Persistence | `internal/db/api_token_store.go` | Key-Team binding、迁移、启停和移动 |
| Authentication | `internal/middleware/auth.go` | Sharing Key route authorization boundary |
| Routing | `internal/protocolserver/routes_middleware.go` | Authenticated Team → internal rule scenario |
| Usage | `internal/protocolserver/usage_tracking.go` | Persist authenticated `team_id` |
| Control API | `internal/server/module/team/` | Team API under `/api/v2/teams`: CRUD plus every route of Team's feature area: the Team pages, member usage, Team keys in Credentials; v1 no longer writes Team data ([team-remote-hosts.md](./team-remote-hosts.md) T1–T6) |
| Control API | `internal/server/module/sharing/` | Key CRUD、过滤和移动 |
| Frontend | `frontend/src/contexts/TeamContext.tsx` | Shared Team state |
| Frontend | `frontend/src/features/scenario/UseTeamPage.tsx` | Team workspace |
| Frontend | `frontend/src/features/scenario/components/TeamKeysOverview.tsx` | Team Key management (key card under the Team header) |
| Frontend | `frontend/src/features/team/TeamKeyScopeAlert.tsx` | User-visible security contract |

Primary regression coverage:

- `internal/middleware/auth_sharing_scope_test.go`
- `internal/protocolserver/team_scope_test.go`
- `internal/db/team_store_test.go`
- `internal/server/module/team/handler_test.go`
- `internal/server/module/sharing/team_handler_test.go`

## 12. Team rule defaults: session affinity (30 min)

新建 Team rule 默认开启 30 分钟会话亲和（`rule.Flags.SessionAffinity = 1800`）：同一 Team
成员的会话持续落在同一上游，prompt cache 才能命中。

- **种入点**：`config.applyScenarioCreateDefaults`（`AddRule` 唯一入口，HTTP / CLI / TUI /
  agent / import 都经过）。与 `claude_code_compat`、`clean_header` 同一规则：仅当调用方没传任何
  flag 时种入；显式传了 flag 的 payload 原样保留。`team` 与 `team:<id>` 两种 scope 都生效。
- **存量 Team rule 不迁移**：`session_affinity` 是 `omitempty` 的 int，"从未设置"和"显式关闭"
  落盘都是 0，无法区分；回填可能把用户主动关掉的开关重新打开，因此只对之后新建的 rule 生效。
  需要的存量 rule 可在 rule 的 Flags 卡片里手动设置 Session affinity = 1800。
  `migrate20260610` 只处理 built-in CC / Desktop / Codex，不涉及 Team。
- **复制 Team**：`cloneScopeLocked` 深拷贝 rule，`SessionAffinity` 原值复制，不重新种默认——
  复制品与源 Team 行为一致，包括源 rule 上的关闭或自定义窗口。
- **UI**：无需改动。Flags 卡片由 flag registry 驱动，`AddRule` 返回已落盘的 rule，所以新建的
  Team rule 直接显示 `session_affinity = 1800`；registry 描述已注明 Team 默认。
- **非 Team rule** 不变：除 built-in CC / Desktop / Codex 外仍是 0（禁用）。

回归覆盖：`internal/config/rule_test.go`（`TestAddRule_TeamSeedsCreateDefaults`、
`TestAddRule_TeamScopesSeedAffinity`）、`internal/config/team_test.go`
（`TestDuplicateTeam_CopiesAffinitySetting`、`TestMigrate_LeavesExistingTeamRuleAffinityAlone`）。

## 13. Per-account permissions

Sharing Key 就是这里的 **account**：一个 `api_tokens` 行、一把 `tb-share-*` 凭证。
权限按 account 独立授予，第一批只有一个权限：

| Permission | Grants | Checked at |
|---|---|---|
| `quota.read` | 该 account 可读 quota relay `GET /tingly/team[/v1]/quota` | `internal/protocolserver/quota.go` (`HandleScenarioQuota`) |

模型遵循三条规则：

1. **Typed constants + default deny。** `typ.AccountPermission` 是字符串类型；目录在
   `internal/typ/account_permission.go`，`Valid()` 只认目录里的 key。key 采用与 remote bot
   动作一致的 `<group>.<verb>` 命名（`quota.read`），但 account 权限是扁平的 presence grant，
   不复用 `remote/access` 的 capability×action×effect 资源策略模型。未授予权限的 account
   （包括所有升级前的存量 Key）行为不变：仍然 403。全局 model token 不受影响。
2. **存储可扩展。** 权限存在 `api_tokens.permissions` 一列（`type:text;serializer:json`
   的 JSON 数组），不新建表。授予/撤销只增删目标 key，其余 key（包括更新版本写入、
   本版本不认识的未来 key）原样保留；未知 key 不会被当成已授予。
3. **服务端强制。** 鉴权中间件把该 Key 的 `token_id` 写入请求上下文
   (`CtxKeyAccountID`)；quota handler 再按已认证的 account 查权限。UI 只是权限入口，
   不是权限来源。同一 Team 的两把 Key 权限互不影响。

管理 API（控制面，按 account）：

```text
PUT    /api/v2/teams/:team_id/keys/:key_id/permissions/:permission   # grant
#   (permission = quota.read)
DELETE /api/v2/teams/:team_id/keys/:key_id/permissions/:permission   # revoke
```

两者都返回更新后的 `APITokenInfo`（含 `permissions` 数组）；Key 列表也逐 account 返回。
v1 的同名路由只读（[team-remote-hosts.md](./team-remote-hosts.md) T6）。未知权限名返回 400；不存在的 Key 返回 404。

UI 位于每一条 Team Key 行右侧的 action 区：一个盾牌按钮（该账号有任一权限时使用主色，
与 limits 图标相同的约定）打开 Permission 浮层，里面按 catalog 为每个权限渲染一个
chip——未授予是灰色描边（点击授予），已授予是填充 + ✓（点击撤销）；未知/未来 key 只读显示。
因此大表不再有 Permission 列/表头，权限变多时也只是浮层里的 chip 变多。桌面表格、
Team 页 key 行、手机列表使用同一控件。

**新增一个权限**：在 `internal/typ/account_permission.go` 的 catalog 加一个
`AccountPermission` 常量和 descriptor，在接受它的服务端路径用
`APITokenStore.HasPermission(tokenID, p)` / `APITokenRecord.HasPermission(p)` 做
check（或经窄接口传入，例如 `protocolserver.AccountPermissionReader`），再在前端
`features/team/accountPermissions.ts` 补 labelKey/hintKey 与 i18n 文案。UI 的 chip 组自动多一个。
不需要 schema migration，也不需要改 grant/revoke API。

回归覆盖：`internal/typ/account_permission_test.go`、`internal/db/api_token_store_test.go`、
`internal/protocolserver/quota_test.go`、`internal/server/module/sharing/team_handler_test.go`、
`frontend/src/features/team/AccountPermissionChips.test.tsx`、
`frontend/src/features/team/AccountPermissionsButton.test.tsx`。

## 14. Key 明文不进列表

决定（用户同意处理）：Sharing Key 的明文只在三处离开服务端：创建时返回一次、重新生成时返回
一次、显式 reveal。列表和路径里都不再出现明文。

**原因。** `api_tokens.token_id` 就是 Key 字符串（鉴权直接按它查）。此前 Key 列表把它原样
返回，路由也用它寻址，所以每次打开 Team Keys、Dashboard、Team 用量或凭证页，所有 Key 的明文
都会传到浏览器；合并远程主机的列表后，远程主机的 Key 也一样。这违背了
[credentials-section.md](./credentials-section.md) 的原则：列表只给元数据，取值必须走 reveal
并记审计。

**做法。**
- **寻址用 `key_id`**：`api_tokens` 的行 id（十进制字符串），不是机密。Team 路由的
  `{token_id}` 全部换成 `{key_id}`：`/api/v2/teams/{team_id}/keys/{key_id}[/enable|disable|move|
  permissions/{p}|limits|regenerate|reveal]`。远程 Team 的 Key 同样按路径里的 Team 路由，
  `key_id` 不加主机前缀。
- **列表**（`GET /api/v2/teams/keys`、`/teams/{team_id}/keys`，以及只读的
  `GET /api/v1/tokens[/{token_id}]`）每个 Key 返回 `key_id` 和 `hint`（前缀 + `…` + 末四位，
  与凭证页同一格式），不再返回 `token_id`。
- **创建、重新生成**返回 `token`（明文，仅此一次）和 `key_id`。
- **Reveal**：`POST /api/v2/teams/{team_id}/keys/{key_id}/reveal` 返回 `{token}`，写入
  action log（`sharing_key_reveal`，记 Team、`key_id` 和结果，不记值）。已吊销的 Key 不可
  reveal。
- **界面**：Key 行仍显示掩码；"显示"和"复制"各发一次 reveal 再显示或复制，不加确认框
  （Team Keys 的使用频率高，审计已经记下每次取值）。凭证页的 Team Key 行同样走这个 reveal。
- **网关**：转发到远程主机的 Team 应答里如果仍有 `token_id`（旧版主机），网关会删掉它，
  并补上 `hint`，明文不会因为合并列表而传到本机浏览器。只在 Key 路由上这样做，其他应答不动。
  这样的旧版主机缺少 `key_id`，它的 Key 在本机只能看；点任何操作都会提示先升级该主机。

**API 变更。** 列表的 `token_id` 字段删除，换成 `key_id` + `hint`；`/api/v2/teams` 的 Key
路由参数从 `{token_id}` 改为 `{key_id}`。v1 的 Key 写路由本来就已拒绝（T6）。

