# SectionCard

第二波（2026-12-30）：`UnifiedCard` 已改为 SectionCard 的薄封装，见文末「第二波」。第一波试点（2026-12-30，本地分支 `tp/sectioncard-fa13d7`）：把表格卡形成的「头部条 + 分割线 + 内容」推演成通用的区块卡。`theme/section.ts`（token）+ `components/cards/SectionCard.tsx`（组件）。关系见 `card-tokens.md`（外形与嵌套）、`table-tokens.md`（表格卡）、`visual-system.md`。

## 骨架

```
┌──────────────────────────────────────────────┐
│ 标题  [count]            [操作 / 图例 / 标签页]  [⌄] │  头部条 ≥56px，px 2.5，下分割线
├──────────────────────────────────────────────┤
│ 工具行（可选）                                     │  px 2.5 / py 1.5，下分割线
├──────────────────────────────────────────────┤
│ 内容：flush（贴边）或 padded（p 2.5）               │
├──────────────────────────────────────────────┤
│ 页脚（可选）                                       │  px 2.5 / py 1.5，上分割线
└──────────────────────────────────────────────┘
```

## token（`theme/section.ts`）

| token | 内容 |
|---|---|
| `sectionCardSx` | 卡片外形（边框 `divider`、`radius.card`、纸色底、无阴影）+ `overflow: hidden`，无内边距 |
| `sectionHeaderBarSx` | 头部条：`minHeight 56`、`px 2.5`、两端对齐、可换行、下分割线 |
| `sectionToolbarSx` / `sectionFooterSx` | 工具行 / 页脚 |
| `sectionTitleSx` | 标题：600、`fontSizes.base`（14px） |
| `sectionBodyPadding` | padded 内容的内边距 = 头部条 px（2.5），标题与内容左缘对齐 |

`table.ts` 的 `tableCardSx` / `tableHeaderBarSx` / `tableToolbarSx` / `tableFooterSx` / `tableTitleSx` 现在引用它们（表格卡 = `sectionCardSx` + 去末行线），**值不变**，现有表格卡零改动。

## 组件 `<SectionCard>`

| prop | 说明 |
|---|---|
| `title` | 字符串得到标题样式（`titleComponent`，默认 h3）；节点原样放 |
| `count` | 标题旁的计数 / 徽标 / 提示 |
| `actions` | 头部条右侧：时间范围、图例、标签页、主操作 |
| `collapsible` | `{expanded, onToggle, label}`：头部条末端出现展开箭头，内容折叠；折叠态只剩头部条（无分割线）。箭头是唯一的开关，`actions` 仍可点 |
| `toolbar` / `footer` | 工具行 / 页脚 |
| `padded` | 默认 `false` = 内容贴边（表格、行列表）；`true` = 内容在内边距里（图表、表单、嵌套卡网格） |
| `headerSx` / `bodySx` / `sx` | 局部覆盖（窄屏堆叠操作、`maxHeight` 滚动、flex 撑满） |

## 规则

1. **一层头部**。外层 SectionCard 的头部是主标题；里面的嵌套卡（`cardPanelSx` / `cardRowSx`）**不再复制头部条**，只靠边框与留白保持层次（保留卡片嵌套的用户偏好）。
2. 头部条高度固定 56；标题 14px/600（与表格卡一致）。比旧的 `UnifiedCard`（h4、24px 内边距）更紧凑，所以 SectionCard 用在"有头部操作 / 内容是图表、列表、设置行"的区块，不替换页面级 `UnifiedCard` 的所有用途。
3. 不用于：KPI `StatCard`、项目卡 / 图库卡 / 模板卡 / Image 起点卡、对话框（自带 overlay 结构）、空状态 / hero / 引导卡、很浅的小嵌套卡。
4. 折叠：用 `collapsible`（第三波，见文末）。

## 试点范围

| 位置 | 变化 |
|---|---|
| Dashboard 令牌图（5 分钟 / 每日，`ChartWrapper`） | 图例移到头部右侧，分割线分隔；低缓存提示条留在图上方右对齐 |
| Dashboard `PerformanceSummary` | 头部条 + 分割线，行贴边 |
| Dashboard `Token Activity` 热力图 | 标题 + 「近 12 个月」+ 提示入头部条，内容 padded |
| 配额历史：`Quota watch` | 头部条 + 贴边行列表 |
| 配额历史：每个 Provider 组 | 头部条放 Provider 名 + 状态 + 原始响应 + 样本数；内容是嵌套的图表小卡（保留，不加头部条） |
| System：Server Status / Appearance & Language / Proxy / About | 头部条 + 分割线，设置行放 padded 内容，宽度仍封顶 720 |

## 观感变化

- 头部高度：图表卡 ~44 → 56；表格卡不变。
- 新增分割线：图表卡、Response Performance、热力图、配额组、System 各块标题下。
- 标题字号：System 各块 h4（≈16px）→ 14px/600，与表格卡统一；内边距 24 → 20（头部 / 内容都是 20）。
- 配额组：标题行原先是裸露在页面背景上，现在是一张卡（外层），图表小卡嵌在里面（嵌套）。
- 图表卡图例：从图上方一行移入头部右侧，节省一行高度，窄屏自然换行。

## 建议套 / 不套

建议套：Dashboard 其余图表卡、Agents / Teams / Guardrails / Bots 列表类卡（头部放组名 + 操作，行用 `cardRowSx` 或贴边）、System 其它分组、Agent / Team 详情区块（经 `collapsible`）。
保持原样：KPI 卡、项目 / 图库 / 模板 / Image 起点卡、对话框、空状态 / hero、轻量嵌套小卡、页面级单个 `UnifiedCard` 表单（无头部操作时用旧卡也可）。

## 下一步（未做）

1. 手机壳下头部条的次要操作折进 ⋯（`phone.ts`），目前仅 wrap。

## 第二波：UnifiedCard 并入 SectionCard

`UnifiedCard` 的 API 不变（20 处调用点不改），内部改为 `<SectionCard padded>`：

| UnifiedCard | SectionCard |
|---|---|
| `title` / `titleHeadingLevel` | `title` / `titleComponent`（节点标题保留 `role="heading"`） |
| `leftAction` / `rightAction` | `count` / `actions`（头部条右侧，窄屏换行） |
| `subtitle` | `description`（内容顶部的次要文字，不再占头部条高度） |
| `headerSx` | `headerSx`（作用在头部条） |
| `bodySx`（新增） | `bodySx`（内容容器：内边距、flex） |
| `contentMaxWidth`、`message`、`size`、`variant`、`grid` | 留在 UnifiedCard（内容限宽、Alert、尺寸、阴影、网格项） |
| 无 `title` 且无操作 | 没有头部条（整张卡就是内容） |
| `titleMarginBottom` | 删除（头部条下是分割线，间距由内容内边距给出） |

- 页面级卡内边距 24 → 20（`sectionBodyPadding`），手机壳 16；标题 h4 → 14px/600，头部条固定 ≥56px，下加分割线。
- 外部不再依赖 `.MuiCardContent-root`（卡片不再是 MUI `Card`）：用 `bodySx` / `headerSx`。Image 工作台那张无边框透明的卡（`ImageGenPlaygroundCard`）用 `headerSx` 去掉分割线与内边距。
- `UnifiedCard` 保留为兼容层；新代码直接用 `SectionCard`，只有需要 `grid` / `message` / `contentMaxWidth` 时才用 `UnifiedCard`。

## 第三波：可折叠区块并入 SectionCard

`CollapsibleSectionCard` 已删除，Agent 连接卡（`AgentAccessSection`）和 Team 密钥卡（`TeamKeysOverview`）改用 `<SectionCard collapsible>`：展开箭头、焦点交接、`useChevronGutter` 都在 SectionCard 里，一份。

| 形态 | 写法 | 折叠态 | 展开态 |
|---|---|---|---|
| 有头部条 | `title` / `count` / `actions`（或自定义 `header` 行）+ `collapsible` | 头部条整条是按钮（箭头只是图标，`title` / `aria-label` 命名），无分割线 | 头部条 + 分割线 + 内容；箭头是唯一的开关，`actions`（如 Create Token）可点 |
| 无头部条 | `collapsible.foldedContent`（一行）+ `foldedFooter` | 那一行是按钮，箭头浮在右上角；`foldedFooter`（插件行）在按钮外，自己的控件可点 | 内容的第一行与折叠行是同一行，箭头浮在右上角（`useChevronGutter` 给行右侧留位） |

- **Team 密钥卡 = Team Keys 总览页的同一张表**：头部条是标题「Team Keys」+ 数量 Tag + Create Token（展开时）+ 箭头，内容直接是 `SharingKeysTable`（贴边；手机壳是 `SharingKeysList plain`），与 `/agent/team/keys` 总览页每个 Team 卡里的表同一个组件、同一套列（Name / User / Token / Permission / Created / Last used / Actions），不再有 Team 页专用的 `ConfigRow` 行变体。表的末行线由 `tableLastRowSx` 去掉（`tableCardSx` 也用它）。保留折叠（默认折叠，选择记在本机）：折叠时只有头部条；总览页的表不折叠。
- **Agent 连接卡**：行布局没动（`ConfigRow` 对齐），折叠 / 展开时第一行位置不变。
- **一行标签 / 值（#3472）不变**：折叠态仍是一行 `ConfigRow`。
- **观感变化**：Team 展开后，头部行与 key 列表之间多一条分割线（头部条规则）；箭头在手机壳下垂直居中于头部行（原为浮在右上角）。Agent 卡无变化。
- 折叠、焦点、`aria-expanded`、命名方式（`aria-label` / `title`）与旧组件一致；`keepMounted` 可保留折叠后的内容状态。
