# 项目页右栏：“线程” Tab 的两种视图（线程 | Issue 与 PR）

> 状态：**已定并实现**。
> 审计：[`.research/projects-pane-merge-audit.md`](../.research/projects-pane-merge-audit.md)。
> 前提（另有决定，本文不改）：
> - [projects-main-layout.md](./projects-main-layout.md)：“等你处理” Tab 的内容、数字和默认打开，以及“等你处理”里不重列线程行。
> - 堆叠面板（`projects/.design/stacked-prs.md`，另一项改动）定堆叠怎么显示、怎么合并。本文不依赖它；它合进来以后，堆叠的显示照它的规定放进这个视图。
> - 不加强调色；复用现有组件，新组件先问。

## 1. 背景

- 右栏原来有四个 Tab：`等你处理 N · 线程 · 文件库 · Issue 与 PR N`。“Issue 与 PR”其实是同一批工作换一个维度来看：线程维度下每行是一个线程，issue/PR 维度下每行是一个 PR 或 issue。
- PR 已经在两处出现：线程行下方，以及“Issue 与 PR”里。

## 2. 决定

![线程 Tab 的 Issue 与 PR 视图](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3198/impl-closed-en-1440.png)

- **Tab**：`等你处理 N · 线程 · 文件库`。“等你处理”保持独立，内容、数字、默认打开的规则都不变。
  - 原因：“一处答完所有要拍板的事”和“看工作进展”是两件事。
- **“线程” Tab 有两种视图**：工具行最左边是 `线程 · 8 | Issue 与 PR · 7`，替换原来的“8 个线程”。
  - 两种视图是同一批数据的两种展示，不是两个页面。切换按钮是一个相连的分段控件（沿用 `pillSegments`，即“详细 | 简洁”那种），不像页签；没有颜色。
  - 计数是线程数，以及打开的 issue 和 PR 数，含协调者自己的。
  - Tab 本身不带数字：等你的数只在“等你处理”上；“Issue 与 PR”原来 Tab 上那个灰色数字，挪到了切换按钮上。
- **一个常驻的搜索框，两个视图共用**：在工具行上方，切换视图时不动、不清空。
  - 线程视图按标题（或 `#N`）筛线程；Issue 与 PR 视图按标题、`#N`、`repo#N` 或所属线程名筛。提示文字随视图换。
  - 有搜索词时，切换按钮上的两个计数都是匹配数，切过去之前就知道那边有几条。
  - 一个视图显示过以后就留在页面上（只是隐藏），切回来时滚动位置、折叠和多选都还在。
- **工具行右边跟着视图走**：
  - 线程视图：全部折叠、多选、`列表 | 看板`，和原来一样。
  - Issue 与 PR 视图：刷新全部。
- **Issue 与 PR 视图**：
  - 分组依次是 `Pull requests`、`Issues`，最后是“已结束”（已合并和已关闭的）。
  - “已结束”默认折叠，和线程列表里的“已解决”一样。折叠状态按项目记住。原来的“打开 | 已结束”二选一去掉了，工具行上只留一个切换。
  - **行的样子和线程列表一样，只是主角换了**：线程列表是一行线程，下面一行一个 PR；这里是一行 PR 或 issue（图标、`#N 标题`、进展），下面一行一个它所属的线程（状态标记、`#3 标题` 点开线程、状态词）。下面那几行用的是线程行下 PR 列表的同一套缩进和竖线。
  - 一个 PR 被几个线程记下，只有一行，下面列出这几个线程，开它的那个在前；行上显示的是最新读到的状态。
  - 行的第二排是进展：不写“打开”（图标已经表明了）；出问题的那几项（检查失败、有冲突、被阻塞、落后于 base）排在最后。图标和第一排（标题）对齐，不在两排之间居中。
  - 堆叠面板合进来以后：打开的堆叠排在一起，最上层在前，上面一行写“堆叠 · 3 个 PR → main”，每行写“堆叠 k/n”。
  - 协调者自己开的 issue 和 PR 也列出来。它们没有线程可打开，下面那一行写一个灰色的“协调者”。顶栏 band 上“Issue 与 PR”按钮的计数也包括它们。
  - 还没有 PR 的线程不出现在这个视图里。
- **记住什么**：
  - 视图按浏览器记住（`overview.by`），从没选过时是线程视图。
  - 以前记下的“Issue 与 PR” Tab，读成“线程” Tab 加 Issue 与 PR 视图；只读不写，用户下次选择时才写入新值。
  - 顶栏 band 的 `Issue 与 PR` 按钮打开的窗口，直接停在“线程” Tab 的 Issue 与 PR 视图上，什么都不记。
- **窄屏**：1024 的抽屉和 390 的手机上，三个 Tab 和工具行都放得下。

## 3. 没有采纳

- **把三个 Tab 合成一个“工作” Tab，卡片作为第一个折叠组**：“等你处理”要保持独立，一处答完；卡片多时还会把线程推到几屏之后。
- **卡片挂到它所关于的那一行下面**：要答完就得扫一遍整个列表；一张关于 PR 的卡同时属于线程和 PR，有两个家。
- **线程写成 PR 行里的 `#N` 小胶囊**：和线程列表的样子不一致；一个 PR 有几个线程时只能重复整行。
- **把 Issue 与 PR 做成 `列表 | 看板` 的第三个图标**：那个开关管布局，不管维度；PR 也没有看板。
- **在 Issue 与 PR 视图里保留“打开 | 已结束”**：工具行上会有两个并排的切换，分不清哪个是视图。
- **切换按钮放进搜索那一行，或搜索框挤进工具行**：右栏窄时搜索框只剩几个字宽，或工具行右边只剩几个图标；分两行最稳。

## 4. 截图（mock）

- 线程视图：[en](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3198/impl-threads-en-1440.png) / [zh](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3198/impl-threads-zh-1440.png)
- Issue 与 PR 视图：[en](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3198/impl-seglinks-en-1440.png) / [zh](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3198/impl-seglinks-zh-1440.png)
- 展开“已结束”：[en](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3198/impl-closed-en-1440.png) / [zh](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3198/impl-closed-zh-1440.png)
- 1024 抽屉：[en](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3198/impl-seglinks-en-1024.png) / [zh](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3198/impl-seglinks-zh-1024.png)
- 390 手机：[zh](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3198/impl-phone-seglinks-zh-390.png)
- New user：[en](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3198/impl-new-seglinks-en-1440.png) / [zh](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr3198/impl-new-seglinks-zh-1440.png)
