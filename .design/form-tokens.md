# 表单控件 token

代码：`frontend/packages/ui/src/theme/forms.ts`（`form`、`formComponents`、`denseFieldSx`）。`formComponents` 由 `base.ts` 并入主题，所以裸写 `<TextField />`、`<Select />`、`<Switch />`、`<Checkbox />` 就是规范外观，页面不用再写 `sx`。颜色（边框、聚焦、错误）仍在 `ThemeTokens` / `factory.ts`；hover / disabled 见 `states.ts` 与 `layout-tokens.md` §7。

## 1. 盘点（改前）

| 项 | 现状 | 问题 |
|---|---|---|
| 单行输入高度 | `size="small"` 37px（MUI 8.5px 内边距 + 20.1px 行高）；不写 size 的 43 个 TextField、21 个 Select 是 `medium`，约 53px | 同一对话框里 small 的 TextField 和不写 size 的 Select 高度不一样；`small` 在 1055 处手写 |
| 页面自定高度 | 32（SearchField、配置行）、36（`TOOLBAR_CONTROL_HEIGHT`）、40（项目设置 `CONTROL_HEIGHT`、`ModelProfileSelect`、快速配置 Select） | 各写各的数字，`py: 0.625` / `0.75` / `1` 手调 |
| 浮动标签 | MUI 缩放 0.75 → 10.5px | 低于全站 12px 下限 |
| 辅助 / 错误文字 | MUI 默认（12px，缩进 14px，上边距 3px） | 与输入框文字缩进巧合一致，但没有 token |
| 菜单项 | MUI 默认：桌面 `minHeight: auto`，高度由 `1.6` 行高决定（约 34px），左右 16px；个别页面 `minHeight: 40` | 下拉列表比它的输入框还高 / 对不齐 |
| Switch | 43 处 `small`（40×24），12 处不写（58×38） | 同一页面两种开关 |
| Checkbox / Radio | 约 15 处 `small`（20px 图标），约 8 处 medium（24px） | 同上 |
| 窄屏 | 手机外壳下输入框 `minHeight: 44`、字号 16px；窄屏触摸浏览器没有输入框规则 | 勾选框点击区 38px |

## 2. Token

| token | 值 | 依据 |
|---|---|---|
| `form.height.compact` | 36 | 默认，所有页面、对话框、工具条的字段；等于已有的 `TOOLBAR_CONTROL_HEIGHT`，原 small 的 37 落到整数 |
| `form.height.regular` | 40 | `size="medium"`；项目设置、Claude Code 快速配置里已经在用的 40 |
| `form.height.dense` | 32 | 单行设置行、搜索框（`SearchField`、`ClaudeCodeProfileOverrides` 已在用）；`denseFieldSx` |
| `form.lineHeight` | 20 | 输入文字的行高盒；上下内边距 = (高度 − 20) / 2 |
| `form.padX` | 14 | MUI 的水平内边距；输入文字、菜单项文字、辅助文字三者左对齐 |
| `form.menuItem` | 高 36，左右 14 | 与 compact 字段等高，展开的列表读起来像字段本身；窄屏触摸仍是 44 |
| `form.label.shrinkFontSize` | 12 | 浮动标签不低于 12px，缺口（notch）同步放宽 |
| `form.choice` | 图标 20，内边距 9（窄屏触摸 12） | 20 + 2×9 = 38 桌面；20 + 2×12 = 44 窄屏触摸最小点击区 |

默认 props：`TextField` / `Select` / `FormControl` / `Autocomplete` / `Switch` / `Checkbox` / `Radio` 都默认 `size="small"`，`size="medium"` 才是 regular。辅助 / 错误文字：`fontSizes.sm`（12px），行高 1.4，上边距 4px，左右缩进 `form.padX`；错误色沿用 `t.error`。

## 3. 窄屏

- 勾选框 / 单选框在 `PHONE_QUERY`（< 600px 且触摸）下内边距 12px；`FormControlLabel` 与 `MenuItem` 最小高度 `mobile.tapMin`（44）。`narrowTouchStyles` / `phoneShellStyles` 没有改。
- 16px 输入框防缩放仍只在手机外壳（`phoneShellStyles`）生效，高度 `minHeight: 44` 在外壳内覆盖 compact 的 36。窄屏触摸浏览器（非外壳）的输入框保持 36px / 14px，与改前一致，没有扩大范围。

## 4. 没做

- 表单行布局与宽度限制：属于间距体系，不在本批。
- 滑块、数字输入的步进按钮：用得少且已一致，保持原样。
- Projects 里按钮与输入框并排的 `height: 40`（`PathInput`、`RepoField` 的浏览 / 添加按钮）：属于按钮，未动。
