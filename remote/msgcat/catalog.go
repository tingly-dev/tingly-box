package msgcat

// catalog is the single source of every user-visible IM message, in English,
// Chinese and Russian. Add a key to keys.go and its three texts here; the
// package's tests fail if a language is missing, a placeholder differs, or a
// key is never used.
var catalog = map[Key]translation{
	// Access and pairing.
	KeyAccessPairingRequired: {
		en: "🔒 This bot requires pairing.\nAsk the operator for the current pairing code, then send:\n`/pair <code>`",
		zh: "🔒 此机器人需要配对。\n向管理员索取当前配对码，然后发送：\n`/pair <code>`",
		ru: "🔒 Этот бот требует сопряжения.\nЗапросите у оператора текущий код и отправьте:\n`/pair <code>`",
	},
	KeyAccessGroupNotEnabledJoin: {
		en: "This group is not enabled. Ask the bot owner to enable it in Tingly Box (Remote > Who can control this bot), or DM the bot `%s %s`.",
		zh: "此群组尚未启用。请机器人所有者在 Tingly Box（远程 > 谁可以控制此机器人）中启用，或私聊机器人发送 `%s %s`。",
		ru: "Эта группа не включена. Попросите владельца бота включить её в Tingly Box (Remote > Who can control this bot) или отправьте боту в личном сообщении `%s %s`.",
	},
	KeyAccessGroupNotEnabledWeb: {
		en: "This group is not enabled. Ask the bot owner to enable it in Tingly Box (Remote > Who can control this bot).",
		zh: "此群组尚未启用。请机器人所有者在 Tingly Box（远程 > 谁可以控制此机器人）中启用。",
		ru: "Эта группа не включена. Попросите владельца бота включить её в Tingly Box (Remote > Who can control this bot).",
	},
	KeyAccessGroupOperatorUnpaired: {
		en: "🔒 This group's operator has not paired with the bot. Ask them to send /pair <code> in a DM first.",
		zh: "🔒 此群组的管理员尚未与机器人配对。请其先在私聊中发送 /pair <code>。",
		ru: "🔒 Оператор этой группы не сопряжён с ботом. Попросите его сначала отправить /pair <code> в личном сообщении.",
	},
	KeyAccessPairLocked: {
		en: "Too many failed attempts. Try again in a few minutes.",
		zh: "失败次数过多。请几分钟后再试。",
		ru: "Слишком много неудачных попыток. Повторите через несколько минут.",
	},
	KeyAccessPairExpired: {
		en: "Pairing code expired. Ask the operator for a fresh one.",
		zh: "配对码已过期。请向管理员索取新的配对码。",
		ru: "Срок действия кода сопряжения истёк. Запросите у оператора новый.",
	},
	KeyAccessPairMissing: {
		en: "No pairing code is currently active. Ask the operator to issue one.",
		zh: "当前没有有效的配对码。请管理员生成一个。",
		ru: "Сейчас нет активного кода сопряжения. Попросите оператора создать его.",
	},
	KeyAccessPairMismatch: {
		en: "Incorrect pairing code.",
		zh: "配对码不正确。",
		ru: "Неверный код сопряжения.",
	},
	KeyAccessPairFailed: {
		en: "Pairing failed. Ask the operator to try again.",
		zh: "配对失败。请管理员重试。",
		ru: "Сопряжение не удалось. Попросите оператора повторить.",
	},
	KeyAccessPairDisabled: {
		en: "Pairing is not enabled on this bot.",
		zh: "此机器人未启用配对。",
		ru: "На этом боте сопряжение не включено.",
	},
	KeyAccessPaired: {
		en: "✅ Paired. You can now send commands to this bot.",
		zh: "✅ 配对成功。现在可以向此机器人发送命令了。",
		ru: "✅ Сопряжение выполнено. Теперь можно отправлять команды этому боту.",
	},
	KeyAccessPairUsage: {
		en: "Usage: /pair <code>",
		zh: "用法：/pair <code>",
		ru: "Использование: /pair <code>",
	},
	KeyAccessPairOnlyDirect: {
		en: "/pair only works in a direct message.",
		zh: "/pair 仅可在私聊中使用。",
		ru: "/pair работает только в личном сообщении.",
	},
	KeyAccessDeniedPrivileged: {
		en: "⚠️ This needs the “Any folder and files” permission, which this chat does not have. Ask the bot owner to turn it on for this chat in Tingly Box (Remote > Who can control this bot).",
		zh: "⚠️ 此操作需要“任意文件夹和文件”权限，但当前会话没有该权限。请机器人所有者在 Tingly Box（远程 > 谁可以控制此机器人）中为此会话开启。",
		ru: "⚠️ Для этого нужно разрешение «Любые папки и файлы», которого у этого чата нет. Попросите владельца бота включить его для этого чата в Tingly Box (Remote > Who can control this bot).",
	},
	KeyAccessDeniedApprove: {
		en: "⚠️ You are not authorized to answer this request. Ask the bot owner to grant the approve permission for this chat.",
		zh: "⚠️ 你无权回答此请求。请机器人所有者为当前会话授予“批准”权限。",
		ru: "⚠️ У вас нет прав отвечать на этот запрос. Попросите владельца бота выдать разрешение «Approve» для этого чата.",
	},
	KeyAccessDeniedStart: {
		en: "⚠️ You are not authorized to send messages to this bot here. Ask the bot owner to grant you access in Tingly Box (Remote > Who can control this bot).",
		zh: "⚠️ 你无权在此向该机器人发送消息。请机器人所有者在 Tingly Box（远程 > 谁可以控制此机器人）中授予你访问权限。",
		ru: "⚠️ У вас нет прав отправлять сообщения этому боту здесь. Попросите владельца бота выдать вам доступ в Tingly Box (Remote > Who can control this bot).",
	},
	KeyAccessDeniedApproveGroupActor: {
		en: "⚠️ Your account does not have the approve permission in this group. Ask the bot owner to grant it in Tingly Box (Remote > Who can control this bot).",
		zh: "⚠️ 你的账号在这个群没有“批准”权限。请机器人所有者在 Tingly Box（远程 > 谁可以控制此机器人）中授予。",
		ru: "⚠️ У вашей учётной записи нет разрешения «Approve» в этой группе. Попросите владельца бота выдать его в Tingly Box (Remote > Who can control this bot).",
	},
	KeyAccessGroupUnknownActor: {
		en: "I don't know you in this group yet, so I can't act on that. Send these IDs to the bot owner so they can add you in Tingly Box (Remote > Who can control this bot), then try again.",
		zh: "本群还没有登记你的身份，所以我不能执行。请把这些 ID 发给机器人所有者，在 Tingly Box（远程 > 谁可以控制此机器人）中添加你，然后再试。",
		ru: "Я пока не знаю вас в этой группе, поэтому не могу выполнить запрос. Передайте эти ID владельцу бота, чтобы он добавил вас в Tingly Box (Remote > Who can control this bot), и повторите.",
	},
	KeyAccessGroupBindUsage: {
		en: "Send the invite code like this: /bind ABC12-345",
		zh: "请这样发送邀请码：/bind ABC12-345",
		ru: "Отправьте код приглашения так: /bind ABC12-345",
	},
	KeyAccessGroupBindSuccess: {
		en: "✅ You're now an authorized member of this group. You can ask this bot here.",
		zh: "✅ 你已被添加为本群的授权成员，现在可以在这里使用该机器人。",
		ru: "✅ Теперь вы авторизованный участник этой группы и можете обращаться к боту.",
	},
	KeyAccessGroupBindInvalid: {
		en: "❌ That invite code is invalid or has expired.",
		zh: "❌ 邀请码无效或已过期。",
		ru: "❌ Код приглашения недействителен или истёк.",
	},
	KeyAccessGroupBindLocked: {
		en: "⏳ Too many failed attempts. Try again later.",
		zh: "⏳ 尝试失败次数过多，请稍后再试。",
		ru: "⏳ Слишком много неудачных попыток. Повторите позже.",
	},
	KeyAccessGroupBindFailed: {
		en: "⚠️ The invite code was accepted, but adding you failed. Ask the bot owner to add you in Tingly Box (Remote > Who can control this bot).",
		zh: "⚠️ 邀请码已通过，但添加你时出错。请机器人所有者在 Tingly Box（远程 > 谁可以控制此机器人）中手动添加你。",
		ru: "⚠️ Код принят, но добавить вас не удалось. Попросите владельца бота добавить вас в Tingly Box (Remote > Who can control this bot).",
	},

	// Message shape and dispatch.
	KeyChatUnsupportedContent: {
		en: "Only text and media messages are supported.",
		zh: "仅支持文本和媒体消息。",
		ru: "Поддерживаются только текстовые и медиасообщения.",
	},
	KeyChatUnknownCommand: {
		en: "Unknown command /%s. /help lists what works here.",
		zh: "未知命令 /%s。/help 会列出可用命令。",
		ru: "Неизвестная команда /%s. /help покажет доступные команды.",
	},
	KeyChatUnsupportedUpstream: {
		en: "Unsupported message from upstream %s %s.",
		zh: "上游发来了不支持的消息 %s %s。",
		ru: "Неподдерживаемое сообщение от вышестоящего источника %s %s.",
	},
	KeyChatJustSendMessage: {
		en: "This chat talks to Claude Code; just send your message.",
		zh: "此会话会与 Claude Code 对话；直接发送消息即可。",
		ru: "Этот чат общается с Claude Code: просто отправьте сообщение.",
	},
	KeyChatProjectsOff: {
		en: "Chatting with Claude Code from here is off. Turn on Projects in Tingly Box to use it.",
		zh: "在此处与 Claude Code 对话已关闭。请在 Tingly Box 中开启 Projects 后使用。",
		ru: "Общение с Claude Code отсюда отключено. Включите Projects в Tingly Box, чтобы использовать его.",
	},
	KeyChatNoFolder: {
		en: "This chat has no folder to work in yet. /cd <path> picks one.",
		zh: "此会话还没有工作文件夹。/cd <path> 选择一个。",
		ru: "У этого чата пока нет рабочей папки. /cd <path> выберет её.",
	},
	KeyChatGroupNoFolder: {
		en: "This group has no folder yet. An operator with privileged access can bind one with /cd or in the Tingly Box web app.",
		zh: "此群组还没有工作文件夹。拥有特权访问权限的操作者可以用 /cd 或在 Tingly Box 网页端绑定一个。",
		ru: "У этой группы пока нет папки. Оператор с привилегированным доступом может привязать её через /cd или в веб-приложении Tingly Box.",
	},
	KeyChatTooManyMessages: {
		en: "⚠️ Too many messages at once. Wait a moment, then send the next one.",
		zh: "⚠️ 消息太频繁。请稍等片刻再发送。",
		ru: "⚠️ Слишком много сообщений сразу. Подождите немного и отправьте следующее.",
	},
	KeyChatGroupFolderNeedsPrivileged: {
		en: "Only an operator with privileged access can change this group's folder.",
		zh: "只有拥有特权访问权限的操作者才能更改此群组的工作文件夹。",
		ru: "Изменить папку этой группы может только оператор с привилегированным доступом.",
	},
	KeyChatNoFile: {
		en: "This message has no file in it.",
		zh: "此消息中没有文件。",
		ru: "В этом сообщении нет файла.",
	},
	KeyChatFileTypeUnsupported: {
		en: "File type not supported: %s",
		zh: "不支持的文件类型：%s",
		ru: "Тип файла не поддерживается: %s",
	},
	KeyChatSaveFilesFailed: {
		en: "Could not save the files: %v",
		zh: "无法保存文件：%v",
		ru: "Не удалось сохранить файлы: %v",
	},
	KeyChatDownloadFailed: {
		en: "Failed to download file: %v",
		zh: "下载文件失败：%v",
		ru: "Не удалось скачать файл: %v",
	},
	// KeyChatFileNotAttached goes with the message to the session, in place of
	// a file the chat sent that could not be taken: the agent (and the web
	// thread) see that a file is missing instead of it silently vanishing.
	KeyChatFileNotAttached: {
		en: "[Attachment %q was not received: %v]",
		zh: "[附件 %q 未能接收：%v]",
		ru: "[Вложение %q не получено: %v]",
	},
	KeyChatTooManyFiles: {
		en: "at most %d files go with one message",
		zh: "一条消息最多附带 %d 个文件",
		ru: "к одному сообщению можно приложить не более %d файлов",
	},
	KeyChatDeliverFailed: {
		en: "Could not send this to the project: %v",
		zh: "无法发送到项目：%v",
		ru: "Не удалось отправить это в проект: %v",
	},
	KeyChatProjectSelectionUnavailable: {
		en: "Project selection is not available.",
		zh: "项目选择不可用。",
		ru: "Выбор проекта недоступен.",
	},
	KeyChatListProjectsFailed: {
		en: "Could not list projects: %v",
		zh: "无法列出项目：%v",
		ru: "Не удалось получить список проектов: %v",
	},
	KeyChatNoProjects: {
		en: "No projects are available.",
		zh: "没有可用的项目。",
		ru: "Нет доступных проектов.",
	},
	KeyChatProjectUsage: {
		en: "Use /project to list projects, then /project <number or name> to switch.",
		zh: "使用 /project 列出项目，然后用 /project <编号或名称> 切换。",
		ru: "Используйте /project, чтобы увидеть проекты, затем /project <номер или имя>, чтобы переключиться.",
	},
	KeyChatProjectNoMatch: {
		en: "No project matches %q.\n\n%s",
		zh: "没有匹配 %q 的项目。\n\n%s",
		ru: "Нет проекта, соответствующего %q.\n\n%s",
	},
	KeyChatProjectAmbiguous: {
		en: "More than one project matches %q:\n%s\n/project <number> picks one.",
		zh: "有多个项目匹配 %q：\n%s\n/project <编号> 选择一个。",
		ru: "Несколько проектов соответствуют %q:\n%s\n/project <номер> выберет один.",
	},
	KeyChatProjectCurrent: {
		en: "Current project: %s", zh: "当前项目：%s", ru: "Текущий проект: %s",
	},
	KeyChatProjectChoose: {
		en: "Select a project", zh: "选择项目", ru: "Выберите проект",
	},
	KeyChatProjectStale: {
		en: "This project list is out of date. Open Switch project again.", zh: "项目列表已失效，请重新打开「切换项目」。", ru: "Список проектов устарел. Откройте выбор проекта снова.",
	},
	KeyChatProjectListHeader: {
		en: "Projects:\n",
		zh: "项目：\n",
		ru: "Проекты:\n",
	},
	KeyChatProjectListEntry: {
		en: "  %d. %s%s\n",
		zh: "  %d. %s%s\n",
		ru: "  %d. %s%s\n",
	},
	KeyChatProjectListHint: {
		en: "\n\n/project <number or name> switches to its coordinator.",
		zh: "\n\n/project <编号或名称> 切换到其协调者。",
		ru: "\n\n/project <номер или имя> переключится на его координатора.",
	},
	KeyChatSwitchedProject: {
		en: "This chat now talks to the coordinator of %s.",
		zh: "此会话现在与 %s 的协调者对话。",
		ru: "Теперь этот чат общается с координатором %s.",
	},
	KeyChatSwitchProjectFailed: {
		en: "Could not switch project: %v",
		zh: "无法切换项目：%v",
		ru: "Не удалось переключить проект: %v",
	},
	KeyChatGroupUnbindNeedsPrivileged: {
		en: "Only a member with the “Any folder and files” permission can unbind this group.",
		zh: "只有拥有“任意文件夹和文件”权限的成员才能解除此群组的绑定。",
		ru: "Отвязать эту группу может только участник с разрешением «Любые папки и файлы».",
	},
	KeyChatUnbindFailed: {
		en: "Could not unbind this chat: %v",
		zh: "无法解除此会话的绑定：%v",
		ru: "Не удалось отвязать этот чат: %v",
	},
	KeyChatNotBound: {
		en: "This chat is not bound to anything.",
		zh: "此会话没有绑定任何项目。",
		ru: "Этот чат ни к чему не привязан.",
	},
	KeyChatUnbound: {
		en: "Unbound. Send /cd <folder> or rebind it in the Web app to talk to a project again.",
		zh: "已解除绑定。发送 /cd <folder> 或在 Web 应用中重新绑定，即可再次与项目对话。",
		ru: "Отвязано. Отправьте /cd <folder> или привяжите заново в веб-приложении, чтобы снова общаться с проектом.",
	},
	KeyChatAnswerFailed: {
		en: "Could not answer: %v",
		zh: "无法回答：%v",
		ru: "Не удалось ответить: %v",
	},
	KeyChatCommandFailed: {
		en: "Could not do that: %v",
		zh: "无法完成该操作：%v",
		ru: "Не удалось выполнить: %v",
	},

	// /cd, /dir and the directory browser.
	KeyFoldersUsageCd: {
		en: "Usage: /cd <path|number>",
		zh: "用法：/cd <路径|编号>",
		ru: "Использование: /cd <путь|номер>",
	},
	KeyFoldersUseDirFirst: {
		en: "Use /dir to list folders first.",
		zh: "请先用 /dir 列出文件夹。",
		ru: "Сначала используйте /dir, чтобы увидеть папки.",
	},
	KeyFoldersNoSuchFolder: {
		en: "No folder %d (there are %d). /dir lists them.",
		zh: "没有编号为 %d 的文件夹（共 %d 个）。/dir 会列出它们。",
		ru: "Нет папки %d (всего %d). /dir покажет их.",
	},
	KeyFoldersListFailed: {
		en: "Could not list folders: %v",
		zh: "无法列出文件夹：%v",
		ru: "Не удалось получить список папок: %v",
	},
	KeyFoldersStale: {
		en: "That folder is no longer available. Use /dir to refresh the list.",
		zh: "该文件夹已不可用。使用 /dir 刷新列表。",
		ru: "Эта папка больше недоступна. Используйте /dir, чтобы обновить список.",
	},
	KeyFoldersInvalidPath: {
		en: "Invalid path: %v",
		zh: "路径无效：%v",
		ru: "Неверный путь: %v",
	},
	KeyFoldersValidationFailed: {
		en: "Path validation failed: %v",
		zh: "路径校验失败：%v",
		ru: "Проверка пути не пройдена: %v",
	},
	KeyFoldersCannotAccess: {
		en: "Cannot access path: %v",
		zh: "无法访问路径：%v",
		ru: "Нет доступа к пути: %v",
	},
	KeyFoldersNotDirectory: {
		en: "The path is not a directory. Please provide a directory path.",
		zh: "该路径不是文件夹。请提供文件夹路径。",
		ru: "Этот путь не является папкой. Укажите путь к папке.",
	},
	KeyFoldersMoved: {
		en: "📁 %s\nYour next message starts a new session here.",
		zh: "📁 %s\n你的下一条消息将在这里开始新会话。",
		ru: "📁 %s\nВаше следующее сообщение начнёт здесь новую сессию.",
	},
	KeyFoldersMoveFailed: {
		en: "Could not move this chat to %s: %v",
		zh: "无法将此会话移动到 %s：%v",
		ru: "Не удалось переместить этот чат в %s: %v",
	},
	KeyFoldersStartBrowserFailed: {
		en: "Failed to start directory browser: %v",
		zh: "启动文件夹浏览器失败：%v",
		ru: "Не удалось запустить обозреватель папок: %v",
	},
	KeyFoldersSendBrowserFailed: {
		en: "Failed to send directory browser: %v",
		zh: "发送文件夹浏览器失败：%v",
		ru: "Не удалось отправить обозреватель папок: %v",
	},
	KeyFoldersStartBindFailed: {
		en: "Failed to start bind flow: %v",
		zh: "启动绑定流程失败：%v",
		ru: "Не удалось запустить привязку: %v",
	},
	KeyFoldersCreateFailed: {
		en: "Failed to create directory: %v",
		zh: "创建文件夹失败：%v",
		ru: "Не удалось создать папку: %v",
	},
	KeyFoldersBindCancelled: {
		en: "Bind cancelled.",
		zh: "已取消绑定。",
		ru: "Привязка отменена.",
	},
	KeyFoldersBound: {
		en: "✅ Bound to: `%s`",
		zh: "✅ 已绑定到：`%s`",
		ru: "✅ Привязано к: `%s`",
	},
	KeyFoldersCreatedAndBound: {
		en: "✅ Created and bound: `%s`",
		zh: "✅ 已创建并绑定：`%s`",
		ru: "✅ Создано и привязано: `%s`",
	},
	KeyFoldersCustomPrompt: {
		en: "✏️ *Please type the path you want to /cd:*\n\nExamples:\n• my-project (relative to current)\n• ~/workspace/new-project\n• /home/user/my-project\n\nThe directory will be created if it doesn't exist.\n\nType your path or click Cancel below.",
		zh: "✏️ *请输入你要 /cd 的路径：*\n\n示例：\n• my-project（相对于当前目录）\n• ~/workspace/new-project\n• /home/user/my-project\n\n如果文件夹不存在，将自动创建。\n\n输入路径，或点击下方“取消”。",
		ru: "✏️ *Введите путь для /cd:*\n\nПримеры:\n• my-project (относительно текущей)\n• ~/workspace/new-project\n• /home/user/my-project\n\nПапка будет создана, если её нет.\n\nВведите путь или нажмите «Отмена».",
	},
	KeyFoldersListCurrent: {
		en: "Current folder:\n📁 %s\n\n",
		zh: "当前文件夹：\n📁 %s\n\n",
		ru: "Текущая папка:\n📁 %s\n\n",
	},
	KeyFoldersListNotPicked: {
		en: "This chat has not picked a folder.\n\n",
		zh: "此会话尚未选择文件夹。\n\n",
		ru: "Этот чат ещё не выбрал папку.\n\n",
	},
	KeyFoldersListHeader: {
		en: "Registered folders:\n",
		zh: "已注册的文件夹：\n",
		ru: "Зарегистрированные папки:\n",
	},
	KeyFoldersListEntry: {
		en: "  %d. %s%s\n",
		zh: "  %d. %s%s\n",
		ru: "  %d. %s%s\n",
	},
	KeyFoldersButtonEntry: {
		en: "%d. 📁 %s%s",
		zh: "%d. 📁 %s%s",
		ru: "%d. 📁 %s%s",
	},
	KeyFoldersListSwitchHint: {
		en: "\n/dir <number> or /cd <path> switches.",
		zh: "\n/dir <编号> 或 /cd <路径> 可切换。",
		ru: "\n/dir <номер> или /cd <путь> переключает.",
	},
	KeyFoldersListPickHint: {
		en: "/cd <path> picks one.",
		zh: "/cd <路径> 选择一个。",
		ru: "/cd <путь> выберет её.",
	},
	KeyFoldersButtonAnother: {
		en: "📁 Another folder",
		zh: "📁 其他文件夹",
		ru: "📁 Другая папка",
	},
	KeyFoldersCreateConfirm: {
		en: "📁 *The path doesn't exist. Create it?*\n\n`%s`",
		zh: "📁 *该路径不存在。要创建吗？*\n\n`%s`",
		ru: "📁 *Путь не существует. Создать его?*\n\n`%s`",
	},
	KeyFoldersBrowserTitle: {
		en: "📁 *Current:*\n`%s`\n\n📂 *Select a directory:*%s",
		zh: "📁 *当前：*\n`%s`\n\n📂 *选择文件夹：*%s",
		ru: "📁 *Текущая:*\n`%s`\n\n📂 *Выберите папку:*%s",
	},
	KeyFoldersBrowserPage: {
		en: " (Page %d/%d)",
		zh: "（第 %d/%d 页）",
		ru: " (Страница %d/%d)",
	},
	KeyFoldersButtonCancel: {
		en: "❌ Cancel",
		zh: "❌ 取消",
		ru: "❌ Отмена",
	},
	KeyFoldersButtonUp: {
		en: "📁 ..",
		zh: "📁 ..",
		ru: "📁 ..",
	},
	KeyFoldersButtonPrev: {
		en: "◀ Prev",
		zh: "◀ 上一页",
		ru: "◀ Назад",
	},
	KeyFoldersButtonNext: {
		en: "Next ▶",
		zh: "下一页 ▶",
		ru: "Вперёд ▶",
	},
	KeyFoldersButtonSelect: {
		en: "✓ Select This",
		zh: "✓ 选择此项",
		ru: "✓ Выбрать",
	},
	KeyFoldersButtonCustom: {
		en: "✏️ Custom",
		zh: "✏️ 自定义",
		ru: "✏️ Вручную",
	},
	KeyFoldersButtonCreate: {
		en: "✅ Create",
		zh: "✅ 创建",
		ru: "✅ Создать",
	},
	KeyFoldersButtonCd: {
		en: "📁 CD",
		zh: "📁 CD",
		ru: "📁 CD",
	},
	KeyFoldersButtonProject: {
		en: "🔧 Project",
		zh: "🔧 项目",
		ru: "🔧 Проект",
	},
	KeyFoldersButtonClear: {
		en: "🗑 Clear",
		zh: "🗑 清除",
		ru: "🗑 Очистить",
	},

	// /join and group registration.
	KeyJoinOnlyDirect: {
		en: "/join can only be used in general chat.",
		zh: "/join 仅可在私聊中使用。",
		ru: "/join можно использовать только в личном чате.",
	},
	KeyJoinTelegramOnly: {
		en: "Join command is only supported for Telegram bot.",
		zh: "Join 命令仅支持 Telegram 机器人。",
		ru: "Команда Join поддерживается только для бота Telegram.",
	},
	KeyJoinUsage: {
		en: "Usage: /join <group_id|@username|invite_link>",
		zh: "用法：/join <群组 ID|@用户名|邀请链接>",
		ru: "Использование: /join <group_id|@username|invite_link>",
	},
	KeyJoinResolveFailed: {
		en: "Failed to resolve chat ID: %v\n\nNote: Bot must already be a member of the group to enable it.",
		zh: "解析会话 ID 失败：%v\n\n注意：机器人必须已加入该群组，才能将其启用。",
		ru: "Не удалось определить ID чата: %v\n\nПримечание: бот уже должен быть участником группы, чтобы включить её.",
	},
	KeyJoinAlready: {
		en: "Group %s is already enabled.",
		zh: "群组 %s 已启用。",
		ru: "Группа %s уже включена.",
	},
	KeyJoinAddFailed: {
		en: "Failed to enable this group: %v",
		zh: "启用此群组失败：%v",
		ru: "Не удалось включить эту группу: %v",
	},
	KeyJoinAdded: {
		en: "Enabled this group.\nGroup ID: %s",
		zh: "已启用此群组。\n群组 ID：%s",
		ru: "Группа включена.\nID группы: %s",
	},
	KeyJoinCommandHelp: {
		en: "Enable this group for the bot (Telegram only)",
		zh: "为机器人启用此群组（仅 Telegram）",
		ru: "Включить эту группу для бота (только Telegram)",
	},

	// /help and command descriptions.
	KeyHelpHeader: {
		en: "Send a message to talk to Claude Code.",
		zh: "发送消息即可与 Claude Code 对话。",
		ru: "Отправьте сообщение, чтобы общаться с Claude Code.",
	},
	KeyHelpShortcut: {
		en: "/h: Shortcut for /help",
		zh: "/h：/help 的快捷方式",
		ru: "/h: сокращение для /help",
	},
	KeyHelpThreadSyntax: {
		en: "#N <message>: say one thing to session #N",
		zh: "#N <消息>：向会话 #N 说一句话",
		ru: "#N <сообщение>: сказать одну вещь сессии #N",
	},
	KeyHelpYourID: {
		en: "Your ID: %s",
		zh: "你的 ID：%s",
		ru: "Ваш ID: %s",
	},
	KeyHelpChatID: {
		en: "Chat ID: %s",
		zh: "会话 ID：%s",
		ru: "ID чата: %s",
	},
	KeyCmdHelpHelp: {
		en: "Show what this chat can do",
		zh: "显示此会话可执行的操作",
		ru: "Показать, что умеет этот чат",
	},
	KeyCmdCdUsage: {
		en: "/cd <path>",
		zh: "/cd <路径>",
		ru: "/cd <путь>",
	},
	KeyCmdCdHelp: {
		en: "Work in another folder",
		zh: "在另一个文件夹中工作",
		ru: "Работать в другой папке",
	},
	KeyCmdDirUsage: {
		en: "/dir [N|path]",
		zh: "/dir [编号|路径]",
		ru: "/dir [N|путь]",
	},
	KeyCmdDirPickerUsage: {
		en: "/dir [N]",
		zh: "/dir [编号]",
		ru: "/dir [N]",
	},
	KeyCmdDirHelp: {
		en: "List registered folders, or switch to one",
		zh: "列出已注册的文件夹，或切换到其中一个",
		ru: "Показать зарегистрированные папки или переключиться на одну",
	},
	KeyCmdProjectUsage: {
		en: "/project [N|name]",
		zh: "/project [编号|名称]",
		ru: "/project [N|имя]",
	},
	KeyCmdProjectHelp: {
		en: "List projects, or switch to a project's coordinator",
		zh: "列出项目，或切换到项目的协调者",
		ru: "Показать проекты или переключиться на координатора проекта",
	},
	KeyCmdMuteUsage: {
		en: "/mute",
		zh: "/mute",
		ru: "/mute",
	},
	KeyCmdMuteHelp: {
		en: "Unbind this chat and stop it receiving replies",
		zh: "解除此会话的绑定并停止接收回复",
		ru: "Отвязать этот чат и прекратить получение ответов",
	},
	KeyCmdSessionUsage: {
		en: "/session [N|title]",
		zh: "/session [编号|标题]",
		ru: "/session [N|заголовок]",
	},
	KeyCmdSessionHelp: {
		en: "List the sessions here, or switch to #N",
		zh: "列出此处的会话，或切换到 #N",
		ru: "Показать сессии или переключиться на #N",
	},
	KeyCmdNewUsage: {
		en: "/new [message]",
		zh: "/new [消息]",
		ru: "/new [сообщение]",
	},
	KeyCmdNewHelp: {
		en: "Start a new session",
		zh: "开始新会话",
		ru: "Начать новую сессию",
	},
	KeyCmdStopUsage: {
		en: "/stop [#N]",
		zh: "/stop [#N]",
		ru: "/stop [#N]",
	},
	KeyCmdStopHelp: {
		en: "Stop the running session",
		zh: "停止正在运行的会话",
		ru: "Остановить текущую сессию",
	},
	KeyCmdClearUsage: {
		en: "/clear",
		zh: "/clear",
		ru: "/clear",
	},
	KeyCmdClearHelp: {
		en: "Stop, and start a new session with the next message",
		zh: "停止，并在下一条消息时开始新会话",
		ru: "Остановить и начать новую сессию со следующим сообщением",
	},
	KeyCmdStatusUsage: {
		en: "/status",
		zh: "/status",
		ru: "/status",
	},
	KeyCmdStatusHelp: {
		en: "Where this chat is and how its session runs",
		zh: "查看此会话的位置及会话运行方式",
		ru: "Где находится этот чат и как работает его сессия",
	},
	KeyCmdVerboseUsage: {
		en: "/verbose on|off",
		zh: "/verbose on|off",
		ru: "/verbose on|off",
	},
	KeyCmdVerboseHelp: {
		en: "Also see each step, not only the reply",
		zh: "同时查看每一步，而不仅是回复",
		ru: "Показывать каждый шаг, а не только ответ",
	},
	KeyCmdYoloUsage: {
		en: "/yolo",
		zh: "/yolo",
		ru: "/yolo",
	},
	KeyCmdYoloHelp: {
		en: "Use every tool without asking, or back",
		zh: "不经询问使用所有工具，或切回",
		ru: "Использовать все инструменты без вопросов или вернуть как было",
	},
	KeyCmdCompactUsage: {
		en: "/compact [instructions]",
		zh: "/compact [说明]",
		ru: "/compact [инструкции]",
	},
	KeyCmdCompactHelp: {
		en: "Shrink the conversation to free up context",
		zh: "压缩对话以释放上下文",
		ru: "Сжать диалог, чтобы освободить контекст",
	},
	KeyCmdBtwUsage: {
		en: "/btw <question>",
		zh: "/btw <问题>",
		ru: "/btw <вопрос>",
	},
	KeyCmdBtwHelp: {
		en: "Ask beside the session without adding to it",
		zh: "在会话旁提问，不加入会话",
		ru: "Спросить вне сессии, не добавляя в неё",
	},
	KeyCmdPairHelp: {
		en: "Pair this chat with the bot using the operator's pairing code",
		zh: "使用管理员的配对码将此会话与机器人配对",
		ru: "Сопрязить этот чат с ботом по коду оператора",
	},

	// Approval and question prompts.
	KeyPromptExpired: {
		en: "⚠️ This permission request has expired or already been answered.",
		zh: "⚠️ 此权限请求已过期或已被回答。",
		ru: "⚠️ Этот запрос разрешения истёк или уже был отвечен.",
	},
	KeyPromptSelectionFailed: {
		en: "⚠️ Failed to process selection.",
		zh: "⚠️ 处理选择失败。",
		ru: "⚠️ Не удалось обработать выбор.",
	},
	KeyPromptOptionFailed: {
		en: "Failed to process option selection: %v",
		zh: "处理选项选择失败：%v",
		ru: "Не удалось обработать выбор варианта: %v",
	},
	KeyPromptOptionProgress: {
		en: "✅ Q: %s → %s",
		zh: "✅ 问题：%s → %s",
		ru: "✅ Вопрос: %s → %s",
	},
	KeyPromptPermissionFailed: {
		en: "Failed to process permission response: %v",
		zh: "处理权限回复失败：%v",
		ru: "Не удалось обработать ответ о разрешении: %v",
	},
	KeyPromptToolHeader: {
		en: "🔐 *Tool Permission Request*\n",
		zh: "🔐 *工具权限请求*\n",
		ru: "🔐 *Запрос разрешения инструмента*\n",
	},
	KeyPromptToolLine: {
		en: "\nTool: `%s`\n",
		zh: "\n工具：`%s`\n",
		ru: "\nИнструмент: `%s`\n",
	},
	KeyPromptArgsHeader: {
		en: "Args: \n",
		zh: "参数：\n",
		ru: "Аргументы: \n",
	},
	KeyPromptArgLine: {
		en: "%s: `%s`\n",
		zh: "%s：`%s`\n",
		ru: "%s: `%s`\n",
	},
	KeyPromptArgBlock: {
		en: "%s:\n%s\n",
		zh: "%s：\n%s\n",
		ru: "%s:\n%s\n",
	},
	KeyPromptReasonLine: {
		en: "\nReason: %s\n",
		zh: "\n原因：%s\n",
		ru: "\nПричина: %s\n",
	},
	KeyPromptDefaultFallback: {
		en: "🔐 *Tool Permission Request*\n\nTool: `%s`",
		zh: "🔐 *工具权限请求*\n\n工具：`%s`",
		ru: "🔐 *Запрос разрешения инструмента*\n\nИнструмент: `%s`",
	},
	KeyPromptQuestionHeader: {
		en: "❓ *Question*\n",
		zh: "❓ *问题*\n",
		ru: "❓ *Вопрос*\n",
	},
	KeyPromptReplyNumberHint: {
		en: "_Reply with the option number._\n",
		zh: "_请回复选项编号。_\n",
		ru: "_Ответьте номером варианта._\n",
	},
	KeyPromptNoQuestions: {
		en: "_No questions provided_\n",
		zh: "_未提供问题_\n",
		ru: "_Вопросы не указаны_\n",
	},
	KeyPromptQuestionHeaderLine: {
		en: "*%s*\n",
		zh: "*%s*\n",
		ru: "*%s*\n",
	},
	KeyPromptQuestionLine: {
		en: "%d. %s\n\n",
		zh: "%d. %s\n\n",
		ru: "%d. %s\n\n",
	},
	KeyPromptOptionsHeader: {
		en: "Options:\n",
		zh: "选项：\n",
		ru: "Варианты:\n",
	},
	KeyPromptOptionWithDesc: {
		en: "  *Option %d*: %s - %s\n",
		zh: "  *选项 %d*：%s - %s\n",
		ru: "  *Вариант %d*: %s - %s\n",
	},
	KeyPromptOption: {
		en: "  *Option %d*: %s\n",
		zh: "  *选项 %d*：%s\n",
		ru: "  *Вариант %d*: %s\n",
	},
	KeyPromptSeparator: {
		en: "━━━━━━━━━━━━━━━━━━━━\n",
		zh: "━━━━━━━━━━━━━━━━━━━━\n",
		ru: "━━━━━━━━━━━━━━━━━━━━\n",
	},
	KeyPromptClickButton: {
		en: "*Click a button below to select*",
		zh: "*点击下方按钮进行选择*",
		ru: "*Нажмите кнопку ниже, чтобы выбрать*",
	},
	KeyPromptReplyOrder: {
		en: "_Reply with answers in order, e.g. `1 2 1` for Q1=opt1, Q2=opt2, Q3=opt1_",
		zh: "_请按顺序回复答案，例如 `1 2 1` 表示 Q1=选项1、Q2=选项2、Q3=选项1_",
		ru: "_Ответьте по порядку, например `1 2 1` для Q1=вариант1, Q2=вариант2, Q3=вариант1_",
	},
	KeyPromptReplyNumber: {
		en: "_Just type the number to reply_",
		zh: "_直接输入编号回复即可_",
		ru: "_Просто введите номер для ответа_",
	},
	KeyPromptCancelButton: {
		en: "❌ Cancel",
		zh: "❌ 取消",
		ru: "❌ Отмена",
	},
	KeyPromptResultApproved: {
		en: "\n\n✅ *Approved*",
		zh: "\n\n✅ *已批准*",
		ru: "\n\n✅ *Одобрено*",
	},
	KeyPromptResultDenied: {
		en: "\n\n❌ *Denied*",
		zh: "\n\n❌ *已拒绝*",
		ru: "\n\n❌ *Отклонено*",
	},
	KeyPromptResultTimeout: {
		en: "\n\n⏰ *Timed Out*",
		zh: "\n\n⏰ *已超时*",
		ru: "\n\n⏰ *Время истекло*",
	},
	KeyPromptInstructionsHeader: {
		en: "*Reply to approve or deny:*\n\n",
		zh: "*回复以批准或拒绝：*\n\n",
		ru: "*Ответьте, чтобы одобрить или отклонить:*\n\n",
	},
	KeyPromptInstructionLine: {
		en: "• `%s` | `%s` - %s\n",
		zh: "• `%s` | `%s` - %s\n",
		ru: "• `%s` | `%s` - %s\n",
	},
	KeyPromptButtonQuestion: {
		en: "Q%d: %s",
		zh: "问题 %d：%s",
		ru: "В%d: %s",
	},
	KeyPromptButtonOption: {
		en: "%d. %s",
		zh: "%d. %s",
		ru: "%d. %s",
	},
	KeyPromptPermissionAllow: {
		en: "Allow",
		zh: "允许",
		ru: "Разрешить",
	},
	KeyPromptPermissionDeny: {
		en: "Deny",
		zh: "拒绝",
		ru: "Отклонить",
	},
	KeyPromptPermissionAllowAlways: {
		en: "Always Allow",
		zh: "始终允许",
		ru: "Всегда разрешать",
	},

	// Claude Code hook notifications.
	KeyHookTitle: {
		en: "Claude Code · %s",
		zh: "Claude Code · %s",
		ru: "Claude Code · %s",
	},
	KeyHookQuestionBody: {
		en: "Claude is asking a question",
		zh: "Claude 正在提问",
		ru: "Claude задаёт вопрос",
	},
	KeyHookRunToolBody: {
		en: "Claude wants to run `%s`",
		zh: "Claude 想要运行 `%s`",
		ru: "Claude хочет запустить `%s`",
	},
	KeyHookApprovalGeneric: {
		en: "Claude needs your approval",
		zh: "Claude 需要你的批准",
		ru: "Claude нужно ваше одобрение",
	},
	KeyHookAttentionBody: {
		en: "Claude needs your attention",
		zh: "Claude 需要你的关注",
		ru: "Claude требует вашего внимания",
	},
	KeyHookTaskCompleted: {
		en: "Task completed",
		zh: "任务已完成",
		ru: "Задача выполнена",
	},
	KeyHookToolFinished: {
		en: "Tool call finished: %s",
		zh: "工具调用已完成：%s",
		ru: "Вызов инструмента завершён: %s",
	},
	KeyHookToolFinishedGeneric: {
		en: "Tool call finished",
		zh: "工具调用已完成",
		ru: "Вызов инструмента завершён",
	},
	KeyHookNeedsAttention: {
		en: "Needs attention",
		zh: "需要关注",
		ru: "Требует внимания",
	},
	KeyHookReason: {
		en: "Claude Code hook: %s",
		zh: "Claude Code 钩子：%s",
		ru: "Хук Claude Code: %s",
	},

	// Projects relay.
	KeyRelayErrorPrefix: {
		en: "Error: %s",
		zh: "错误：%s",
		ru: "Ошибка: %s",
	},
	KeyRelayNeedsYouWeb: {
		en: "Needs you: %s. Open Projects in the web UI to answer.",
		zh: "需要你处理：%s。请在 Web 界面打开 Projects 回答。",
		ru: "Нужен ваш ответ: %s. Откройте Projects в веб-интерфейсе, чтобы ответить.",
	},
	KeyRelayAllowThreadCommand: {
		en: "Allow this command for this thread",
		zh: "允许此线程执行此命令",
		ru: "Разрешить эту команду для этой ветки",
	},
	KeyRelayAllowThread: {
		en: "Allow for this thread",
		zh: "允许此线程",
		ru: "Разрешить для этой ветки",
	},
	KeyRelayChoiceAllow: {
		en: "Allow",
		zh: "允许",
		ru: "Разрешить",
	},
	KeyRelayChoiceDeny: {
		en: "Deny",
		zh: "拒绝",
		ru: "Отклонить",
	},
	KeyRelayAllowedThread: {
		en: "Allowed for this thread%s.",
		zh: "已允许此线程%s。",
		ru: "Разрешено для этой ветки%s.",
	},
	KeyRelayAllowed: {
		en: "Allowed%s.",
		zh: "已允许%s。",
		ru: "Разрешено%s.",
	},
	KeyRelayDenied: {
		en: "Denied%s.",
		zh: "已拒绝%s。",
		ru: "Отклонено%s.",
	},
	KeyRelayAnsweredSuggestion: {
		en: "Answered with its suggestion: %s",
		zh: "已按建议回答：%s",
		ru: "Отвечено предложенным вариантом: %s",
	},
	KeyRelayAnswered: {
		en: "Answered%s: %s",
		zh: "已回答%s：%s",
		ru: "Отвечено%s: %s",
	},
	KeyRelayTurnEnded: {
		en: "No longer waiting: the turn ended.",
		zh: "不再等待：本轮已结束。",
		ru: "Ответ больше не ожидается: ход завершён.",
	},
	KeyRelayQuote: {
		en: "Re: %s",
		zh: "回复：%s",
		ru: "Re: %s",
	},
	KeyRelayDecisionAbout: {
		en: "\nAbout %s",
		zh: "\n关于 %s",
		ru: "\nО %s",
	},
	KeyRelayDecisionClosedMerged: {
		en: "No longer waiting: PR %s was merged.",
		zh: "不再等待：PR %s 已合并。",
		ru: "Больше не ожидает ответа: PR %s слит.",
	},
	KeyRelayDecisionClosedPRClosed: {
		en: "No longer waiting: PR %s was closed.",
		zh: "不再等待：PR %s 已关闭。",
		ru: "Больше не ожидает ответа: PR %s закрыт.",
	},
	KeyRelayDecisionClosedConflictsGone: {
		en: "No longer waiting: the conflicts on PR %s are resolved.",
		zh: "不再等待：PR %s 的冲突已解决。",
		ru: "Больше не ожидает ответа: конфликты в PR %s устранены.",
	},
	KeyRelayDecisionClosedSuperseded: {
		en: "No longer waiting: a newer card about the same work replaced it.",
		zh: "不再等待：已被关于同一工作的新卡片取代。",
		ru: "Больше не ожидает ответа: заменено более новой карточкой о той же работе.",
	},
	KeyRelayDecisionClosedExpired: {
		en: "No longer waiting: it expired unanswered.",
		zh: "不再等待：未回答，已过期。",
		ru: "Больше не ожидает ответа: истёк срок без ответа.",
	},
	KeyRelayDecisionClosedWithdrawn: {
		en: "No longer waiting: the coordinator withdrew it (%s).",
		zh: "不再等待：协调者已撤回（%s）。",
		ru: "Больше не ожидает ответа: координатор отозвал её (%s).",
	},
	KeyRelayDecisionClosedHandled: {
		en: "Marked as handled.",
		zh: "已标记为已处理。",
		ru: "Отмечено как решённое.",
	},
	KeyRelayDecisionClosedDismissed: {
		en: "Dismissed.",
		zh: "已忽略。",
		ru: "Отклонено.",
	},
	KeyRelayDecisionOption: {
		en: "\n%d. %s",
		zh: "\n%d. %s",
		ru: "\n%d. %s",
	},
	KeyRelayDecisionConsequence: {
		en: " — %s",
		zh: " — %s",
		ru: " — %s",
	},
	KeyRelayDecisionRecommended: {
		en: " (recommended)",
		zh: "（推荐）",
		ru: " (рекомендуется)",
	},
	KeyRelayDecisionWhy: {
		en: "\nWhy %s: %s",
		zh: "\n为什么选 %s：%s",
		ru: "\nПочему %s: %s",
	},
	KeyRelayDecisionReplyHint: {
		en: "Reply %s or %s to choose.",
		zh: "回复 %s 或 %s 进行选择。",
		ru: "Ответьте %s или %s, чтобы выбрать.",
	},
	KeyRelayApprovalText: {
		en: "%s\nReply y to allow, always to allow it for this thread, or n to deny. To answer in your own words, start your reply with %s.",
		zh: "%s\n回复 y 允许，always 允许此线程，n 拒绝。要用自己的话回答，请在回复开头加上 %s。",
		ru: "%s\nОтветьте y, чтобы разрешить, always — разрешить для этой ветки, n — отклонить. Чтобы ответить своими словами, начните ответ с %s.",
	},
	KeyRelayApprovePrefix: {
		en: "Approve: %s",
		zh: "批准：%s",
		ru: "Одобрить: %s",
	},
	KeyRelayApproveCommand: {
		en: "Approve: Run this command\n%s",
		zh: "批准：运行以下命令\n%s",
		ru: "Одобрить: запустить эту команду\n%s",
	},
	KeyRelayAskQuestionN: {
		en: "%d) %s",
		zh: "%d) %s",
		ru: "%d) %s",
	},
	KeyRelayAskOptionWithDesc: {
		en: "  %d. %s: %s",
		zh: "  %d. %s：%s",
		ru: "  %d. %s: %s",
	},
	KeyRelayAskOption: {
		en: "  %d. %s",
		zh: "  %d. %s",
		ru: "  %d. %s",
	},
	KeyRelayAskHintOne: {
		en: "Reply with a number.",
		zh: "回复一个编号。",
		ru: "Ответьте номером.",
	},
	KeyRelayAskHintMany: {
		en: "Reply with one line per question, each a number.",
		zh: "每个问题回复一行，每行一个编号。",
		ru: "Ответьте одной строкой на каждый вопрос, в каждой — номер.",
	},
	KeyRelayAskHintMulti: {
		en: " Pick several with commas, like 1,3.",
		zh: " 可用逗号选择多个，例如 1,3。",
		ru: " Несколько вариантов — через запятую, например 1,3.",
	},
	KeyRelayAskHintOwnWords: {
		en: " To answer in your own words, start your reply with %s.",
		zh: " 要用自己的话回答，请在回复开头加上 %s。",
		ru: " Чтобы ответить своими словами, начните ответ с %s.",
	},
	KeyRelaySuggestionsBody: {
		en: "Proposed threads:\n%s",
		zh: "建议的线程：\n%s",
		ru: "Предложенные ветки:\n%s",
	},
	KeyRelaySuggestionsLine: {
		en: "%d. %s",
		zh: "%d. %s",
		ru: "%d. %s",
	},
	KeyRelaySuggestionsHint: {
		en: "Reply \"start 1,3\" or \"start all\" to start them, or \"dismiss 1,3\" to decline.",
		zh: "回复 \"start 1,3\" 或 \"start all\" 启动，回复 \"dismiss 1,3\" 拒绝。",
		ru: "Ответьте \"start 1,3\" или \"start all\", чтобы запустить, или \"dismiss 1,3\", чтобы отклонить.",
	},
	KeyRelaySuggestionsQuote: {
		en: "Re: Proposed threads",
		zh: "回复：建议的线程",
		ru: "Re: Предложенные ветки",
	},
	KeyRelayStartAll: {
		en: "Start all",
		zh: "全部启动",
		ru: "Запустить все",
	},
	KeyRelayStartOption: {
		en: "Start %d: %s",
		zh: "启动 %d：%s",
		ru: "Запустить %d: %s",
	},
	KeyRelayDismissAll: {
		en: "Dismiss all",
		zh: "全部拒绝",
		ru: "Отклонить все",
	},
	KeyRelayReopenBody: {
		en: "Reopen %s, or start a new thread:",
		zh: "重开 %s，或启动新线程：",
		ru: "Переоткрыть %s или запустить новую ветку:",
	},
	KeyRelayReopenOption: {
		en: "Reopen %s",
		zh: "重开 %s",
		ru: "Переоткрыть %s",
	},
	KeyRelayCardReopened: {
		en: "Reopened%s: %s",
		zh: "已重开%s：%s",
		ru: "Переоткрыто%s: %s",
	},
	KeyRelayCardStarted: {
		en: "Started%s: %s",
		zh: "已启动%s：%s",
		ru: "Запущено%s: %s",
	},
	KeyRelayCardDismissed: {
		en: "Dismissed%s: %s",
		zh: "已拒绝%s：%s",
		ru: "Отклонено%s: %s",
	},
	KeyRelayCardExpired: {
		en: "Expired%s: %s",
		zh: "已过期%s：%s",
		ru: "Устарело%s: %s",
	},
	KeyRelayCardStillProposed: {
		en: "Still proposed: %s (start it in the web UI).",
		zh: "仍在建议中：%s（可在 Web 界面启动）。",
		ru: "Всё ещё предложено: %s (запустите в веб-интерфейсе).",
	},
	KeyRelayWhereWeb: {
		en: " on the web",
		zh: " 在 Web 界面",
		ru: " в веб-интерфейсе",
	},
	KeyRelayWhereChat: {
		en: " in a chat",
		zh: " 在聊天中",
		ru: " в чате",
	},
	KeyRelayWhereAuto: {
		en: " automatically",
		zh: "（自动）",
		ru: " автоматически",
	},
	KeyRelayFoldFailed: {
		en: "Failed: %s",
		zh: "失败：%s",
		ru: "Ошибка: %s",
	},
	KeyRelayFoldNeedsYouReply: {
		en: "Needs you: %s. Reply with #%d and your answer.",
		zh: "需要你处理：%s。回复 #%d 并附上你的答案。",
		ru: "Нужен ваш ответ: %s. Ответьте #%d и своим ответом.",
	},
	KeyRelayFoldNeedsYouWeb: {
		en: "Needs you: %s. Open Projects in the web UI to answer.",
		zh: "需要你处理：%s。请在 Web 界面打开 Projects 回答。",
		ru: "Нужен ваш ответ: %s. Откройте Projects в веб-интерфейсе, чтобы ответить.",
	},
	KeyRelayFoldGitHubReply: {
		en: "%s Reply with #%d to tell the thread what to do.",
		zh: "%s 回复 #%d 告诉该线程要做什么。",
		ru: "%s Ответьте #%d, чтобы сказать ветке, что делать.",
	},
	KeyRelayFoldGitHubWeb: {
		en: "%s Open Projects in the web UI to decide.",
		zh: "%s 请在 Web 界面打开 Projects 进行决定。",
		ru: "%s Откройте Projects в веб-интерфейсе, чтобы решить.",
	},
	KeyRelayFoldFinished: {
		en: "Finished: %s",
		zh: "已完成：%s",
		ru: "Готово: %s",
	},
	KeyRelayUnboundArchived: {
		en: "\"%s\" was archived; this chat is no longer bound to it. Send /project to pick another.",
		zh: "「%s」已归档，此聊天不再绑定到它。发送 /project 选择其他项目。",
		ru: "«%s» архивирован; этот чат больше к нему не привязан. Отправьте /project, чтобы выбрать другой.",
	},
	KeyRelayUnboundDeleted: {
		en: "\"%s\" was deleted; this chat is no longer bound to it. Send /project to pick another.",
		zh: "「%s」已删除，此聊天不再绑定到它。发送 /project 选择其他项目。",
		ru: "«%s» удалён; этот чат больше к нему не привязан. Отправьте /project, чтобы выбрать другой.",
	},
	KeyRelayThreadTagSeqTitle: {
		en: "#%d %s",
		zh: "#%d %s",
		ru: "#%d %s",
	},
	KeyRelayThreadTagSeq: {
		en: "#%d",
		zh: "#%d",
		ru: "#%d",
	},
	KeyRelayThreadFallback: {
		en: "Thread",
		zh: "线程",
		ru: "Ветка",
	},
	KeyRelayTagSuffix: {
		en: "\n\n[%s]",
		zh: "\n\n[%s]",
		ru: "\n\n[%s]",
	},
	KeyRelayTagPrefix: {
		en: "[%s] ",
		zh: "[%s] ",
		ru: "[%s] ",
	},
	KeyRelayAboutPR: {
		en: "PR %s",
		zh: "PR %s",
		ru: "PR %s",
	},
	KeyRelayAboutIssue: {
		en: "issue %s",
		zh: "issue %s",
		ru: "issue %s",
	},
	KeyRelayAboutNumber: {
		en: "%s",
		zh: "%s",
		ru: "%s",
	},
	KeyRelayToolRun: {
		en: "Run `%s`",
		zh: "运行 `%s`",
		ru: "Запустить `%s`",
	},
	KeyRelayToolFetch: {
		en: "Fetch %s",
		zh: "获取 %s",
		ru: "Загрузить %s",
	},
	KeyRelayToolUse: {
		en: "Use %s",
		zh: "使用 %s",
		ru: "Использовать %s",
	},
	KeyRelayQuestionFallback: {
		en: "The thread has a question for you.",
		zh: "该线程有一个问题要问你。",
		ru: "У ветки есть вопрос к вам.",
	},
}
