# 文字角色 token（text roles）

> 代码：`frontend/packages/ui/src/theme/text.ts`；字号步进仍是 `theme/fonts.ts` 的 `fontSizes`。承接 [`visual-system.md`](./visual-system.md) §2.1，本文把「什么文字用哪一档」落成可引用的角色对象。

## 1. 用法

- **正文类文字用 Typography variant**：主题的 `h3 / h4 / h6 / body1 / body2 / caption / subtitle2 / overline` 由 `typeVariants()` 用角色生成，所以 variant 就是角色，不必再写 `fontSize`。
- **其余场景（Box、Chip、表格单元、输入框、`styled`）展开角色**：`sx={{ ...textRole.caption }}`、`sx={{ ...textRole.mono }}`。从 `@tingly/ui/theme/text` 引入。
- 不要再手写 `fontSize` 字面量（lint 已拦 rem/px 字符串）、`fontWeight` 只用 400 / 500 / 600（lint 已拦 bold / 650 / 700+）。
- 颜色不在角色里（除 variant 本身带的主/次色）；走 `text.primary / secondary / disabled`。

## 2. 角色表

| 角色 | 字号 / 行高 / 字重 | Variant | 用在 |
|---|---|---|---|
| `pageTitle` | 20 / 1.4 / 600 | `h3` | 页标题（`PageHeader`） |
| `sectionTitle` | 16 / 1.5 / 600 | `h4` | 分区标题、对话框标题 |
| `cardTitle` | 14 / 1.45 / 600 | `h6` | 卡片标题、行标题、表格块标题（`tableTitleSx`） |
| `body` | 14 / 1.6 / 400，主色 | `body1` | 正文 |
| `secondary` | 13 / 1.55 / 400，次色 | `body2` | 次要正文、说明、表格单元 |
| `caption` | 12 / 1.5 / 400，次色 | `caption` | 元信息、时间、表单说明、表头 |
| `label` | 12 / 1.5 / 500，次色 | `subtitle2` | 字段 / 分组小标题 |
| `badge` | 11 / 1.4 / 500 | — | 徽标、计数、kbd 提示 |
| `eyebrow` | 11 / 1.5 / 600，大写，字距 0.05em | `overline` | 分区上方的大写小标签（Dashboard 分组、MCP 区域、Projects 弹层小节） |
| `mono` | 13，等宽 | — | URL、Key、命令、模型名 |
| `monoSmall` | 12，等宽 | — | 表格 / 紧凑行里的 id、token、user id（Team keys 的 Token / User 列） |
| `numeric` | `tabular-nums` | — | 叠加在任何角色上：计数、金额、会随时间变化的数字 |
| `figure` / `figureLarge` | 20 / 24，600，tabular | — | 统计卡的大数字 |

另有 `truncateSx`（单行省略，flex 里配 `minWidth: 0`）和 `wrapAnywhereSx`（key、路径、URL 允许折行）。

字重只有 400 / 500 / 600；字间距只有 `eyebrow` 带（0.05em），其余一律 normal。`h1`、`h2`、`h5` 仍在主题里但没有对应角色，不新增使用。

## 3. 桌面 / 窄屏

角色在两种宽度下不变。窄屏（phone shell）的可读性靠 `phone.ts` 把控件抬到 44px，不放大文字；12px 仍是用户要读的文字的下限（rail 标签等 11px 例外见 `nav.ts`）。

## 4. 本轮统一的不一致

- 大写小标签的字距原有 0.3px / 0.4px / 0.04em / 0.05em / 0.08em 五种 → 全部 `eyebrow` 的 0.05em（`overline`、Dashboard 分组、热力图、Projects 三个弹层、MCP 区域、请求日志的类型徽标）。
- 游离字号：图片库 / 提示词 / 配置对话框等处的 `13` → `fontSizes.md`；`10`、`11`（文字）→ `fontSizes.micro`；`11.5`（MCP chip、WorkBuddy 代码块）→ `micro` / `sm`。
- 等宽文字：`fontFamily: fontMono, fontSize: fontSizes.md/sm` 的组合约 50 处统一为 `textRole.mono` / `monoSmall`（值不变）。
- 迁移规则：新代码用角色；旧的 `fontSize: fontSizes.x` 单写仍合法（不强制全量迁移），但同一语义的组合（等宽、大写小标签）必须走角色。
