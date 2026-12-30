# Image 工作区 Token

Image 工作区（起点页、绘画工作台、结果与历史、灯箱、素材库、提示词助手）的尺寸与布局常量集中在 `frontend/src/features/image/imageTokens.ts`。间距、文字、圆角、图标、动效和断点仍用全局 token（`space`、`textRole`、`radius`、`iconSize`、`motion`、`responsive`），这里只放 Image 自己的比例、列数、缩略图档位和面板尺寸。全局 token 的语义不在这里改动；严格守卫 `scripts/check-style-literals.mjs` 照常覆盖本目录。

## 盘点结论

已走 token：颜色、圆角、阴影、z-index、动效、图标 ≤23px、断点、间距（均由严格守卫保证）；图库网格用 `grid.fill(gridMin.thumb)`。

此前仍散落的硬编码，现已归口：

| 项 | 之前 | 现在 |
|---|---|---|
| 起点页卡片比例、列数、gap | `ImageHome` 内联 `4 / 5`、`repeat(3|5, 1fr)`、`{xs:1,sm:2}` | `imageStart` |
| 参考图缩略图、来源条、结果缩略图、角标 | 56 / 40 / 36 / 96 / 22 各处字面量 | `imageThumb` |
| 工作台宽度上限、右栏宽度、两栏页输入栏、堆叠结果高度、导入卡高度、提示词框最小高度、说明行宽度 | 1040、`clamp(350px,28vw,410px)`、`minmax(360px,420px)`（两页重复）、`clamp(510px,…)`、260、158、420 | `imageWorkspace` |
| 可滚动文本的最大高度 | 160 / 96 / 480 | `imageScrollMax` |
| 素材库网格与预览 | 2 列、gap 1.5/2、360 | `imageLibrary` |
| 展示档图标 | 28 / 30 / 36 / 44 | `iconSize.xl / display / hero`（#3479 的展示档，不在 Image 里另设） |
| 字号字面量（`fontSize: 14`、`12`、`1.55` 行高） | 素材库、想法转提示词页、生成页副文本 | `textRole.body` / `textRole.cardTitle` / `fontSizes.sm` |

## 与设计决定的关系

`imageStart.cardAspect = '4 / 5'`、`styleColumns = { xs: 3, md: 5 }` 是起点页的决定本身：手机每行三张、4:5 不裁切、整页一屏放得下。改这里就是改产品决定，需同步 [Image 工作区](./image-workspace.md) 与 [手机 UI](./mobile-ui.md)。生成属性不折叠、没有大图标签等行为决定不属于尺寸，不在 token 里。

## 观感变化

- 起点页卡片内的标题（自定义卡、样式卡、设计类型卡）改用 `textRole.sectionTitle`（行高 1.5）；两行的分组标题不变。
- 素材库的片段名、空状态、想法转提示词输入框改用文字角色（行高 1.55→1.6、1.5 等，差异小于 1px）。
- 展示档图标不再在 Image 里另设档，统一用 #3479 的 `iconSize` 展示档。
- 未改的特例：编辑器类对话框（切分、遮罩、草图、SVG 编辑器）内的画布与行高常量属于编辑器自身的像素网格，不抽 token；姿势库/视角弹层的缩略图是按素材比例算出的，保留在各自文件。
