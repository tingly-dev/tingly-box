# Token lint 守卫总表

> 状态：2026-12-30。守卫在 `frontend/scripts/check-style-literals.mjs`（`pnpm lint` 的一部分），冻结基线在 `frontend/scripts/style-literals-baseline.json`。其余检查：`check-api-arrays`、`check-feature-boundaries`、`check-import-paths`。规范本身见 [`visual-system.md`](./visual-system.md) 与各 `*-tokens.md`。

## 机制

- 扫 `src/`、`packages/` 下的 `.ts/.tsx`（不含测试、`.d.ts`、`client/`、`mocks/`、`locales/`、`assets/`）。**`theme/` 目录、`Tag.tsx`、两个 canvas 包的 `colors.ts` 是例外**：值就该定义在这里。
- **严格规则**：任何命中都失败，没有基线。**基线规则**：每文件命中数不得超过 `style-literals-baseline.json`；降下来后 `node scripts/check-style-literals.mjs --update` 重新冻结（只降不升；`--update` 不会把严格规则写进基线）。
- 基线里剩下的命中每次 `pnpm lint` 都以 `warning style-literals(规则): 文件 — N left` 报出（不失败），末尾一行给各规则总数，方便看迁移进度。
- 豁免：没有行内注释豁免。真要固定的值（品牌色、图表系列、图片遮罩）放进 `theme/` 里一个有名字的 token，调用处引用 token。新增基线条目需要在 PR 里说明理由。
- 误报处理：正则规则先去掉注释再匹配；AST 规则（iconSize / motion / space）只看属性赋值和 JSX 属性。

## 规则一览

| 规则 | 级别 | 检查什么 | 应使用 | 文档 |
|---|---|---|---|---|
| `colour` | 严格 | 十六进制、`rgb()/rgba()` | palette / `theme/tone.ts` / 命名 token | visual-system §2 |
| `namedColour` | 严格 | `color` / `bgcolor` / `border*Color` / `outlineColor` 等属性上的 `'white'`、三元的第一支，以及 `fill="red"` 等命名 CSS 颜色（`grey.100` 这类 palette key 不算） | `*.contrastText`、palette key、`overlay.badgeInk` 等 | 本文 |
| `radius` | 严格 | `borderRadius` 数字、`'8px'`、`'8px !important'`、`'0 4px 4px 0'`（`0`、`'50%'` 允许） | `radius.*`（sx）/ `radiusPx.*`（模板字符串、inline style） | visual-system §2 |
| `cornerRadius` | 严格 | `borderTopLeftRadius` 等单角圆角的数字 / px（MUI 不缩放单角，数字就是 px） | `radiusPx.*`；多值写 `` `0 ${radiusPx.chip}px …` `` | 本文 |
| `weight` | 严格 | `fontWeight` 700/800/900/650/`bold` | `fontWeights.*` | `theme/text.ts` |
| `shadow` | 严格 | 数字 `boxShadow`、`theme.shadows[n]` | `elevation.*` | card-tokens |
| `zIndex` | 严格 | 11+ 的 `zIndex`、`theme.zIndex.modal` 等 | `Z_INDEX` | overlay-tokens |
| `breakpoint` | 严格 | `(min/max-width: N)`、`innerWidth >= N` | `media` / `container` / `breakpoint` | responsive-tokens |
| `transition` | 严格 | `transition` 字面时长、`transitions.create`、`timeout={N}`、对象式 timeout、`transitionDuration`、同文件常量 | `transition()` / `motion.duration` | `theme/motion.ts` |
| `iconSize` | 严格 | 图标上的数字 `fontSize` / `size`（含响应式、共享 `iconSx` 对象、`'& svg'`） | `iconSize.*` | `theme/iconSize.ts` |
| `space` | 严格 | `p/m/gap/spacing` 等上不在阶梯的数字 | `space.*` 阶梯 | spacing-tokens |
| `chart` | 严格 | recharts 文件里的字面 `margin` / `tick` / `strokeDasharray` / 容器高度 | `chartMargin` / `chartTick` / `chartLine` / `chartHeight` | chart-tokens |
| `chip` | 严格 | `<Chip` 出现在 `Tag.tsx` 之外 | `<Tag>` | chip-tokens |
| `textSize` | 基线（仅 `Markdown.tsx` 3 处） | `fontSize: '0.85rem'` / `'13px'` | `fontSizes.*` / `textRole.*` | `theme/text.ts` |
| `fontWeightLit` | 基线 | `fontWeight: 400/500/600`（含带引号的 `'600'`） | `fontWeights.regular/medium/semibold` 或 `textRole.*` | `theme/text.ts` |
| `lineHeightLit` | 基线 | `lineHeight: 1.4` / `'1.4'` 这类小数（`0`、`1`、整数视为重置，不计） | `textRole.*` / typography variant | `theme/text.ts` |
| `letterSpacingLit` | 基线 | `letterSpacing` 数值（`0` 重置不计） | `textRole.eyebrow` / `badge` | `theme/text.ts` |

### 新增规则（2026-12-30）与处理方式

- **严格、已迁移**：`namedColour`（5 处：`color: 'white'` → `*.contrastText` / `overlay.badgeInk`）、`cornerRadius`（1 处）、`radius` 扩展到 `'8px !important'` / 多值字符串（2 处）。`breakpoint` 原来实际只是没写进 `STRICT` 集合，现在补上，`--update` 不会再把它冻进基线。
- **基线**：`fontWeightLit` 304 处 / `lineHeightLit` 91 处 / `letterSpacingLit` 9 处，分布在 189 个文件。量大且大多是 sx 里的一次性微调，机械迁移会让大批文件的外观和 import 同时变动，所以先冻结、只降不升；改到哪个文件就顺手迁走那个文件的命中，并 `--update`。
- 基线规则的目标是升级为严格：命中清零后把规则名加进 `STRICT`。

## 评估后没有加规则的项（原因）

| 项 | 为什么不做 |
|---|---|
| 非图标上的裸数字 `fontSize: 14` | 与图标尺寸共用同一个属性，静态上分不清是文字还是图标；图标一侧已由 `iconSize` 规则覆盖，文字一侧靠 `textSize`（带单位的字符串）和 code review。 |
| `Card` / `Paper` / `Box` 上写死卡片 padding、分割线、头部条高度 | 同样的 `p: 2`、`borderBottom: 1` 在任何 Box 上都合法，规则无法判断“这是卡片”。卡片圆角 / 阴影已由 `radius`、`shadow` 覆盖；padding / 头部条靠 `SectionCard` / `card.ts`，review 检查。 |
| Dialog / Popover / Menu / Tooltip 的 `maxWidth`、`width`、`minWidth` 字面量 | 约 70 处，多数是内容约束（tooltip 最大宽、截断列宽），不是浮层档位；规则会大面积误报。浮层宽度档位见 overlay-tokens，review 把关。 |
| 跨文件的 motion 常量 | 需要解析 import 图；同文件常量已覆盖。 |
| CSS 类 / 全局样式里的 spacing | 仓库里没有自写 CSS 文件的 spacing 约束入口（样式都在 sx / styled），无命中可守。 |
| 手绘 SVG 的颜色 | `colour`（十六进制 / rgb）和 `namedColour`（`fill="red"`）已覆盖；`fill="currentColor"` / `none` 放行。 |

## Token → 使用位置 → 规则 对照表

| Token | 定义 | 应使用 | Lint |
|---|---|---|---|
| 间距 `space` | `theme/space.ts` | sx 的 `p/m/gap/spacing` 阶梯值 | `space` |
| 文字 `fontSizes` / `fontWeights` / `textRole` | `theme/text.ts`、`fonts.ts` | 所有文字大小、字重、行高、字距 | `textSize`、`weight`、`fontWeightLit`、`lineHeightLit`、`letterSpacingLit` |
| 圆角 `radius` / `radiusPx` | `theme/radius.ts` | sx / 模板字符串 | `radius`、`cornerRadius` |
| 阴影 `elevation` | `theme/elevation.ts` | `boxShadow` | `shadow` |
| 卡片 / 区块 | `theme/card.ts`、`section.ts`、`SectionCard` | 卡片 padding、头部条、页脚 | （圆角 / 阴影间接覆盖；其余 review） |
| 表格 / 按钮 / 表单 | `table.ts`、`buttons.ts`、`forms.ts` | 对应组件样式 | 间接（colour / radius / space） |
| 断点 `responsive` | `theme/responsive.ts` | media query、`innerWidth` 判断 | `breakpoint` |
| 层级 `Z_INDEX` | `theme/zIndex.ts`、`layers.ts` | 浮层 zIndex | `zIndex` |
| 状态 `states.ts` | `quietIconSx`、`disabledInkSx` 等 | hover / disabled / 菜单打开 | `colour`（disabled 用颜色，不用 opacity，review） |
| 图标 `iconSize` | `theme/iconSize.ts` | 图标尺寸 | `iconSize` |
| 动效 `motion` | `theme/motion.ts` | transition / timeout | `transition` |
| 图表 `chart` | `theme/chart.ts` | recharts 参数 | `chart` |
| 标签 `Tag` / `chipSx` | `theme/chip.ts`、`Tag.tsx` | chip / badge | `chip` |
| 触控目标 `mobile.tapMin` | `theme/mobile.ts` | 44px 最小触控行高 | — |
| 颜色 | palettes、`tone.ts`、`status.ts`、`overlay.ts` | 所有颜色 | `colour`、`namedColour` |
| Feature token | `imageTokens.ts`、`chatTokens.ts`、`referenceTokens.ts`、`usageTokens.ts`、projects `theme/tokens.ts` | feature 内部尺寸 | 无（尺寸自有，不重复通用 token） |

### 本轮 token 文件自查

- 同名导出：`theme/` 与全部 `*Tokens.ts` 之间没有重名。
- 同义不同值：`chatRow.touch` 原来自己写 `44`，与 `mobile.tapMin`（44）同义，现改为引用 `mobile.tapMin`，避免以后其中一个改了另一个没改。
- `imageTokens.ts` / `chatTokens.ts` / projects `tokens.ts`：没有裸 `fontSize` / `fontWeight` / `borderRadius` / `boxShadow`，仅有 feature 自有的宽度、`clamp()` 档位和滚动上限。
