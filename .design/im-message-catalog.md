# IM 用户可见文案：单一文案目录

> Status: implemented (2026-12-04)

Remote（IM 应用层）发给用户的**系统文案**（命令回执、错误、审批/问题卡、绑定/解绑、
notify、hook 通知、Projects relay），全部收敛到 **`remote/msgcat`**。日志、审计字段、
模型 prompt 不属于用户可见文案，不在此列。

## 为什么放在 Remote 而不是 imbot

`imbot` 是通用 IM 传输库：它不知道 Projects、Claude Code、文件夹权限或产品里的
“Any folder and files”。把产品文案放进 `imbot` 会让每个外部使用者也背上我们的
产品词汇，并让 `imbot` 的公共 API 承担产品 i18n。

因此：

- 产品文案目录属于应用层 **`remote/msgcat`**；Projects 通过 `remote/msgcat` 使用它
  （Projects 本来就依赖 `remote`）。
- `imbot` 只保留它自己的**通用运行时默认文案**（如 Telegram 失效按钮提示、
  `HandlerContext.SendError` 前缀），保持英文、可被宿主覆盖或忽略，不进入产品 catalog。
  这是有意的例外，不是遗漏。

## 为什么

此前这些文案散落在 `remote/`、`imbot/`、`projects/internal/project/*.go` 的
`fmt.Sprintf`、`errors.New` 和字符串常量里：同一场景有多套措辞（如列目录失败、
Telegram-only 的 `/join`），旧流程的文案（群聊 whitelist、`/join` 在任何平台都提示）
与新权限模型不一致，且英文单语、无处统一翻译。

## 形态

- 一个 key 一条文案：`msgcat.Key<Area><Name>`（`keys.go`）。
- 三语同处：`catalog.go` 的 `map[Key]translation{en, zh, ru}`。
- 调用方只按 key 取文案：`msgcat.Text(key, args...)`（默认英文），
  `msgcat.TextIn(lang, key, args...)`。模板使用 `fmt` 动词（`%s`/`%d`/`%v`/`%q`）。
- 同一场景只保留一条模板；平台差异（如 Telegram 的 `/join` 提示）用不同 key
  明确表达，不用同一句硬套所有平台。

## 守卫

`remote/msgcat` 的测试就是 lint：

- `TestTranslationsComplete`：每个 key 三语非空，占位符序列一致。
- `TestCatalogCoversKeys`：常量与 catalog 一一对应。
- `TestKeysAreUsed`：生产代码（`remote/`、`projects/internal/project/`）未引用的
  key 直接失败 —— 死文案必须删。
- `TestNoScatteredUserCopy`：扫描 `SendText`/prompt/notification/button 字面量、
  `ActionButton`/`NewCommand` 标签，以及拼装提示的 `WriteString`/`Fprintf`；
  用户可见位置出现字面量或 `fmt.Sprintf` 即失败。符号型 glue（`"📁 .."`、`" · "`）
  不含字母，允许保留。

新增或修改文案时：在 `keys.go` 加 key、在 `catalog.go` 写三语，再在调用点用
`msgcat.Text`。不要绕过 `msgcat` 直接拼用户可见字符串。

## 当前默认语言

IM 侧尚无按会话选择的语言，`Text` 默认英文；`TextIn` 已就绪，等宿主提供语言偏好
（例如 Project/用户设置）时接入即可。三语始终同步维护，避免后期补翻时漂移。
