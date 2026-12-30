# Chip / Badge / Tag token

Chip、徽标、标签是一族：状态标签、计数徽标、权限与筛选 chip、类型标签、Beta / Experimental 标记。以前每处各写各的高度（16–28 都有）、字号、内边距和颜色，现在只有一套：`theme/chip.ts` + 共享组件 `<Tag>`（`@tingly/ui/components/Tag`）。

## 1. 盘点（迁移前）

| 类别 | 例子 | 以前的写法 | 问题 |
|---|---|---|---|
| 计数徽标 | Team keys 头部数字、Credential 区块数、Connect 对话框计数、Paste-detect 计数、Roster 计数 | `height` 18 / 20 / 22 各写一遍，`fontSize` micro 或默认 13，有的 `primary outlined` 有的无色 | 同一个"头部数字"有三种高度 |
| 状态标签 | Inactive、Enabled / Disabled、Primary、Selected、Experimental、OK / ERR | 默认 MUI Chip（24 高、13px）或 `height: 18/20/22` + 手写 `getStatusColor` + `'white'` | 颜色手写、白字写成 `'white'` / `'common.white'` 两种 |
| 权限 / 筛选 / 可点 chip | Team keys 权限、Guardrails verdict、语言 / 主题选择、Trajectory 过滤、Diff 过滤、插件 chip | `filled primary` / `outlined default`；System 页自己写一份 `chipSx` | 选中态有三份实现；off 态边框色不一致 |
| 类型 / 格式标签 | 区域标签（CN / Global）、Provider 标签、LOG 类别（RequestJourney）、NodeTag | 手写 `bgcolor: 'error.50'` 等、`alpha(...)` | 区域标签用的 `*.50` 色阶在多数主题里不存在 |
| 手写 Box "chip" | Projects 的 pill（3 份拷贝）、ChoiceList 标记、Run 计数、Codex 徽标、Overview 待办数 | `<Box sx={{ px, py, borderRadius: radius.chip, … }}>` | 高度 22 / 内边距 0.75 / 1 不一，hover 变边框（违反 hover 规则） |

## 2. Token（`theme/chip.ts`）

| 项 | 值 | 来源 |
|---|---|---|
| 高度 `sm` | 18 | `content.chipHeight.sm`（行内名称旁） |
| 高度 `md`（默认） | 20 | `content.chipHeight.md`（区块标题旁、可点 chip） |
| 高度 `lg` | 24 | MUI 小 chip 原高；承载内容的 chip（模型名、筛选、可删除的值） |
| 字号 | sm / md：`textRole.badge`（11 / 500）；lg：`textRole.label`（12 / 500） | `text.ts` |
| 水平内边距 | 6 / 6 / 8 px | — |
| 圆角 | `radius.chip`（6px） | `radius.ts` |
| 图标 | `iconSize.xs`（14），与文字间距随内边距 | `iconSize.ts` |
| hover | 仅背景状态层：中性 `action.selected`，色调加深到 `alpha(main, .16 / .28)`；不换边框 | `states.ts` 规则 |
| disabled | 文字 `text.disabled`，背景 `action.hover`，**不用 opacity** | — |

与 `content.chip.height` 的关系：`content.ts` 不变，`chip.height.sm / md` 直接引用它；`lg` 24 是新增的第三档（原来是 MUI 默认值）。

裸 MUI `<Chip size="small">`（主题层 `MuiChip`）也落在 `lg`：24 高、12px / 500、`radius.chip`。`<Chip>` 的直接使用由 lint 禁止（见 §5）。

## 3. 色调与外观

色调（`tone`）= 含义；外观（`look`）= 响度。色调取自 `tone.ts` 的 `toneColors`（调色板的淡底 + 可读的字色），`solid` 取自 `status.ts` 的固定状态色。

| tone | soft（默认） | outline | solid |
|---|---|---|---|
| neutral | `action.hover` 底、`text.secondary` 字 | 透明底、`divider` 边框 | `text.secondary` 底、白字 |
| primary | 主色 10%（暗 20%）底、主色深字 | 透明底、主色 40% 边框 | 主色底、白字 |
| success / warning / error / info | 同色 10% 底、该色深字 | 透明底、该色 40% 边框 | `getStatusColor` 底、白字 |

用法：`soft` 是默认；"关"的可点 chip 用 `neutral + outline`，"开"用 `primary + soft`（与 `softSelectedColors` 同配方，选中态只有一份）；`solid` 只给需要一眼读到的状态（日志级别、请求 OK / ERR、探测结果）。`chipTone(statusTone)` 把 `status.ts` 的 tone 转成 chip tone（critical → error，muted → neutral）。

## 4. 迁移清单

- 全部 `<Chip>`（约 109 处，59 个文件）改为 `<Tag>`：颜色 / 变体 / 尺寸按上表映射，手写的 `height` / `fontSize` / `fontWeight` / `& .MuiChip-label { px }` 删除。
- System 页的本地 `chipSx` 删除（语言 / 主题 / 界面模式选择）。
- `RegionBadge`：`*.50` 色阶 → `tone`（cn error / self-hosted warning / global primary）。
- 日志、请求、探测结果的白字状态块 → `look="solid"`。
- `RequestJourney.KindBadge`、`NodeTag` 改用 Tag（NodeTag 保留路由图自己的强调色，只借用高度 / 字号 / 圆角）。
- Projects 的 `pillStyle.pill`、`ConflictBadge`、`threadStatus` 里的 pill 合并为一份（引用 chip token；hover 由换边框改为背景状态层）；ChoiceList 标记、Run 计数、Codex 徽标、待办数手写 Box → `<Tag component="span">`。

## 5. 守卫

`scripts/check-style-literals.mjs` 新增严格规则 `chip`：`@tingly/ui` 的 `Tag.tsx` 之外不得出现 `<Chip`。

## 6. 特例与可见变化

- 保持 24 高的内容 chip（模型名、筛选）= `lg`；原来写 22 的行内状态变 20。
- 原来默认 13px 的状态标签现在 12px（lg）或 11px（md / sm）。
- Projects pill 从 22 高 12px 改为 20 高 12px（`chip.height.md` + `text.lg`），hover 不再改边框。
- 保留原样：图片上的序号标（`overlay.plate` 底）、行内代码、`kbd`、状态点（`StatusDot`，颜色在点上、文字保持中性）、Badge 的红点 / 数字角标（MUI `Badge` 的 dot 用法，未改）。
- NodeTag 的路由图强调色（`routeGraphColors`）是图专用色，不并入色调表。
