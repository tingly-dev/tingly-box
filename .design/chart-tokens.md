# 图表 Token（Chart tokens）

图表（recharts）的颜色、字号、边距、高度、tooltip、图例原来散落在 3 个图表文件里：Token 日/小时图、Quota 历史图。现在统一到 `@tingly/ui/theme/chart`（`frontend/packages/ui/src/theme/chart.ts`），新图表直接引用，不再自己写数值。

## 盘点（改动前）

| 项 | Token 日/小时图 | Quota 历史图 | 问题 |
| --- | --- | --- | --- |
| 系列色 | `palette.dashboard.token`（经 `getThemeChartStyles`） | 状态色 / `primary` | 系列色已走 palette，无裸色 |
| 网格 | `dashboard.chart.grid`，虚线 3 3，0.6 | `divider`，虚线 3 3，0.6 | 两处取色不同；dark 下 `divider` 与 `grid` 各自偏淡 |
| 坐标轴线 | `dashboard.chart.axis`，1.5px | 无轴线 | 粗细不一 |
| 刻度字 | 12px / 500 | 11px / 400 | 字号字重不一致 |
| hover 光标 | 裸色 `rgba(0,0,0,.05)`（`dataviz.chartCursorFill`） | `action.hover` | **dark 下黑色 5% 几乎不可见** |
| tooltip | 圆角 12、padding 16、无阴影 | 圆角 8、padding 10、无阴影 | 两种尺寸；浮层没用 elevation |
| 图例/tooltip 色块 | 14 / 10px，圆角用卡片档（实际显示为圆点） | — | 尺寸写死 |
| 高度 / 边距 | 280；`{12,5,5,5}` | 200；`{8,12,0,0}` | 两档，但数值写在每个图里 |
| 空数据 | 最小高度 280 | 文案占位 | 数值写死 |

## Token

- `chartHeight`：`standard` 280（Dashboard 主图）、`compact` 200（卡片内的行级图）。
- `chartMargin` / `chartAxis`：两档的 recharts margin、Y 轴宽、X 轴高。
- `chartLine`：网格虚线 `3 3`、透明度 0.6、轴线 1px、参考线虚线、系列线宽。
- `getChartColors(theme)`：`series.{cache,input,output}`、`grid`、`axis`、`tick`、`cursorFill`。全部来自主题 palette：`palette.dashboard.token / chart` 与 MUI 的 `text.secondary`、`action.hover`；没有 dashboard 组时回退 light。
- `chartTick(theme)`：刻度字 12px（caption 档）、400、`text.secondary`。
- `chartTooltipSx`：paper 底、1px `divider` 边、`radius.row`（8px）、`elevation.floating`、内边距 10px；`chartTooltipDivider` 为 tooltip 内分隔线。
- `chartSwatch`：图例 14 / tooltip 10 / 小圆点 6；色块为圆点（`50%`）。
- `chartEmptyMinHeight`：空数据块最小高度 = 主图高度，数据到来时卡片不跳动。

## 系列色板与对比度

沿用现有 `dashboard.token`（安静、不新增色）：input 蓝、output 绿、cache 中性灰。对各自主题的 paper 计算对比度：

| 系列 | Light（#fff） | Dark（#181c26） |
| --- | --- | --- |
| input | #3B82F6 → 3.68:1 | #60A5FA → 6.70:1 |
| output | #10B981 → 2.54:1 | #34D399 → 8.86:1 |
| cache | #cbd5e1 → 1.48:1 | #94a3b8 → 6.64:1 |

Dark 下都过 3:1。Light 下 output 绿和 cache 灰低于 3:1：cache 是叠层底座、刻意淡化，output 绿有 2px 描边；本 PR 不改色，改了会改变观感，是否加深见 PR 描述的待定项。Quota 图沿用状态色（`success/warning/error.main`，见 `QuotaHistoryView` 注释里的对比度表）。

## 守卫

`scripts/check-style-literals.mjs` 新增严格规则 `chart`：引入 recharts 的文件里不得写字面 `margin={{`、`tick={{`、`strokeDasharray="…"`、`<ResponsiveContainer height={数字}>`，应改用本文的 token。裸颜色由已有的 `colour` 规则覆盖。

## 本次可见变化

- Quota / Token 图刻度字统一 12px/400（Token 图原为 500，Quota 图原为 11px）。
- 轴线 1.5px → 1px；Quota 图网格取 `dashboard.chart.grid`（原 `divider`），dark 网格由 6% 白提到 12% 白（原值叠 0.6 透明度后基本看不见）。
- Token 图 hover 光标改为 `action.hover`，dark 下可见。
- Tooltip 统一为一种尺寸（圆角 8、内边距 10px、`elevation.floating`）。

- Quota 图的光标线和空白日分隔线仍用 `divider`；空白日分隔虚线 `2 3` 统一为 `3 3`。
- 网格线调亮只改了 dark 主题（`palettes/dark.ts`）；light / claude / ds 的值未动。

## 未动

Heatmap 配色（`theme/dataviz.ts`，数据编码色，GitHub 风格）不在本次范围；Heatmap 几何、QuotaRing、规则图箭头见 [`heatmap-quotaring-bench-tokens.md`](./heatmap-quotaring-bench-tokens.md)。
