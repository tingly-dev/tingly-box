# 按钮 Token

状态：已实现（几何在 `frontend/packages/ui/src/theme/buttons.ts`，由主题 `MuiButton` / `MuiToggleButton` 覆盖应用）。颜色、hover、disabled 不在这里：颜色走调色板，hover / disabled 复用 `states.ts`（`layout-tokens.md` §7）。

## 1. 盘点（2026-12-30）

全站约 607 个 `Button`、364 个 `IconButton`、73 个 `ToggleButton`、37 个 `ToggleButtonGroup`。

- `Button`：345 个 `size="small"`，245 个未写 size（medium），1 个 large。variant：contained 161、outlined 121、text 23。几乎所有页面都用 small，medium 多是单个主操作（空状态、登录）。
- 不一致：`minWidth` 取过 100 / 110 / 112 / 120 / 150；`py: 0.1`；`fontSize` 在文字按钮上被改成 11 / 12；`ModelTestPage` 的按钮圆角 12（其余 8）；`height: 40` 的 Button 贴着 TextField（见 §5）。
- `IconButton`：`size="small"` 317 个，padding 取过 0.25 / 0.3 / 0.5 / 0.625；固定宽高 24 / 28 / 32 / 40 / 44 并存，其中 44 是触摸目标（`narrowTouchStyles` / 手机壳）。
- `ToggleButton`：默认 padding 11px，页面各自改 `px` / `py` / `fontSize`（micro / sm / md），高度 26 / 28 / 30 / 32 / 36 并存。

## 2. 取值

Button（`buttonSize`，高度是 `min-height`，行高固定 20px，所以高度来自 token 而不是字体度量）：

| size | 高度 | 字号 | 水平 padding（沿用 MUI） | 用途 |
|---|---|---|---|---|
| small | 30 | 13 | contained 10 · outlined 9+边框 · text 5 | 默认：工具栏、行、对话框 |
| medium | 36 | 13 | 16 · 15+边框 · 8 | 单个主操作 |
| large | 42 | 14 | 22 · 21+边框 · 11 | 首屏大按钮 |

依据：沿用现有视觉。原值 small 30.75、medium 36.5、large 约 42.5，只统一到整数，差 ≤1px；large 字号原为 15，收到 14（正文档位）。图标间距沿用 MUI（8，向 padding 内拉 4 / 2），已一致；图标尺寸见 `iconSize`。圆角 `radius.row`（8）。`buttonMinWidth = 100`：对话框 / 向导的操作按钮（上一步 / 下一步、运行、刷新），成对时对齐。

IconButton（字形来自 `iconSize`，hit 区 = 字形 + 2×padding）：

| 档 | padding | 字形 | 尺寸 | 用途 |
|---|---|---|---|---|
| inline（`iconButtonPadding.inline`） | 2px | 16 | 20 | 值旁的复制 / 移除 / 打开 |
| compact（`iconButtonPadding.compact`） | 4px | 16 | 24 | 数据行、chip 上的编辑 / 删除 / 关闭 |
| small（MUI `size="small"`） | 5px | 18 | 28 | 工具栏、卡片角 |
| medium（MUI 默认） | 8px | 20 | 36 | 单个图标操作 |

手机壳 / 窄屏的 44px 触摸目标由 `phone.ts` 的 `tapTargets` 保证（`min-height` / `min-width`），不受以上取值影响。

ToggleButton：`size="small"`（分段控件）padding `4px 10px`、字号 13、行高 20，高度 28+边框 = 30，与 small Button 同高；`textTransform: none` 进主题。工具栏中与 36px 控件并排的（`TOOLBAR_CONTROL_HEIGHT`）、设置行里的 26px 分段（`controls.ts`）是有意的例外，自己声明高度。

## 3. 变体对应

| 语义 | 写法 |
|---|---|
| 主操作 | `variant="contained"`（color primary） |
| 次要 | `variant="outlined"` |
| 幽灵 / 文字 | `variant="text"`，页内安静文字钮 `color="inherit"` + `quietTextButtonSx` |
| 危险 | `color="error"`（contained 用于确认删除，outlined 用于入口） |
| 图标按钮 | `IconButton` + `quietIconSx`（`states.ts`） |

不新增 variant，不覆盖颜色；hover 是 Material 背景层，disabled 是 `text.disabled`，均来自 `states.ts`。

## 4. 页面侧收口

- 去掉对 Button 字号 / 圆角 / `py` 的零散覆盖（ModelTestPage、RequestEditor、SessionQuotaRing、NeedsYouView、Mask / Sketch 工具栏）。
- 对话框 / 向导按钮的 `minWidth` 100–150 统一为 `buttonMinWidth`。
- IconButton 的 `p: 0.25 / 0.3 / 0.5 / 0.625` 统一为 `iconButtonPadding.inline / compact`。

## 5. 有意保留

- `PathInput` / `RepoField` 的 `height: 40`：与相邻 TextField 对齐，属表单控件，由 form 线程处理。
- Bench 的 `TargetPicker` / `BenchAxes`、Routing 的 `PluginButton`：下拉触发器，外观是字段而不是按钮。
- `ChatPage` 标题菜单（600 字重）、侧栏「新建」（600、主色）：有意强调。
- 窄屏 / 手机的 44px 目标。
