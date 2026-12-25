// Providers, credentials and access: provider dialogs, API keys, sharing keys, teams, access control
export default {
  "oauthProxyPrompt": {
    "title": "这次登录需要代理吗？",
    "body": "如果本机无法直接访问该服务商，请先设置代理，否则登录可能超时，需要从头再来。",
    "useQuick": "使用快捷代理（{{url}}）",
    "useProxy": "使用代理并继续",
    "skip": "不用代理，继续"
  },
  "qoderConnection": {
    "scope": "此第三方接入使用 Qoder 客户端接口。可用模型、额度及允许使用的客户端由 Qoder 决定，登录成功不代表所有客户端均可调用。请在账号授权范围及 Qoder 服务条款允许的范围内使用。"
  },
  "workbuddyConnection": {
    "cardSummary": "日常使用 · 路由与工具扩展",
    "proxyHint": "可选：为此连接设置网络代理。",
      "cnDescription": "连接日常使用的 WorkBuddy / CodeBuddy 国内版账号，使用 Tingly Box 的路由与工具扩展能力。",
      "globalDescription": "连接日常使用的 WorkBuddy 国际版账号，使用 Tingly Box 的路由与工具扩展能力。",
      "scope": "此第三方接入使用 WorkBuddy 客户端接口。可用模型、额度及允许使用的客户端由 WorkBuddy 决定，登录成功不代表所有客户端均可调用。请在账号授权范围及 WorkBuddy 服务条款允许的范围内使用。"
  },
  "provider": {
    "pageTitle": "凭证",
    "addButton": "连接 AI",
    "notifications": {
      "loadFailed": "加载提供商失败：{{error}}",
      "added": "提供商添加成功！",
      "updated": "提供商更新成功！",
      "deleted": "提供商删除成功！",
      "addFailed": "添加提供商失败：{{error}}",
      "updateFailed": "更新提供商失败：{{error}}",
      "deleteFailed": "删除提供商失败：{{error}}",
      "toggleFailed": "切换提供商失败：{{error}}",
    }
  },
  "cloudDialog": {
    "name": "名称",
    "connect": "连接",
    "connected": "提供商连接成功！",
    "connectFailed": "连接提供商失败",
    "showAdvanced": "高级选项（可选）",
    "hideAdvanced": "收起高级选项",
    "awsAuthHint": "使用 Access Key ID + Secret 密钥对认证，或仅使用 Bedrock API Key。",
    "validation": {
      "awsEitherOr": "请提供 Access Key ID + Secret Access Key，或提供 Bedrock API Key",
      "badRegion": "Region 格式应形如 \"us-east-1\"（小写字母、数字、连字符）",
      "badLocation": "Location 格式应形如 \"us-east5\" 或 \"global\"（小写字母、数字、连字符）",
      "badSaJson": "Service Account JSON 不是有效的 JSON——请粘贴完整的密钥文件内容",
      "badEndpoint": "Endpoint 应为完整 URL，例如 https://my-resource.openai.azure.com"
    },
    "fields": {
      "region": {"label": "Region"},
      "access_key_id": {"label": "Access Key ID"},
      "secret_access_key": {"label": "Secret Access Key"},
      "bearer_token": {"label": "Bedrock API Key", "helper": "与密钥对二选一——提供其中一种即可"},
      "session_token": {"label": "Session Token", "helper": "可选——用于临时（STS）凭证"},
      "project_id": {"label": "Project ID"},
      "location": {"label": "Location"},
      "service_account_json": {"label": "Service Account JSON"},
      "endpoint": {"label": "Endpoint"},
      "api_version": {"label": "API Version"},
      "api_key": {"label": "API Key"}
    }
  },
  "providerDialog": {
    "editUx": {
      "proxySettings": "代理",
      "keyOptionalHint": "自部署服务无需认证时，API 密钥可留空。",
      "keyEditHint": "当前密钥已掩码显示——点击眼睛图标可查看，输入即替换。服务无需认证时，请勾选「无需 API 密钥」。",
      "oauthStyleLocked": "API 风格由 OAuth 授权决定，此处不可修改。",
      "authentication": "认证",
      "googleCompatible": "Google 兼容",
      "googleHint": "用于原生 Google API 客户端",
      "nameHint": "用于凭证列表和路由规则；留空将自动生成名称。",
      "oauthNameRequired": "请输入提供商名称。",
      "apiStyle": "API 风格",
      "providerType": "提供商类型",
      "userId": "用户 ID",
      "accessToken": "访问令牌",
      "refreshToken": "刷新令牌",
      "expiresAt": "过期时间",
      "expired": "已过期",
      "readonly": "凭证由系统自动管理",
      "extraData": "其他登录数据",
      "description": "修改此提供商的名称、凭证和接口地址。",
      "status": "提供商状态",
      "activeHint": "可供路由规则使用。",
      "inactiveHint": "暂不参与路由，启用后恢复。",
      "testNeedsKey": "此测试需要 API 密钥，也可直接保存而不进行测试。",
      "keyRequired": "请输入 API 密钥，或勾选「无需 API 密钥」。",
      "urlError": "请至少启用一种协议，并为每种已启用协议填写有效的 HTTP 或 HTTPS URL。",
      "saveFailed": "无法保存修改，请重试。",
      "proxyHint": "可选的代理设置",
      "testConnection": "测试连接",
      "stopTest": "停止测试",
      "saving": "保存中…",
      "noKey": "无需 API 密钥",
      "showKey": "显示密钥",
      "hideKey": "隐藏密钥",
      "openAIUrl": "OpenAI 基础 URL",
      "anthropicUrl": "Anthropic 基础 URL",
      "oauthTitle": "编辑 OAuth 提供商",
      "oauthDetails": "登录详情",
      "oauthHint": "账号信息与系统自动管理的凭证"
    },
    "addTitle": "连接 AI",
    "editTitle": "编辑 AI 配置",
    "addButton": "连接",
    "protocol": {
      "label": "协议",
      "openAILabel": "OpenAI 兼容",
      "anthropicLabel": "Anthropic 兼容",
      "helperOpenAI": "支持来自 OpenAI、Google 和许多其他 OpenAI 兼容提供商的模型",
      "helperAnthropic": "用于 Anthropic 兼容的 AI 提供商，通常与 Claude Code 一起使用",
      "fromTemplate": "来自模板",
      "recommendedBadge": "推荐"
    },
    "candidates": {
      "title": "匹配的提供商 — 点击填充 URL"
    },
    "keyName": {
      "label": "名称",
      "placeholder": "例如：OpenAI",
      "default": "默认供应商",
      "helper": "留空将使用上方自动生成的名称，创建后可随时重命名。",
      "editAction": "编辑名称",
      "fallback": "自定义服务商"
    },
    "providerOrUrl": {
      "label": "提供商或自定义基础 URL",
      "placeholder": "选择提供商或输入自定义 URL"
    },
    "apiKey": {
      "label": "API 密钥",
      "placeholderAdd": "您的 API 密钥",
      "placeholderEdit": "输入以替换已保存的密钥",
    },
    "enabled": "已启用",
    "export": {
      "action": "复制导出",
      "copying": "复制中...",
      "base64": "复制 Base64",
      "jsonl": "复制 JSONL"
    },
    "advanced": {
      "title": "高级",
      "proxyUrl": {
        "label": "HTTP/SOCKS 代理 URL（可选）",
        "placeholder": "http://127.0.0.1:7890 或 socks5://127.0.0.1:7890",
        "helper": "可选：使用代理绕过区域限制。将保存以供将来使用。",
        "useGlobal": "使用常用代理（{{url}}）",
        "useGlobalNotSet": "使用常用代理（未配置 — 请在系统设置中配置）",
        "applyGlobal": "应用常用代理（{{url}}）",
        "applyGlobalApplied": "已应用常用代理"
      }
    },
    "verification": {
      "verifying": "验证中...",
      "verifyButton": "验证",
      "missingFields": "请填写所有必填字段（API 风格、名称、API 基础 URL、API 密钥）",
      "failed": "连接检查失败",
      "networkError": "无法连接。请检查您的网络和代理设置。",
      "cancelled": "已取消连接测试",
      "timedOut": "连接测试超时（30 秒），已自动停止",
      "responseTime": "响应时间：{{time}}ms",
    },
    "forceAdd": {
      "title": "仍要添加提供商？",
      "providerInfo": "请确认您的提供商配置：",
      "message": "连接检查失败。这可能是由于网络问题、API 密钥错误或提供商不支持标准验证方法。",
      "explanation": "某些提供商可能无法通过标准检查，但仍能正常工作。",
      "errorDetails": "错误详情",
      "noKey": "未提供",
      "cancel": "返回",
      "confirm": "确认添加"
    },
    "provider": {
      "placeholder": "Base URL"
    },
    "v1Hint": {
      "message": "大多数 OpenAI 兼容 API 需要 /v1 后缀。",
      "apply": "追加 /v1"
    }
  },
  "providerTable": {
    "quota": {
      "refreshAction": "刷新额度",
      "used": "已用 {{value}}",
      "balance": "余额",
      "leftOf": "剩余 {{value}} / {{limit}}",
      "cost": "费用",
      "readFailed": "无法读取额度",
      "retryAt": "下次自动重试：{{time}}",
      "noLimits": "上游未报告额度限制",
      "none": "暂无额度数据",
      "refresh": "刷新",
      "rawResponse": "详情",
      "redeem": {
        "use": "使用",
        "checkin": "签到",
        "checkedIn": "签到成功",
        "title": "使用「{{label}}」？",
        "weekly": "将立即补满每周额度和 5 小时额度，下一个每周周期从今天开始计算。使用后无法撤销。",
        "fiveHour": "将立即补满 5 小时额度。使用后无法撤销。",
        "other": "将立即重置额度。使用后无法撤销。",
        "confirm": "使用重置卡",
        "confirming": "使用中…",
        "spent": "已使用重置卡",
        "rejected": "未使用：{{message}}",
        "unconfirmed": "无法确认重置卡是否已使用。不会自动重试，请查看额度。",
        "notFound": "这张重置卡已不可用",
        "busy": "该供应商正在使用另一张卡",
        "error": "无法使用重置卡"
      }
    },
    "columns": {
      "name": "名称",
      "apiKey": "API 密钥",
      "apiBase": "API 基础",
      "apiStyle": "API 风格",
      "actions": "操作",
      "status": "状态"
    },
    "status": {
      "enabled": "已启用",
      "disabled": "已禁用"
    },
    "token": {
      "notSet": "未设置",
      "view": "查看令牌",
    },
    "deleteModal": {
      "title": "删除提供商",
      "description": "您确定要删除提供商 \"{{name}}\" 吗？此操作无法撤销。",
    },
    "tokenModal": {
      "title": "API 密钥 - {{providerName}}",
      "loading": "正在加载 API 密钥...",
      "copyButton": "复制令牌",
    }
  },
  "credentialPage": {
    "quotaLabel": "额度",
    "modelsLabel": "模型列表",
    "sortBy": "排序方式",
    "sortName": "按名称",
    "sortProvider": "按 Provider",
    "tableView": "表格视图",
    "endpoint": "端点",
    "twoEndpoints": "2 个端点",
    "viewMode": "显示模式",
    "listView": "列表视图",
    "cardView": "卡片视图",
    "status": "状态",
    "expiresAt": "到期时间",
    "baseUrl": "API 地址",
    "never": "永不过期",
    "expired": "已过期",
    "empty": "还没有凭证",
    "managing_other": "共 {{count}} 个凭证",
    "emptyTitle": "连接你的第一个 AI",
    "emptyDescription": "用你已有的订阅登录（Claude Code、Codex…），或粘贴 API Key（OpenAI、Anthropic、DeepSeek…）。所有凭证都会出现在这里，路由规则从中选择模型。",
    "sectionOAuth": "OAuth",
    "oauthProtocolDual": "原生同时服务 OpenAI 和 Anthropic 客户端,无需协议转换",
    "oauthProtocolSingle": "原生服务 {{style}} 客户端,其他协议会实时转换",
    "sectionApiKeys": "API Key",
    "fallbackProviderName": "该服务商",
    "unknownError": "未知错误",
    "loadFailed": "加载服务商失败：{{error}}",
    "deleted": "服务商已删除",
    "deleteFailed": "删除服务商失败：{{error}}",
    "toggleFailed": "切换服务商状态失败：{{error}}",
    "proxySwitchLabel": "{{name}} 的代理",
    "proxyOnHint": "代理已开启：{{url}}。点击关闭（会清除该地址）。",
    "proxyOffHint": "未设置代理。点击开启。",
    "proxyEnabledToast": "已为 {{name}} 开启代理",
    "proxyDisabledToast": "已为 {{name}} 关闭代理",
    "proxyToggleFailed": "无法修改 {{name}} 的代理：{{error}}",
    "proxyEnableTitle": "为 {{name}} 开启代理",
    "proxyEnableConfirm": "开启",
    "proxyUrlInvalid": "请输入类似 http://host:port、https://host:port 或 socks5://host:port 的地址。",
    "proxyFromGlobal": "已填入系统设置中的常用代理。",
    "proxyEnterUrl": "此凭证要使用的代理地址。",
    "tokenRefreshed": "令牌已刷新",
    "reauthorized": "服务商已重新授权",
    "reauthorizeUnknownIssuer": "无法重新授权：未知该服务商的签发方",
    "refreshFailedTitle": "令牌刷新失败",
    "refreshFailedBody": "刷新 <1>{{name}}</1> 的令牌没有成功。如果凭证已被撤销或完全过期，刷新无法恢复，需要重新授权并再次登录。重新授权会原地覆盖该凭证，沿用同一个服务商，路由规则和模型 Key 都不受影响。",
    "dismiss": "忽略",
    "reauthorize": "重新授权"
  },
  "apiKeyModal": {
    "title": "API 密钥",
    "description": "您的身份验证令牌：",
    "clickToCopy": "点击复制令牌",
    "copyButton": "复制令牌"
  },
  "sharingKeys": {
    "permission": {
      "column": "权限",
      "quotaRead": "读取额度",
      "quotaReadHint": "允许此账号读取 /tingly/team/quota 额度中继。按账号独立，默认关闭。",
      "unknownHint": "由更新版本授予；此处不可编辑。",
      "granted": "已授予权限",
      "revoked": "已撤销权限",
      "updateFailed": "更新权限失败"
    },
    "phone": {
      "keyActions": "{{name}} 的操作"
    },
    "title": "Team 密钥",
    "createToken": "创建令牌",
    "createDialogTitle": "创建 Team 密钥",
    "displayName": "显示名称",
    "displayNamePlaceholder": "例如：Team Alpha Key",
    "displayNameHelper": "为此 Team 密钥起一个便于识别的名称",
    "deleteToken": "删除令牌",
    "deleteConfirm": "确定要删除令牌 \"{{name}}\" 吗？此操作无法撤销。",
    "nameRequired": "显示名称为必填项",
    "createSuccess": "令牌创建成功",
    "createFailed": "创建令牌失败",
    "deleteSuccess": "令牌删除成功",
    "deleteFailed": "删除令牌失败",
    "copiedToClipboard": "令牌已复制到剪贴板",
    "copyFailed": "复制密钥失败",
    "revealFailed": "无法读取密钥",
    "hostTooOld": "该主机的 tingly-box 版本过旧，无法在这里管理它的密钥，请先升级。",
    "disabled": "令牌已停用",
    "enabled": "令牌已启用",
    "updateFailed": "更新令牌失败",
    "moveToken": "移动密钥",
    "destinationTeam": "目标 Team",
    "noDestinationTeam": "没有其他已启用的 Team",
    "moveHelper": "移动 {{name}}，原密钥不会轮换。",
    "moveSuccess": "密钥已移动到新的 Team",
    "moveFailed": "移动密钥失败",
    "teamKeysTitle": "Team 密钥",
    "allSubtitle": "所有 Team 的密钥，按 Team 分组 — 共 {{teams}} 个 Team，{{keys}} 个密钥。",
    "openTeam": "打开 Team",
    "emptyTeam": "该 Team 还没有 Team 密钥。",
    "loadFailed": "加载 Team 密钥失败",
    "createDisabledTeam": "该 Team 已停用，请先启用再创建 Team 密钥。",
    "overview": {
      "count_other": "{{count}} 个 Key",
      "expand": "展开全部 Key",
      "collapse": "收起 Key",
      "empty": "该 Team 还没有 Key，为每位要分发的人创建一个。"
    },
    "table": {
      "name": "名称",
      "user": "用户",
      "token": "密钥",
      "status": "状态",
      "created": "创建时间",
      "lastUsed": "最近使用",
      "actions": "操作",
      "empty": "还没有 Team 密钥。创建一个即可向团队分享模型访问。",
      "hide": "隐藏",
      "show": "显示",
      "copy": "复制",
      "active": "已启用",
      "inactive": "已停用",
      "moveTooltip": "移动到其他 Team",
      "limitsTooltip": "此人的限额",
      "deleteTooltip": "删除密钥"
    }
  },
  "teams": {
    "accessTitle": "Team 访问",
    "keyScopeSummary": "{{team}}（{{slug}}）的 Team 密钥仅可访问 /tingly/team 与 /tingly/team/v1，不能访问其他 Team、场景端点或管理 API。",
    "allKeysScopeSummary": "每个 Team 密钥只对其所属 Team 生效，通过 /tingly/team 与 /tingly/team/v1 访问。移动到其他 Team 会立即生效，密钥本身不变。",
    "keyScopeInfoLabel": "Team 密钥访问范围",
    "editTeam": "Team 设置",
    "name": "Team 名称",
    "inactive": "已停用",
    "disabledHint": "此 Team 已停用；重新启用前，其 Team 密钥无法访问模型接口。",
    "enableTeam": "启用 Team",
    "disableTeam": "停用 Team",
    "deleteTeam": "删除 Team",
    "duplicateTeam": "复制 Team",
    "duplicateTitle": "复制 Team",
    "duplicateDescription": "创建一个新 Team,沿用相同的模型路由。Team 密钥不会被复制,新 Team 没有任何密钥。{{team}} 保持不变。",
    "duplicated": "Team 已复制",
    "duplicateFailed": "复制 Team 失败",
    "remote": {
      "hostState": "{{host}}（{{state}}）：主机连上后即可使用此 Team 页面",
      "openHost": "打开主机",
      "missing": "{{host}} 上已没有这个 Team。可以把它从主机的 Team 列表中移除，或检查主机。",
      "baseUrlUnknown": "成员要通过 {{host}} 自己的地址访问这个 Team，本机不知道该地址。请在主机页设置 Team 地址。"
    },
    "deleteConfirm": "删除 {{team}} 及其模型路由？请先移动或删除它的全部 Team 密钥。",
    "loadFailed": "加载 Team 失败",
    "saveFailed": "保存 Team 失败",
    "createSuccess": "Team 已创建",
    "updateSuccess": "Team 已更新",
    "deleteSuccess": "Team 已删除",
    "deleteFailed": "Team 仍有 Team 密钥，无法删除",
    "enabled": "Team 已启用",
    "disabled": "Team 已停用",
    "guide": {
      "trigger": "Team 使用说明",
      "title": "Team 使用说明",
      "subtitle": "第 {{current}} 步，共 {{total}} 步",
      "previous": "上一步",
      "next": "下一步",
      "gotIt": "知道了！",
      "steps": {
        "usage": {
          "title": "Team 是做什么用的",
          "content": "Team 是这个实例里一块独立的空间——有自己的规则、Team 密钥和用量，与其他场景、其他 Team 都是分开的。",
          "bullet1": "把模型访问权交给某个群体（客户、子团队、外部应用），而不必分享你的主配置。",
          "bullet2": "在下方为这个 Team 添加规则，方式和其他场景页一样。"
        },
        "isolation": {
          "title": "它是怎么被隔离的",
          "content": "一个 Team 密钥只能绑定一个 Team，且只能访问 /tingly/team[/v1]。",
          "bullet1": "移动密钥或停用 Team，都会立即生效。",
          "bullet2": "全局 model token 不受 Team 范围限制，仍拥有完整访问权限。"
        },
        "keys": {
          "title": "配置 Team 密钥",
          "content": "点击上方的\"Team 密钥\"按钮，为这个 Team 创建一个。",
          "bullet1": "起个名称，复制 tb-share-… 开头的密钥（仅显示一次）。",
          "bullet2": "之后可以随时移动到另一个 Team，无需重新生成。"
        },
        "principles": {
          "title": "怎么用",
          "content": "让客户端指向这个 Team 的 Base URL，用它的 Team 密钥作为 API Key。",
          "bullet1": "Base URL 和 API Key 都在上方的 Team Access 面板里。",
          "bullet2": "请求会按下方的规则路由——只有添加到规则里的模型才能被访问。"
        }
      }
    }
  },
  "accessControl": {
    "pageTitle": "访问控制",
    "pageDescription": "管理您的控制面板和 API 访问的身份验证令牌。",
    "userToken": {
      "title": "用户令牌（控制面板）",
      "description": "此令牌保护对 Web 控制面板的访问。请保持安全，不要与 API 用户分享。",
      "resetToken": "重置用户令牌",
      "resetTitle": "重置用户令牌",
      "resetConfirm": "您确定要重置您的用户令牌吗？",
      "resetPoints": {
        "new": "将生成一个新的随机令牌",
        "session": "您当前的会话将自动更新",
        "other": "任何其他浏览器/设备都需要重新登录",
        "stop": "旧令牌将立即停止工作"
      },
      "resetWarning": "重置前请确保您可以访问此设备。",
      "resetCancel": "取消",
      "resetConfirmButton": "重置",
      "resetSuccess": "用户令牌重置成功",
      "resetSuccessMessage": "您的新用户令牌已生成并保存到您的会话中。",
      "saved": "我已经保存了我的令牌",
      "pullToken": "从服务器拉取最新令牌"
    },
    "modelToken": {
      "title": "模型令牌（API 代理）",
      "description": "与需要 LLM 端点 API 访问权限的用户分享此令牌。",
      "sharing": "与需要访问 LLM API 的 API 用户分享模型令牌（上方）。请保密用户令牌。",
      "resetToken": "重置模型令牌",
      "resetTitle": "重置模型令牌",
      "resetConfirm": "您确定要重置模型令牌吗？",
      "resetPoints": {
        "new": "将生成一个新的随机令牌",
        "stop": "旧令牌将立即停止工作 - 所有 API 客户端都需要更新"
      },
      "resetWarning": "重置前请确保已通知所有 API 客户端。",
      "resetCancel": "取消",
      "resetConfirmButton": "重置",
      "resetSuccess": "模型令牌重置成功",
      "resetSuccessMessage": "您的新模型令牌已生成。请确保更新您的 API 客户端。",
      "saved": "我已经更新了我的客户端",
      "pullToken": "从服务器拉取最新令牌"
    },
    "mcpToken": {
      "title": "MCP 令牌（MCP Profile）",
      "description": "交给连接 MCP Profile的 Agent（Claude Code、Codex、OpenCode）使用。它只能访问 MCP Profile的端点，不能访问其他任何接口。",
      "resetToken": "重置 MCP 令牌",
      "resetTitle": "重置 MCP 令牌",
      "resetConfirm": "您确定要重置 MCP 令牌吗？",
      "resetPoints": {
        "new": "将生成一个新的随机令牌",
        "stop": "旧令牌将立即停止工作 - 用它注册的 Agent 都需要换成新令牌"
      },
      "resetWarning": "重置后请在 Agent 中重新注册 MCP Profile。",
      "resetCancel": "取消",
      "resetConfirmButton": "重置",
      "resetSuccess": "MCP 令牌重置成功",
      "resetSuccessMessage": "新的 MCP 令牌已生成。请到 MCP Profile页面重新复制注册命令。",
      "saved": "我已经更新了 Agent"
    },
    "securityInfo": {
      "title": "令牌安全",
      "description": "了解用户令牌和模型令牌的区别：",
      "point1": "用户令牌：保护 Web 控制面板和管理功能",
      "point2": "模型令牌：API 客户端用于访问 LLM 端点（/openai/*、/anthropic/*、/tingly/*）",
      "point3": "与 API 用户分享模型令牌，但绝不分享用户令牌"
    },
    "copy": "复制",
    "copied": "已复制！",
    "resetting": "重置中...",
    "viewFullToken": "查看完整令牌",
    "fullTokenWarning": "请保护好您的令牌。任何拥有此令牌的人都可以访问您的控制面板。",
    "secure": "令牌是安全的（随机生成）",
    "warning": {
      "default": "您正在使用默认的用户令牌。这是一个安全风险！",
      "description": "默认令牌是公开的，应替换为安全的随机令牌。",
      "resetNow": "立即重置"
    },
    "success": {
      "title": "令牌重置成功",
      "message": "您的新用户令牌已生成并保存到您的会话中。请确保安全保存。",
      "saved": "我已经保存了我的令牌"
    }
  },
  "credentialsSection": {
    "system": {
      "title": "系统",
      "subtitle": "Tingly Box 发给用户、客户端和智能体的令牌与密钥",
      "emptyTitle": "没有系统凭证",
      "emptyDescription": "Tingly Box 首次启动时会生成访问令牌。"
    },
    "tools": {
      "title": "工具",
      "subtitle": "工具、机器人和 MCP 服务使用的密钥",
      "emptyTitle": "还没有工具凭证",
      "emptyDescription": "设置网页搜索、机器人或 MCP 服务后，密钥会出现在这里。",
      "setUpWebSearch": "设置网页搜索",
      "connectBot": "连接机器人"
    },
    "count_one": "{{count}} 个凭证",
    "count_other": "{{count}} 个凭证",
    "groups": {
      "access": "访问令牌",
      "sharing": "共享密钥",
      "remote": "远程主机",
      "signing": "签名密钥",
      "webtool": "网页搜索",
      "mcp": "MCP 服务",
      "bot": "IM 机器人",
      "github": "Projects"
    },
    "columns": {
      "status": "状态",
      "name": "名称",
      "usedBy": "用于",
      "value": "值",
      "lastUsed": "最近使用",
      "actions": "操作"
    },
    "status": {
      "set": "已设置",
      "unset": "未设置",
      "invalid": "无效"
    },
    "names": {
      "user_token": "用户令牌",
      "model_token": "模型令牌",
      "mcp_token": "MCP 令牌",
      "jwt_secret": "JWT 密钥",
      "api_token_secret": "共享密钥签名密钥",
      "sharing_key": "共享密钥",
      "github": "GitHub（gh 登录）",
      "mcp_oauth_secret": "OAuth 客户端密钥"
    },
    "usedBy": {
      "user_token": "网页登录、控制 API",
      "model_token": "网关：智能体、Claude Code、Projects",
      "mcp_token": "MCP 客户端",
      "jwt_secret": "旧版令牌接口",
      "api_token_secret": "共享密钥",
      "sharing_key": "团队访问网关",
      "remote_host": "{{name}} 上的 Projects",
      "webtool_key": "网页工具",
      "mcp_header": "MCP 服务 {{name}}",
      "mcp_env": "MCP 服务 {{name}}",
      "mcp_oauth_secret": "MCP 服务 {{name}}",
      "bot_secret": "{{platform}} 机器人",
      "github": "推送、PR、Issue"
    },
    "botFields": {
      "token": "机器人令牌",
      "clientId": "App ID",
      "clientSecret": "App Secret"
    },
    "flags": {
      "token": "令牌",
      "password": "密码",
      "passphrase": "密钥口令"
    },
    "value": {
      "unset": "未设置",
      "set": "已设置，不显示",
      "hidden": "已隐藏，不显示",
      "github": "已通过 gh 登录",
      "flags": "已设置{{flags}}"
    },
    "lastUsedAt": "{{when}} 使用",
    "actions": {
      "reveal": "显示",
      "copy": "复制",
      "rotate": "轮换",
      "edit": "编辑",
      "set": "设置",
      "test": "测试",
      "testing": "测试中…",
      "more": "{{name}} 的更多操作"
    },
    "openIn": {
      "access": "在访问控制中打开",
      "sharing": "在团队密钥中打开",
      "remote": "打开远程主机",
      "mcp": "在 MCP 工具中打开",
      "bot": "打开机器人页面"
    },
    "revealConfirm": {
      "title": "显示「{{name}}」？",
      "copyTitle": "复制「{{name}}」？",
      "description": "完整的值只会发送到此浏览器一次，并记入审计日志。"
    },
    "revealing": "正在显示…",
    "revealedNote": "刚刚显示 · 已记入审计日志",
    "rotateConfirm": {
      "title": "轮换「{{name}}」？",
      "body": "会生成一个新值，只显示一次。",
      "usedBy": "用于：{{usedBy}}",
      "stops": "仍在使用旧值的地方会失效",
      "userToken": "此浏览器会切换到新令牌，其他已登录的浏览器会退出登录",
      "audit": "这次轮换会记入审计日志。"
    },
    "rotating": "正在轮换…",
    "rotated": {
      "title": "「{{name}}」已轮换",
      "message": "完整的值只在这里显示这一次，请保存到需要的地方。",
      "saved": "我已保存"
    },
    "test": {
      "ok": "测试通过（{{ms}} 毫秒）",
      "connected": "测试通过",
      "failed": "测试失败：{{error}}"
    },
    "copied": "已复制",
    "copyFailed": "复制失败",
    "close": "关闭",
    "cancel": "取消",
    "loadFailed": "无法加载凭证",
    "revealFailed": "无法显示此凭证",
    "rotateFailed": "无法轮换此凭证"
  }
};
