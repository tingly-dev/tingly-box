# 表格 token

第一期（2026-12-29）：把全站表格的共性收成 token。表格的两种形状（卡片里的带框表 / 表格即卡片）仍按 `visual-system.md` §2.4 规则 8，不变。各表的特性（sticky 表头、固定列宽、`minWidth`、容器查询断点、日志的等宽字体、可展开行、选中行）保留，只是不再各自写行距和卡片外形。

## 现状（收之前）

| 表 | 形状 | 尺寸 | 单元格上下内边距 | 单元格左右 | 空状态 |
|---|---|---|---|---|---|
| 凭证 AI keys / System / Tools（`CredentialTable`、`CredentialsKindPage`） | 带框 | medium | 8px（局部 `py: 1`） | 8px，首末列 16px | — |
| 机器人（`BotTable`） | 带框 | medium | 10px | 16px（MUI 默认） | — |
| Team 密钥（`SharingKeysTable`） | 带框 | medium | 12px | 16px | 自绘 40px 圆 + py 4 |
| 虚拟模型（`VirtualModelsTable`） | 带框 | small | 6px | 16px | — |
| 护栏历史（`HistoryPage`） | 带框 | small | 6px | 16px | py 6 + 36px 图标 |
| 仪表盘用量（`ServiceStatsTable`） | 卡片 | medium | 10px，左右 10px | | py 8 + 48px 图标 |
| 仪表盘请求（`RequestsView`） | 卡片 | small | 5px | 16px | py 5 |
| 用量 roster / 明细（`RosterTable`、`RosterAxis`、`RosterDetailSection`） | 卡片 | medium | 10px | 16px | py 8 |
| 日志（`AILogViewer`、`SystemLogViewer`） | 圆角框 | small | 6px | 16px | py 4 |
| Projects 用量（`UsageViews`） | 卡片 | small | 10px | 16px | — |
| Projects IM 聊天（`BotChats`、`BotChatTable`） | small | 6px | 16px | — |

重复的"卡片即表格"外壳写在 5 处（`RosterTable` 的 `usageTableCardSx`、`RosterDetailSection`、`ServiceStatsTable`、`RequestsView`、`UsageViews`），头部条的高度（48 / 52 / 64 / 72）、标题字号（12 / 14）各不相同；空状态 7 个地方各有各的 py。

## token（`@tingly/ui/theme/table.ts`）

| token | 值 | 用在哪 |
|---|---|---|
| `tableFrameSx` | 不变 | 卡片里的带框表 |
| `tableCardSx` | 边框 `divider`、`radius.card`、纸色底、无阴影、`overflow: hidden`、末行去下边线 | 表格即卡片的表（仪表盘、用量、Projects 用量、凭证、Team keys、护栏历史、虚拟模型、日志） |
| `tableHeaderBarSx` | 高 ≥ 56，`px 2.5` / `py 1.5`，下边线 `divider`，两端对齐、可换行、gap 1.5 | `tableCardSx` 顶部的标题 / 工具条 |
| `tableTitleSx` | 600，`fontSizes.base`（14px） | 头部条里的标题 |
| `tableToolbarSx` | `px 2.5` / `py 1.5`，下边线 `divider` | 表卡里头部条下的过滤 / 工具栏一行（护栏历史） |
| `tableFooterSx` | `px 2.5` / `py 1.5`，上边线 `divider` | 表卡里表格下的说明一行（虚拟模型） |
| `tableCell.regular` | 左右 12px，上下 10px | `size` medium 表的默认（主题 `MuiTableCell.body`） |
| `tableCell.compact` | 左右 12px，上下 6px | `size="small"` 表的默认（主题 `MuiTableCell.sizeSmall`） |
| `tableEmptySx` | `py: 6`、居中 | 表体里唯一那一行空状态 |

主题级：`MuiTableCell` 的 `head` 也取同一左右 12px，medium 表头上下 10px、small 表头 6px；正文单元格的上下内边距来自上面的两档密度，**表格不再自己写 `py`**。

## 规则

1. 新表用 `tableCardSx`（表即卡片，可加 `tableHeaderBarSx` / `tableTitleSx`、`tableToolbarSx`、`tableFooterSx`），表格铺满卡片，不再在外卡里套 `tableFrameSx`（`.design/table-flattening.md`）。`tableFrameSx` 只留给"表格和别的内容共享一张卡"的情形。
2. 密度只由 `Table` 的 `size` 决定：默认 medium = regular，`size="small"` = compact。特殊的例外（如 `CompactListEditor` 的内联编辑器）在本地写明并留注释。
3. 空状态用 `tableEmptySx`；可以自带图标或提示文字。
4. 特性照旧，不算分叉：sticky 表头与 `maxHeight`、固定最小宽度、容器查询断点（AI keys 表）、`TableSortLabel`、等宽字体列、可展开行、选中行（roster 的 inset 主色条）、行 hover（主题 `t.table.rowHover`）。
5. 行分隔线：`tableFrameSx` 的表由框架去掉末行线；`tableCardSx` 的表由各表保留 `borderBottom: divider`（主题 `cellBorder` 只给 DS 主题）。

## 已知的观感变化（统一带来的）

- 凭证表行高 8px → 10px（两行名 + 配额的行约 +4px），左右 8px → 12px。
- Team 密钥行高 12px → 10px。
- 仪表盘用量 / 请求 / 用量 roster 的头部条统一到 56px（请求表 48→56，用量 roster 64→56，用量表 64→56）。
- 日志 / 请求 / roster / 用量 / 统计的空状态统一为 `py: 6`。
- Projects 用量表行距 10px → 6px（小表密度），标题 12px → 14px。
- 图标尺寸仍走 `iconSize`；颜色仍走 R5 守卫，本文件不新增颜色。

## AI keys 页：只保留表格与卡片（2026-12-29，第二期）

- **去掉列表视图**。`CredentialView` 只剩 `table` / `card`；之前存过 `list` 的偏好回落到表格。i18n 的 `listView` 键一并删除。
- **卡片对照表格重做**（`CredentialCards`）：
  - 外形用 `tableCardSx`，内边距取 `tableCell.regular`，hover 是表格同款的 `action.hover` 背景；宽屏两列（每张 ≥ 460px）。
  - 信息与表格逐格对应：24px 徽标 + 名字 `body2` 600 + 灰色副标题（OAuth 的 issuer / API Key 的 base URL，双端点写 "2 endpoints"，悬停看完整信息与 UUID）；API Style 徽标；详情列直接复用表格的 `renderDetail`（OAuth 到期时间 / API Key 掩码与查看、复制）；Quota；状态开关；操作按钮与表格同序（代理、编辑、模型、更多）。
  - 去掉了旧卡片的 42px 徽标、「API Key」类型标签、蓝色 Endpoint 下划线链接和另一套按钮顺序。

## Team 页的 Team Keys（2026-12-30）

Team 页的密钥卡与 Team Keys 总览页共用 `SharingKeysTable` / `SharingKeysList`；Team 页把它放进 `SectionCard`（头部条 + 折叠），用 `tableLastRowSx`（`theme/table.ts`，`tableCardSx` 同款的「去末行线」规则）。见 `section-card.md`。
