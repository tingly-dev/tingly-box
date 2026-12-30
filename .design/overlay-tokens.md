# 浮层与层级 token

代码：`frontend/packages/ui/src/theme/layers.ts`（尺寸 / 圆角 / 主题覆盖）、`zIndex.ts`（层级阶梯）。图片上的遮罩色在 `overlay.ts`（另一回事）。阴影用 `elevation.ts`，间距、圆角、文字沿用 `space` / `radius` / `textRole`。

## 盘点（改之前）

| 浮层 | 现状 | 不一致 |
| --- | --- | --- |
| Dialog | ~120 处；宽度靠 MUI `maxWidth`：xs 5、sm ~30、md ~15、lg ~6、xl 2，另有 `maxWidth={false}` 全屏画廊/SVG 编辑器；圆角主题 12px，但 8 处页面又写一遍 `radius.card`；阴影是 MUI 默认 elevation 24，仅 App/AuthContext 两处用 `elevation.overlay` | 标题 14px（h6 被主题缩成卡片标题），30+ 处页面自己改 `pb: 1` / `fontSize`；Actions 24 处自写 `px:3 pb:2`；手机上 MUI 默认距屏幕边 32px |
| Drawer | 主题给所有方向都加 `borderRight`；底部弹窗圆角（`mobile.sheetRadius`）、`pb: safeAreaBottom` 在 3 个页面各抄一遍 | 右侧抽屉边框画在外沿；底部弹窗高度各自定 |
| Popover / Menu | Menu 有边框 + `shadow.menu`；Popover 无阴影（MUI 默认 8）；页面里 6 处自己写 `radius.card` | 圆角 / 阴影因组件而异 |
| Tooltip | 12px 字，MUI 默认 4px 圆角 | 圆角与其余浮层不成体系 |
| Toast | `NotificationProvider`（右上 24px / 手机 10px，宽 ≤400）；`PageLayout` 另有一条右下 ≤600 的通知条 | 位置和宽度各一套，数值写在组件里 |
| Backdrop | MUI 默认黑 0.5；SplitView 自己用 `background.default` 0.55 + blur | — |
| z-index | `zIndex.ts` 的 `Z_INDEX`（modal 1200、popover 1300、tooltip 1400，与 MUI 的 1300/1300/1500 不同且基本无人用）；手写 1260 / 1250 / 1000；`theme.zIndex.modal ± 1`、字符串 `'tooltip'`/`'modal'` | 同一层级多种写法 |

## Token

**z-index 阶梯**（`Z_INDEX`；`muiZIndex` 交给 `createTheme({ zIndex })`，MUI 组件与自写层同一套数）：

| 名 | 值 | 用在 |
| --- | --- | --- |
| `main` / `rail` / `coach` | 10 / 100 / 103 | 应用外壳：内容区、导航栏、指向导航栏的 CoachMark |
| `fab` | 1050 | 回到顶部按钮 |
| `appBar` | 1100 | MUI AppBar |
| `drawer` | 1200 | MUI Drawer |
| `pane` / `paneScrim` | 1250 / 1260 | Projects 浮动窗口 / 最大化遮罩 |
| `modal` = `popover` | 1300 | Dialog、Menu、Popover（MUI Popover 也是 Modal，靠 DOM 顺序） |
| `belowModal` / `aboveModal` | 1299 / 1301 | 要压在对话框下面的悬停预览 / 从对话框里打开、必须盖过它的抽屉和菜单 |
| `snackbar` / `toast` | 1400 / 1401 | 通知条 / 通知栈 |
| `tooltip` | 1500 | Tooltip、悬停预览 |

卡片内部的局部叠放（徽标压缩略图、sticky 头）用 1–10 的小整数，不入阶梯（`LOCAL_MAX = 10`）。

**Dialog**（主题统一，`layers.dialog`）
- 宽度是 MUI `maxWidth` 档 + `fullWidth`，按内容选：`xs` 确认 / 单问题，`sm` 表单 / 配置，`md` 宽表单 / 引导，`lg` 浏览器 / 工作台，`xl` 管理器。不再手写像素宽度。
- 圆角 12px（`radius.card`）；阴影 `elevation.overlay`；遮罩 `rgba(15,23,42,.5)`。
- 标题用 `textRole.sectionTitle`（16px / 600，与 text-roles.md「Section / dialog title」一致），内边距 16 24 8；内容保持 MUI 默认；操作区 8 24 16。手机宽度（< sm）左右 16px。
- 手机宽度：对话框距屏幕边 16px（原 32px），`fullScreen` 的不受影响。

**Drawer / 底部弹窗**：边框画在贴着内容的那一侧（左抽屉右边框、右抽屉左边框、底部上边框）；底部弹窗圆角 `theme.spacing(mobile.sheetRadius)`（24px）、`maxHeight: 90dvh`、`padding-bottom: safeAreaBottom`，写在主题里，页面不再重复。

**Menu / Popover / Tooltip**：Menu 圆角 8（`radius.row`），Popover 12（`radius.card`），二者共用 `shadow.menu`；Tooltip 圆角 6（`radius.chip`）、`textRole.caption`、`maxWidth: 320`。

**Toast**（`layers.toast`）：右上，距边 24（手机 10 + 刘海安全区），宽 ≤ 400，z 为 `toast`。

## 特例

- 全屏画廊 / SVG 编辑器（`fullBleedDialogPaperSx`）、图片 Lightbox：`maxWidth={false}`，自管尺寸。
- Projects 设置对话框 1000px、目录选择器固定高度等：内容特定，保留。
- `PageLayout` 的右下通知条（≤600）与通知栈（≤400）位置不同，行为不变，只统一 z-index；合并是另一件事。
- Popover / Menu 的 `minWidth` / `width` 取决于内容（选择器 240–360），不入 token。

## 守卫

`scripts/check-style-literals.mjs` 规则 `zIndex`（严格，无基线）：`zIndex` 为 11 以上的数字字面量、`'modal'` 等字符串别名、`theme.zIndex.modal` 之类，一律用 `Z_INDEX`。
