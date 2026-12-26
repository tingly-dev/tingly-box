// App shell and shared copy: navigation, system settings, help, login, onboarding
export default {
  "logViewer": {
    "copyDetails": "Копировать полный журнал",
    "views": "Разделы журнала",
    "debugMode": "Режим отладки",
    "tabs": {
      "requests": "Запросы к моделям",
      "usage": "Использование",
      "system": "HTTP-запросы"
    },
    "search": "Поиск запросов",
    "errorsOnly": "Только ошибки",
    "load": "Загрузить",
    "customLimit": "Своё значение…",
    "customLimitTitle": "Сколько строк загрузить",
    "customLimitInput": "Строки",
    "customLimitHelp": "Целое число от 1 до {{max}}.",
    "customLimitInvalid": "Введите целое число от 1 до {{max}}.",
    "customLimitApply": "Применить",
    "customLimitCancel": "Отмена",
    "latest_one": "Последняя {{count}}",
    "latest_few": "Последние {{count}}",
    "latest_many": "Последние {{count}}",
    "latest_other": "Последние {{count}}",
    "refreshing": "Обновление…",
    "count_one": "{{count}} запрос",
    "count_few": "{{count}} запроса",
    "count_many": "{{count}} запросов",
    "count_other": "{{count}} запроса",
    "countFiltered": "{{shown}} из {{total}} запросов",
    "searchLogs": "Поиск в журнале",
    "allLevels": "Все",
    "entries_one": "{{count}} запись",
    "entries_few": "{{count}} записи",
    "entries_many": "{{count}} записей",
    "entries_other": "{{count}} записи",
    "entriesFiltered": "{{shown}} из {{total}} записей",
    "refreshLogs": "Обновить журнал",
    "autoRefresh": "Автообновление",
    "refreshNow": "Обновить сейчас",
    "refreshRequests": "Обновить запросы",
    "newRequests_one": "{{count}} новый запрос",
    "newRequests_few": "{{count}} новых запроса",
    "newRequests_many": "{{count}} новых запросов",
    "newRequests_other": "{{count}} нового запроса",
    "columns": {
      "level": "Уровень",
      "message": "Сообщение",
      "time": "Время",
      "agent": "Агент",
      "model": "Модель",
      "provider": "Провайдер",
      "status": "Статус",
      "latency": "Задержка"
    },
    "loading": "Загрузка…",
    "noMatch": "Нет запросов, подходящих под фильтры.",
    "empty": "В сохранённой истории нет запросов к моделям.",
    "emptyAgent": "Этот агент ещё не отправлял запросов. Первый запрос появится здесь.",
    "loadFailed": "Не удалось загрузить запросы",
    "detailGone": "Подробности запроса больше не хранятся в истории.",
    "detailFailed": "Не удалось загрузить подробности запроса",
    "error": "Ошибка",
    "retryHint": "Нажмите «Обновить», чтобы повторить.",
    "loadingJourney": "Загрузка пути запроса…",
    "usageHint": "Другие дни, графики и производительность — на панели.",
    "openDashboard": "Открыть в панели"
  },
  "common": {
    "back": "Назад",
    "add": "Добавить",
    "cancel": "Отмена",
    "save": "Сохранить",
    "delete": "Удалить",
    "edit": "Изменить",
    "duplicate": "Дублировать",
    "confirm": "Подтвердить",
    "loading": "Загрузка...",
    "enabled": "Включено",
    "disabled": "Отключено",
    "active": "Активно",
    "inactive": "Неактивно",
    "close": "Закрыть",
    "done": "Готово",
    "applying": "Применение...",
    "advanced": "Дополнительно",
    "advancedCustomized": "изменено: {{count}}",
    "copy": "Копировать",
    "copied": "Скопировано",
    "copyModelName": "Копировать имя модели",
    "modelNameCopied": "Скопировано!",
    "refresh": "Обновить",
    "verify": "Проверить",
    "saveChanges": "Сохранить изменения",
    "success": "Успешно",
    "error": "Ошибка",
    "warning": "Предупреждение",
    "info": "Информация",
    "on": "Вкл",
    "off": "Выкл",
    "direct": "Напрямую",
    "theme": "Тема",
    "prompt": "Промпт",
    "and": "и",
    "clear": "Сбросить выбор",
    "dismiss": "Скрыть",
    "moveDown": "Вниз",
    "pinToTop": "Закрепить вверху",
    "moveUp": "Вверх",
    "saved": "Сохранено"
  },
  "mobile": {
    "tabBar": "Основная навигация",
    "shell": {
      "title": "Интерфейс",
      "desktop": "Десктоп",
      "mobile": "Телефон",
      "auto": "Авто",
      "hint": "«Телефон» включает мобильную раскладку на этом устройстве, «Десктоп» — полный интерфейс. Запоминается для браузера."
    },
    "subPages": {
      "switch": "Переключить страницу: {{title}}"
    },
    "modelPicker": {
      "backToProviders": "Назад к поставщикам"
    },
    "more": {
      "title": "Ещё",
      "tab": "Ещё",
      "manage": "Управление",
      "system": "Система",
      "preferences": "Тема, язык и обратная связь",
      "interface": "Интерфейс",
      "useDesktop": "Использовать десктопный интерфейс",
      "useDesktopHint": "Вернуться к полному интерфейсу"
    }
  },
  "designWorkspace": {
    "search": "Поиск дизайнов",
    "importArchive": "Импорт ZIP или PowerPoint",
    "archive": "Скачать ZIP",
    "archiveFull": "Скачать полный ZIP",
    "claudeDesign": "Скачать для Claude Design",
    "claudeDesignNotes": "Сохранено для Claude Design. Часть не переносится (живые данные, локальные дизайн-системы или отсутствующие файлы); проверьте пакет, прежде чем делиться.",
    "pptxRefused": "Не удалось преобразовать файл PowerPoint. Проверьте файл и повторите попытку.",
    "claudeDesignUnsupported": "Пакеты Claude Design здесь не поддерживаются. Используйте ZIP-проект или презентацию PowerPoint.",
    "importInvalid": "Этот файл не является ZIP-проектом, который может импортировать сервер.",
    "archiveJournalSkipped": "Журнал изменений пропущен.",
    "archiveSystemsSkipped": "Отдельные дизайн-системы пропущены.",
    "archiveFilesSkipped": "Пропущено файлов: {{count}}.",
    "archivePartial": "Некоторые элементы пропущены.",
    "enable": "Включить",
    "enableOpen": "Включить и открыть",
    "description": "Создание и редактирование проектов. При отключении рисунки останутся доступны.",
    "subtitle": "Дизайнов: {{count}}",
    "trashHint": "Удалённые дизайны можно восстановить здесь.",
    "title": "Дизайн",
    "projects": "Все проекты",
    "noMatch": "Нет подходящих дизайнов.",
    "showAll": "Показать все ({{count}})",
    "showLess": "Свернуть",
    "error": "Не удалось открыть Tingly-Design. Проверьте подключение.",
    "retry": "Повторить",
    "move": "В корзину",
    "trash": "Корзина",
    "conflict": "Имя занято. Обновите список и повторите попытку.",
    "actionError": "Не удалось выполнить действие. Проверьте проект и повторите попытку.",
    "refreshError": "Действие выполнено, но список не обновлён.",
    "new": "Новый дизайн",
    "recent": "Design",
    "unavailable": "Сервер не поддерживает это действие."
  },
  "infer": {
    "custom": {
      "notFound": "Не найдена",
      "help": "Модель, уже лежащая на этом компьютере: абсолютный путь к .gguf, имя в папке моделей Infer или org/repo[:файл или квантование] из кэша Hugging Face. Ничего не скачивается.",
      "helpMLX": "Папка модели MLX, уже лежащая на этом компьютере: абсолютный путь к папке, папка в каталоге моделей Infer или MLX org/repo из кэша Hugging Face. Ничего не скачивается."
    },
    "card": {
      "notInstalled": "Не установлена",
      "installing": "Установка {{pct}}%",
      "paused": "Пауза",
      "failed": "Установка не удалась",
      "install": "Установить",
      "pause": "Пауза",
      "resume": "Продолжить",
      "retry": "Повторить"
    },
    "dialog": {
      "title": "Установить {{model}}?",
      "installingTitle": "Установка {{model}}",
      "notInstalled": "{{model}} ещё нет на этом компьютере. Установка один раз скачает {{size}}; затем модель работает локально и выбирается здесь.",
      "paused": "Пауза на {{done}} из {{total}}. «Продолжить» докачает файлы.",
      "tooLarge": "У этого компьютера меньше памяти, чем нужно модели; она может не загрузиться.",
      "tight": "Подходит, но другие приложения могут её замедлять.",
      "hide": "Скрыть"
    },
    "panel": {
      "title_one": "Устанавливается {{count}} локальная модель",
      "title_few": "Устанавливаются {{count}} локальные модели",
      "title_many": "Устанавливаются {{count}} локальных моделей",
      "title_other": "Устанавливаются {{count}} локальной модели",
      "finished": "Установка локальных моделей",
      "paused": "пауза",
      "done": "{{name}} установлена, её можно выбрать."
    }
  },
  "layout": {
    "workspace": "Проекты",
    "workspaceRail": "Проекты",
    "workspaceTip": { "title": "Знакомьтесь: Проекты", "text": "Проекты, рабочие каталоги и чаты IM — в одном месте." },
    "workspaceGate": { "title": "Включите «Проекты»", "text": "Включите расширение «Проекты», чтобы пользоваться проектами, рабочими каталогами и чатами IM.", "enable": "Включить «Проекты»", "error": "Не удалось включить «Проекты». Попробуйте ещё раз." },
    "projects": "Проекты",
    "projectsWaiting": "Claude ждёт вашего ответа",
    "slogan": "Ваш интеллект под управлением.",
    "version": "версия<br/>{{version}}",
    "settings": "Настройки",
    "nav": {
      "home": "ИИ-шлюз",
      "gatewayRail": "ИИ-шлюз",
      "railAgent": "Агенты",
      "workspaceGroup": "Рабочая область",
      "settings": "Настройки",
      "useOpenAI": "OpenAI SDK",
      "useAnthropic": "Anthropic SDK",
      "useCodex": "Codex",
      "useClaudeCode": "Claude Code",
      "useClaudeDesktop": "Claude Desktop",
      "useOpenCode": "OpenCode",
      "useAmp": "Amp",
      "usePi": "Pi",
      "useWorkBuddy": "WorkBuddy",
      "useDsh": "DeepSeek",
      "useXcode": "Xcode",
      "useVSCode": "VS Code",
      "useCursor": "Cursor",
      "useEmbed": "Эмбеддинги",
      "useDecisions": "Решения",
      "useImageGen": "Image API",
      "useTeam": "Команда",
      "useCustom": "Свой сценарий",
      "apiKeys": "API-ключи",
      "oauth": "OAuth",
      "credential": "Ключи",
      "prompt": "Промпт"
    },
    "sidebar": {
      "fold": "Свернуть {{name}}",
      "unfold": "Развернуть {{name}}",
      "pinToTop": "Закрепить вверху",
      "unpin": "Открепить",
      "newProfile": "Новый профиль",
      "newTeam": "Новая команда",
      "profileName": "Название профиля",
      "profileHowTooltip": "Что такое профиль?",
      "profileHowTitle": "Профили Claude Code",
      "profileHowLead": "Запускайте Claude Code с другими моделями рядом с основной конфигурацией, например недорогую модель для рутины и Claude для сложных задач. Основная конфигурация не меняется.",
      "profileHowStep1": "Создайте профиль кнопкой «Новый профиль» или продублируйте основную конфигурацию, чтобы начать с её моделей.",
      "profileHowStep2": "Выберите его модели в «Правилах моделей» профиля.",
      "profileHowStep3": "Запустите из терминала:",
      "profileHowStep3b": "или выберите его для треда Projects или чатов бота.",
      "profileHowNote": "Ваш ~/.claude/settings.json не меняется; у каждого профиля свой файл настроек.",
      "createTeamTooltip": "Создать изолированное рабочее пространство команды",
      "sloganTooltip": "Для соло-разработчиков, команд и агентов.",
      "collapse": "Свернуть боковую панель",
      "doneEditing": "Готово",
      "expand": "Развернуть боковую панель"
    },
    "featureSwitch": { "disable": "Отключить {{name}}", "disabledTitle": "{{name}} отключено", "disabledText": "Включить снова можно в Настройки → Расширения." },
    "coachMarks": {
      "gotIt": "Понятно",
      "agentVisibility": {
        "title": "Выберите, каких агентов показывать",
        "text": "Нажмите на глаз, чтобы показать или скрыть агентов в этом списке. Скрытые остаются здесь и возвращаются в один клик."
      },
      "powerUps": {
        "title": "Расширения переехали сюда",
        "text": "VModel, Проекты, Guardrails и другие необязательные пункты теперь включаются и выключаются в этом меню, в разделе «Расширения»."
      }
    },
    "activityBar": {
      "disconnected": "Нет связи",
      "offline": "Нет связи",
      "error": "Ошибка",
      "theme": "Тема",
      "light": "Светлая",
      "dark": "Тёмная",
      "system": "Системная",
      "claude": "Claude",
      "ds": "DeepSeek",
      "click": "Нажмите",
      "feedback": "Обратная связь",
      "preferences": "Настройки интерфейса",
      "allSettings": "Все настройки"
    },
    "themeMenu": {
      "switchTo": "Переключить на:",
      "theme": "Тема:"
    },
    "easterEgg": "Привет, я Tingly-Box, ваш умный ИИ-оркестратор",
    "githubStar": {
      "text": "Нравится Tingly-Box? Поставьте звезду на GitHub, чтобы помочь другим найти проект.",
      "cta": "Star на GitHub",
      "short": "Star"
    },
    "dashboard": "Панель",
    "team": "Команда",
    "usage": "Использование",
    "experimentalBadge": "Экспериментально",
    "bench": "Тестовый стенд",
    "dashboardOverview": "Обзор",
    "allTeams": "Все команды",
    "userUsage": "Использование командой",
    "quotaHistory": "История квот",
    "heatmap": "Тепловая карта",
    "today": "Сегодня",
    "yesterday": "Вчера",
    "days": "Дней",
    "remote": "IM",
    "image": "Изображения",
    "imageRail": "Картинки",
    "remoteControl": "Удалённый доступ",
    "notify": "Уведомления IM",
    "imBots": "IM-боты",
    "bots": "Боты",
    "overview": "Обзор",
    "platforms": {
      "weixin": "Weixin",
      "wecom": "WeCom",
      "telegram": "Telegram",
      "feishu": "Feishu",
      "lark": "Lark",
      "dingtalk": "DingTalk"
    },
    "guardrails": "Защита",
    "policyGroups": "Группы политик",
    "policies": "Политики",
    "guardrailsHistory": "История",
    "mcp": "MCP",
    "sources": "Источники",
    "credentials": "Ключи",
    "credentialsAiKeys": "Ключи ИИ",
    "credentialsSystem": "Система",
    "credentialsTools": "Инструменты",
    "virtualModels": "Виртуальные модели",
    "virtualModelsNavLabel": "VModel",
    "virtualModelsTooltip": "Встроенные синтетические провайдеры моделей для знакомства, демонстраций и пробных запусков. Они отвечают локально и не обращаются к внешним сервисам.",
    "accessControl": "Контроль доступа",
    "status": "Статус",
    "system": "Система",
    "general": "Общие",
    "experimental": "Эксперименты",
    "develop": "Разработка",
    "logs": "Журналы",
    "skills": "Навыки",
    "addProfile": "Новый профиль",
    "addTeam": "Новая команда",
    "teamKeys": "Ключи команд",
    "teamKeysTooltip": "Ключи всех команд на одной странице, сгруппированные по командам.",
    "default": "по умолчанию",
    "help": "Советы и помощь",
    "helpShort": "Помощь",
    "powerUps": "Расширения",
    "tools": "Утилиты",
    "servertool": "Серверные",
  },
  "system": {
    "pageTitle": "Состояние сервера",
    "status": {
      "running": "Работает",
      "stopped": "Остановлен",
      "server": "Сервер",
      "keys": "Ключи",
      "connected": "Подключено",
      "uptime": "Время работы",
      "lastUpdated": "Обновлено: {{time}}",
      "loading": "Загрузка...",
      "unavailable": "Недоступно"
    },
    "notifications": {
      "startSuccess": "{{message}}",
      "stopSuccess": "{{message}}",
      "restartSuccess": "{{message}}",
      "startFailed": "{{error}}",
      "stopFailed": "{{error}}",
      "restartFailed": "{{error}}",
      "tokenGenerated": "Токен успешно сгенерирован",
      "tokenGenerateFailed": "{{error}}"
    },
    "proxy": {
      "title": "Настройки прокси",
      "label": "Прокси",
      "respectEnvProxy": {
        "label": "Учитывать системный прокси",
        "helper": "Если включено, провайдеры без собственных настроек прокси будут использовать системные (HTTP_PROXY, HTTPS_PROXY, системный прокси macOS, Clash и т. п.)"
      },
      "globalProxyUrl": {
        "label": "Быстрый прокси",
        "description": "Сохраните часто используемый прокси, чтобы провайдеры и OAuth могли подключить его одним нажатием — прокси конкретного провайдера всё равно имеет приоритет.",
        "helper": "Доступен для всех провайдеров и OAuth. Прокси провайдера имеет приоритет.",
        "saveSuccess": "Быстрый прокси сохранён",
        "saveFailed": "Не удалось сохранить быстрый прокси"
      },
      "notifications": {
        "updateSuccess": "Настройки прокси обновлены",
        "updateFailed": "Не удалось обновить настройки прокси: {{error}}"
      }
    },
    "accessControl": {
      "userToken": "Пользовательский токен (панель управления)",
      "modelToken": "Токен модели (API-прокси)",
      "copy": "Копировать",
      "copied": "Скопировано!",
      "resetToken": "Сбросить токен",
      "resetting": "Сброс...",
      "secure": "Токен надёжен (сгенерирован случайно)",
      "warning": {
        "default": "Вы используете пользовательский токен по умолчанию. Это небезопасно! Сбросьте его на случайный.",
        "resetNow": "Сбросить сейчас"
      },
      "reset": {
        "title": "Сброс пользовательского токена",
        "confirm": "Сбросить пользовательский токен?",
        "points": {
          "new": "Будет сгенерирован новый случайный токен",
          "session": "Ваша текущая сессия обновится автоматически",
          "other": "В других браузерах и на других устройствах придётся войти заново",
          "stop": "Старый токен сразу перестанет работать"
        },
        "warning": "Перед сбросом убедитесь, что у вас есть доступ к этому устройству.",
        "cancel": "Отмена"
      },
      "success": {
        "title": "Токен успешно сброшен",
        "message": "Новый пользовательский токен сгенерирован и сохранён в вашей сессии.",
        "saved": "Я сохранил токен"
      }
    },
    "language": {
      "title": "Язык",
      "description": "Выберите язык интерфейса",
      "en": "English",
      "zh": "中文",
      "ru": "Русский",
      "current": "Текущий",
      "saveSuccess": "Настройки языка обновлены",
      "saveFailed": "Не удалось обновить настройки языка"
    },
    "experimentalFeatures": {
      "projects": "Проекты",
      "enableProjects": "Работайте с Claude Code из веба и чатов в мессенджерах: запускайте его в выбранной папке или передайте работу проекту — координатор запустит каждую задачу как поток в отдельном git worktree.",
      "projectsEnabledInfo": "Теперь любой, кто может войти в этот tingly-box или пользоваться удалённым управлением через одного из его ботов, может запускать Claude Code на этой машине — в выбранных папках и репозиториях — и разрешать его вызовы инструментов.",
      "remoteHosts": "Удалённые хосты · проекты",
      "enableRemoteHosts": "Просматривайте проекты и потоки на другой машине, где запущен доступный по SSH tingly-box. Только чтение; ответы и подтверждения — на той машине.",
      "teamRemoteHosts": "Удалённые хосты · команды",
      "enableTeamRemoteHosts": "Управляйте командами tingly-box на другой машине по SSH: их правилами и ключами команд — из раздела Team этого экземпляра. Провайдеры той машины доступны только для чтения.",
      "enableInfer": "Запускайте открытые модели на этом компьютере: при включении в выборе модели появляется tingly-infer-llama, где модель можно установить и выбрать как любую другую.",
      "title": "Экспериментальные возможности",
      "description": "Эти экспериментальные возможности действуют глобально для всех сценариев. Отдельные сценарии могут переопределять эти настройки.",
      "gearNote": "Те же переключатели, что в меню-шестерёнке внизу слева (Настройки интерфейса → Расширения). Переключение в одном месте меняет оба.",
      "skills": "Навыки",
      "guardrails": "Защита",
      "enableIdeSkills": "Управление фрагментами кода и навыками из вашей IDE",
      "enableGuardrails": "Блокировка рискованных вызовов инструментов и фильтрация чувствительных ответов",
      "on": "Вкл",
      "off": "Выкл",
      "enabled": "включено",
      "disabled": "отключено — нажмите, чтобы включить",
      "guardrailsEnabledInfo": "Защита включена. В боковой панели появилась страница «Защита» для управления правилами.",
      "requiredMessage": "{{feature}} отключено. Включите ниже, чтобы продолжить.",
      "enableFailed": "Не удалось включить эту возможность. Проверьте соединение с сервером и попробуйте снова."
    },
    "about": {
      "title": "О программе",
      "version": "Версия",
      "license": "Лицензия",
      "github": "GitHub",
      "available": "доступна",
      "copyVersion": "Копировать версию",
      "versionCopied": "Версия скопирована в буфер обмена",
      "checkUpdate": "Нажмите, чтобы проверить обновления",
      "updateAvailable": "Доступна версия {{version}} — нажмите, чтобы посмотреть"
    },
    "serverStatus": {
      "title": "Состояние сервера",
      "server": "Сервер",
      "forceLogout": "Принудительный выход",
      "refreshStatus": "Обновить статус"
    },
    "preferences": {
      "title": "Оформление и язык",
      "themePalette": "Предпросмотр палитры"
    }
  },
  "help": {
    "title": "Советы и помощь",
    "description": "Несколько полезных, но легко упускаемых из виду функций.",
    "feedback": {
      "description": "Сообщите о проблеме или поделитесь идеей на GitHub.",
      "action": "Открыть GitHub Issues"
    },
    "shortcut": {
      "title": "Ярлык на рабочем столе",
      "description": "Одним щелчком перезапускает Tingly Box и открывает веб-интерфейс. Никогда не обновляется и не перезапускается автоматически — создание ярлыка ничего больше не делает.",
      "create": "Создать ярлык",
      "recreate": "Пересоздать",
      "creating": "Создание...",
      "alreadyCreated": "Уже создан",
      "doubleClick": "Дважды щёлкните по нему, чтобы запустить Tingly Box и открыть веб-интерфейс.",
      "runHeadless": "Нет графической сессии на этой машине? Выполните вместо этого:",
      "createFailed": "Не удалось создать ярлык: {{error}}"
    },
    "providers": {
      "title": "Каталог провайдеров",
      "description": "Просмотрите каталог или вставьте фрагмент конфигурации — остальное сделаем сами."
    },
    "routing": {
      "title": "Гиды по маршрутизации и уровням",
      "description": "Освежите в памяти прямую маршрутизацию, умную маршрутизацию и уровни моделей — те же схемы и шаги, что и в остальных разделах продукта.",
      "direct": "Гид по прямой маршрутизации",
      "smart": "Гид по умной маршрутизации",
      "tier": "Гид по уровням (Tier)"
    },
    "team": {
      "title": "Гид по командам (Team)",
      "description": "Для чего нужна команда, как она изолирована и как настроить ключ команды — тот же гид, что доступен на любой странице команды.",
      "action": "Как работает команда"
    }
  },
  "update": {
    "download": "Скачать",
    "close": "Закрыть",
    "checking": "Проверка обновлений...",
    "message": "На GitHub доступна новая версия. Скачать её сейчас?",
    "later": "Позже",
    "check": "Проверить обновления",
    "checkUpdates": "Проверить обновления вручную",
    "upToDate": "У вас последняя версия",
    "updateAvailable": "Доступна новая версия",
    "currentVersion": "Текущая версия: {{version}}",
    "versionComparison": "Доступна {{latest}} (у вас {{current}})",
    "releaseNotes": "Посмотреть список изменений",
    "updateMethods": "Способы обновления",
    "copy": "Копировать",
    "copied": "Скопировано!",
    "error": "Не удалось проверить обновления",
    "methods": {
      "npx": {
        "title": "Быстрое обновление (npx)",
        "description": "Одна команда: загружает новую версию и перезапускает сервер"
      },
      "npm": {
        "title": "Глобальная установка (npm)",
        "description": "Обновите установленный CLI, затем перезапустите сервер",
        "aliasNote": "tb — сокращение от tingly-box; `tingly-box restart` тоже работает"
      },
      "docker": {
        "title": "Docker-образ",
        "description": "Загрузить из GitHub Container Registry"
      }
    }
  },
  "appError": {
    "title": "Не удалось загрузить страницу",
    "updated": "Tingly Box обновился, пока эта вкладка была открыта. Перезагрузите страницу, чтобы открыть новую версию.",
    "text": "При показе этой страницы что-то пошло не так.",
    "reload": "Перезагрузить"
  },
  "health": {
    "connected": "Подключено",
    "disconnected": "Нет связи",
    "checking": "Проверка...",
    "lastChecked": "Последняя проверка: {{time}}",
    "never": "Никогда",
    "retry": "Повторить",
    "disconnectMessage": "Связь с сервером потеряна. Проверьте, запущен ли сервер.",
    "disconnectTitle": "Связь потеряна"
  },
  "login": {
    "title": "Tingly Box",
    "subtitle": "Ваш интеллект под управлением",
    "tokenLabel": "Токен аутентификации",
    "tokenHelper": "Введите пользовательский токен для доступа к интерфейсу и управлению",
    "loginButton": "Войти",
    "validating": "Проверка...",
    "errors": {
      "invalidToken": "Неверный токен. Проверьте его и попробуйте снова.",
      "validationFailed": "Не удалось проверить токен. Проверьте соединение и попробуйте снова.",
      "enterValidToken": "Введите корректный токен"
    },
  },
  "home": {
    "tabs": {
      "useOpenAI": "Использовать OpenAI",
      "useAnthropic": "Использовать Anthropic",
      "useClaudeCode": "Использовать Claude Code"
    },
    "emptyState": {
      "title": "Нет доступных API-ключей",
      "description": "Начните с добавления первого API-ключа ИИ, чтобы пользоваться сервисом.",
      "button": "Подключить первый ИИ"
    },
    "token": {
      "generated": "{{label}} скопирован в буфер обмена!",
      "copyFailed": "Не удалось скопировать в буфер обмена",
      "refresh": {
        "title": "Подтвердите обновление токена",
        "alert": "Важное напоминание",
        "description": "Изменение токена сделает уже настроенные инструменты недоступными. Точно сгенерировать новый токен?",
        "button": "Подтвердить обновление"
      }
    },
  },
  "onboarding": {
    "title": "Добро пожаловать в Tingly Box",
    "subtitle": "Добавьте первого провайдера ИИ, чтобы начать. Выберите из каталога или воспользуйтесь режимом «Вставить и распознать» — мы разберёмся с остальным.",
    "hint": "Распознавание происходит локально; вставленный текст никуда не отправляется.",
    "browse": {
      "empty": "Нет провайдеров, подходящих под запрос.",
      "selectProvider": "Выбрать этого провайдера",
      "section": {
        "global": "Мировые",
        "custom": "Свои"
      }
    },
    "paste": {
      "detectButton": "Распознать",
      "manualFill": "Заполнить вручную",
      "noMatch": "URL или API-ключ не найдены. Можно заполнить форму вручную.",
      "pickHint": "Выберите нужные URL и токен, затем нажмите «Использовать выбранное».",
      "urlsTitle": "Найденные URL",
      "tokensTitle": "Найденные токены",
      "noURL": "URL не найдены.",
      "noToken": "Токены не найдены.",
      "useSelected": "Использовать выбранное"
    },
    "quickLinks": "Быстрые ссылки",
    "goToDashboard": "Панель",
    "goToHelp": "Помощь и документация",
    "success": "Провайдер добавлен! Теперь можно создавать сценарии.",
    "dialog": {
      "title": "Провайдер добавлен",
      "message": "Ваш провайдер ИИ успешно добавлен. Перейти на страницу ИИ-шлюза, чтобы начать им пользоваться?",
      "goToAgents": "Перейти к ИИ-шлюзу",
      "stay": "Остаться здесь"
    }
  },
  "serverInfo": {
    "title": "Адреса API",
    "openAI": {
      "label": "Base URL для OpenAI",
      "copyTooltip": "Копировать Base URL для OpenAI",
    },
    "anthropic": {
      "label": "Base URL для Anthropic",
      "copyTooltip": "Копировать Base URL для Anthropic",
    },
    "docker": {
      "tooltip": "Режим Docker. Для доступа из контейнера настройте сеть: --network=host в Linux либо host.docker.internal в Docker Desktop (Mac/Windows)"
    },
    "authentication": {
      "title": "Аутентификация",
      "apiKeyLabel": "API-ключ",
    },
    "notifications": {
      "copied": "{{label}} скопирован в буфер обмена!",
      "copyFailed": "Не удалось скопировать в буфер обмена",
    }
  },
  "hub": {
    "title": "Tingly Box",
    "status": {
      "healthy": "Работает",
      "unhealthy": "Нет соединения",
      "updateAvailable": "Доступно обновление"
    },
    "quota": {
      "title": "Квоты провайдеров",
      "empty": "Данных о квотах пока нет",
      "refresh": "Обновить квоты",
      "sort": {
        "label": "Сортировка",
        "remaining": "Ближе к лимиту",
        "name": "Название",
        "type": "Тип"
      }
    }
  }
};
