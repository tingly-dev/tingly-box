import {
    Box,
    Collapse,
    Divider,
    FormControl,
    MenuItem,
    Select,
    IconButton,
    InputAdornment,
    Stack,
    Switch,
    TextField,
    Tooltip,
    Typography,
} from '@mui/material';
import { InfoOutlined as InfoOutlinedIcon } from '@/components/icons';
import { ExpandMore as ExpandMoreIcon } from '@/components/icons';
import { AdvancedSection } from '@/components/AdvancedSection';
import React from 'react';
import { useTranslation } from 'react-i18next';
import { type AppLanguage } from '@/i18n';
import { useAppLanguage } from '@/hooks/useAppLanguage';
import { has1M, with1M } from '@/components/rule-card/modelNameUtils';
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';

// ClaudeCodePrefs mirrors the Go struct in internal/agent/prefs.go.
// Keys are the literal Claude Code env var names so the object can be
// dropped straight into JSON.stringify({env: prefs}) and round-tripped
// through the backend without an intermediate mapping layer.
export interface ClaudeCodePrefs {
    ANTHROPIC_MODEL?: string;
    ANTHROPIC_DEFAULT_HAIKU_MODEL?: string;
    ANTHROPIC_DEFAULT_SONNET_MODEL?: string;
    ANTHROPIC_DEFAULT_OPUS_MODEL?: string;
    ANTHROPIC_DEFAULT_FABLE_MODEL?: string;
    CLAUDE_CODE_SUBAGENT_MODEL?: string;

    API_TIMEOUT_MS?: string;
    CLAUDE_CODE_MAX_OUTPUT_TOKENS?: string;
    MAX_THINKING_TOKENS?: string;
    BASH_DEFAULT_TIMEOUT_MS?: string;
    BASH_MAX_TIMEOUT_MS?: string;
    MCP_TIMEOUT?: string;
    MCP_TOOL_TIMEOUT?: string;
    MAX_MCP_OUTPUT_TOKENS?: string;

    CLAUDE_CODE_MAX_CONCURRENT_SUBAGENTS?: string;
    CLAUDE_CODE_AUTO_BACKGROUND_TIMEOUT_MS?: string;
    CLAUDE_AUTO_BACKGROUND_TASKS?: string;
    CLAUDE_ASYNC_AGENT_STALL_TIMEOUT_MS?: string;

    CLAUDE_CODE_AUTO_COMPACT_WINDOW?: string;
    CLAUDE_AUTOCOMPACT_PCT_OVERRIDE?: string;

    DISABLE_TELEMETRY?: string;
    DISABLE_ERROR_REPORTING?: string;
    CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC?: string;
    DISABLE_AUTOUPDATER?: string;
    USE_BUILTIN_RIPGREP?: string;

    CLAUDE_CODE_AUTO_MODE_SERVER?: string;

    HTTP_PROXY?: string;
    HTTPS_PROXY?: string;
    NO_PROXY?: string;
}

export type PrefsKey = keyof ClaudeCodePrefs;
export type ClaudeCodeDefaultMode = 'acceptEdits' | 'bypassPermissions' | 'default' | 'delegate' | 'dontAsk' | 'manual' | 'plan' | 'auto';
export type Group = 'behavior' | 'model' | 'limits' | 'switches' | 'network';
export type Kind = 'model' | 'int' | 'text' | 'bool';

// ── Field structure (language-agnostic) ────────────────────────────────
// Adding a new env: append a row here AND add entries in FIELDS_TEXT_ZH /
// FIELDS_TEXT_EN / FIELDS_TEXT_RU below (TS will flag the missing keys).

export interface FieldStruct {
    envName: PrefsKey;
    group: Group;
    kind: Kind;
    unit?: string;
    advanced?: boolean; // Mark advanced fields that should be collapsed by default
    offValue?: string; // What a bool writes when switched off; default '' = not written
}

// Shared layout primitives for the main Apply Config form and profile
// overrides. Keeping the same label / key / control axes makes both surfaces
// read as one configuration system instead of two unrelated forms.
export const CLAUDE_CONFIG_ROW_COLUMNS = {
    xs: 'minmax(0, 1fr)',
    md: '180px minmax(220px, 320px) minmax(260px, 1fr)',
} as const;

export const CLAUDE_CONFIG_KEY_SX = {
    display: 'inline-flex',
    maxWidth: '100%',
    px: 0.75,
    py: 0.25,
    borderRadius: radius.chip,
    bgcolor: 'action.hover',
    fontFamily: fontMono,
    fontSize: fontSizes.micro,
    lineHeight: 1.5,
    color: 'text.secondary',
    whiteSpace: 'nowrap',
    overflow: 'hidden',
    textOverflow: 'ellipsis',
} as const;

export const CLAUDE_CODE_FIELD_STRUCT: FieldStruct[] = [
    // Context compaction is the first runtime setting in both config lists.
    { envName: 'CLAUDE_CODE_AUTO_COMPACT_WINDOW', group: 'model', kind: 'int', unit: 'tokens', advanced: false },
    { envName: 'CLAUDE_AUTOCOMPACT_PCT_OVERRIDE', group: 'model', kind: 'int', unit: '%', advanced: false },
    // Models (always visible - most commonly adjusted)
    { envName: 'ANTHROPIC_MODEL', group: 'model', kind: 'model', advanced: false },
    { envName: 'ANTHROPIC_DEFAULT_HAIKU_MODEL', group: 'model', kind: 'model', advanced: false },
    { envName: 'ANTHROPIC_DEFAULT_SONNET_MODEL', group: 'model', kind: 'model', advanced: false },
    { envName: 'ANTHROPIC_DEFAULT_OPUS_MODEL', group: 'model', kind: 'model', advanced: false },
    { envName: 'ANTHROPIC_DEFAULT_FABLE_MODEL', group: 'model', kind: 'model', advanced: false },
    { envName: 'CLAUDE_CODE_SUBAGENT_MODEL', group: 'model', kind: 'model', advanced: false },
    { envName: 'CLAUDE_CODE_MAX_OUTPUT_TOKENS', group: 'model', kind: 'int', unit: 'tokens', advanced: false },
    // Limits (advanced - rarely changed)
    { envName: 'API_TIMEOUT_MS', group: 'limits', kind: 'int', unit: 'ms', advanced: true },
    { envName: 'MAX_THINKING_TOKENS', group: 'limits', kind: 'int', unit: 'tokens', advanced: true },
    { envName: 'BASH_DEFAULT_TIMEOUT_MS', group: 'limits', kind: 'int', unit: 'ms', advanced: true },
    { envName: 'BASH_MAX_TIMEOUT_MS', group: 'limits', kind: 'int', unit: 'ms', advanced: true },
    { envName: 'MCP_TIMEOUT', group: 'limits', kind: 'int', unit: 'ms', advanced: true },
    { envName: 'MCP_TOOL_TIMEOUT', group: 'limits', kind: 'int', unit: 'ms', advanced: true },
    { envName: 'MAX_MCP_OUTPUT_TOKENS', group: 'limits', kind: 'int', unit: 'tokens', advanced: true },
    // Subagent concurrency (commonly adjusted - the Task-tool parallelism knob)
    { envName: 'CLAUDE_CODE_MAX_CONCURRENT_SUBAGENTS', group: 'limits', kind: 'int', unit: 'subagents', advanced: false },
    { envName: 'CLAUDE_CODE_AUTO_BACKGROUND_TIMEOUT_MS', group: 'limits', kind: 'int', unit: 'ms', advanced: true },
    { envName: 'CLAUDE_ASYNC_AGENT_STALL_TIMEOUT_MS', group: 'limits', kind: 'int', unit: 'ms', advanced: true },
    { envName: 'CLAUDE_AUTO_BACKGROUND_TASKS', group: 'switches', kind: 'bool', advanced: true },
    // Switches (advanced - usually don't need to change)
    { envName: 'DISABLE_TELEMETRY', group: 'switches', kind: 'bool', advanced: true },
    { envName: 'DISABLE_ERROR_REPORTING', group: 'switches', kind: 'bool', advanced: true },
    { envName: 'CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC', group: 'switches', kind: 'bool', advanced: true },
    { envName: 'DISABLE_AUTOUPDATER', group: 'switches', kind: 'bool', advanced: true },
    { envName: 'USE_BUILTIN_RIPGREP', group: 'switches', kind: 'bool', advanced: true },
    // Auto mode server review: a top-level row (AutoModeServerSection), not in
    // Advanced. Off writes an explicit '0' — unset would let Claude Code ask
    // the server, which the gateway can't answer.
    { envName: 'CLAUDE_CODE_AUTO_MODE_SERVER', group: 'behavior', kind: 'bool', offValue: '0' },
    // Network proxy (advanced - rarely needed)
    { envName: 'HTTP_PROXY', group: 'network', kind: 'text', advanced: true },
    { envName: 'HTTPS_PROXY', group: 'network', kind: 'text', advanced: true },
    { envName: 'NO_PROXY', group: 'network', kind: 'text', advanced: true },
];

// ── Localized text bundles ─────────────────────────────────────────────
// Kept inline rather than in i18n/locales/* — the strings are dense, dev-
// facing, and likely to churn as we tune the wording. Parallel per-language
// maps avoid the i18n locale file becoming a junk drawer.

export interface FieldText {
    label: string;
    purpose: string;
    tooltip: string;
    placeholder?: string;
}

type FieldTextMap = Record<PrefsKey, FieldText>;

const FIELDS_TEXT_ZH: FieldTextMap = {
    ANTHROPIC_MODEL: {
        label: '默认模型',
        purpose: '未指定具体场景时使用的兜底模型',
        tooltip: 'Claude Code 在没有专门路由时回退到这个模型。tb 通常映射到 cc。',
        placeholder: 'cc',
    },
    ANTHROPIC_DEFAULT_HAIKU_MODEL: {
        label: 'Haiku 槽位',
        purpose: '轻量调用（如生成 commit message、文件摘要）使用的模型',
        tooltip: 'Claude Code 内部对一些便宜的辅助调用走 haiku 槽位。tb 把它路由到 haiku。',
        placeholder: 'haiku',
    },
    ANTHROPIC_DEFAULT_SONNET_MODEL: {
        label: 'Sonnet 槽位',
        purpose: '主力槽位 — 大部分对话和代码生成走这里',
        tooltip: 'Claude Code 的默认主力。除非显式选其他模型，正常会话都用 sonnet 槽位。',
        placeholder: 'sonnet',
    },
    ANTHROPIC_DEFAULT_OPUS_MODEL: {
        label: 'Opus 槽位',
        purpose: '复杂推理（如 plan 模式、深度分析）使用的模型',
        tooltip: '相对昂贵但更强的推理模型。Claude Code 在显式调用 opus 时使用。',
        placeholder: 'opus',
    },
    ANTHROPIC_DEFAULT_FABLE_MODEL: {
        label: 'Fable 槽位',
        purpose: '选择 fable 别名时使用的模型',
        tooltip: 'Claude Code 的 fable 别名对应的模型。tb 把它路由到 fable。',
        placeholder: 'fable',
    },
    CLAUDE_CODE_SUBAGENT_MODEL: {
        label: '子 Agent 模型',
        purpose: '通过 Task 工具派生的子 Agent 使用的模型',
        tooltip: '子 Agent 用于并发研究、独立子任务。可以单独指定一个更便宜或更强的模型。',
        placeholder: 'subagent',
    },
    API_TIMEOUT_MS: {
        label: 'API 请求超时',
        purpose: '单次 API 请求最长等待时间',
        tooltip: '官方默认 120000 (2 分钟)。tb 走代理常有长任务，推荐拉到 3000000 (50 分钟)。',
        placeholder: '3000000',
    },
    CLAUDE_CODE_MAX_OUTPUT_TOKENS: {
        label: '最大输出 token',
        purpose: '单条回复输出的 token 上限',
        tooltip: '太小可能被截断，太大会浪费配额。tb 推荐 32000。',
        placeholder: '32000',
    },
    MAX_THINKING_TOKENS: {
        label: '思考 token 预算',
        purpose: 'Extended Thinking 模式下的思考 token 上限',
        tooltip: '留空表示用模型默认值。仅对支持 thinking 的模型有效。',
        placeholder: '(空 = 模型默认)',
    },
    BASH_DEFAULT_TIMEOUT_MS: {
        label: 'Bash 默认超时',
        purpose: 'Bash 工具单次执行的默认超时',
        tooltip: '官方默认 120000。长跑脚本（如 npm install）若超时可以调高。',
        placeholder: '120000',
    },
    BASH_MAX_TIMEOUT_MS: {
        label: 'Bash 最大超时',
        purpose: 'Bash 工具允许指定的最长超时',
        tooltip: 'Claude 自己设置 timeout 时的上限。',
        placeholder: '600000',
    },
    MCP_TIMEOUT: {
        label: 'MCP 连接超时',
        purpose: 'MCP server 启动/响应的超时',
        tooltip: '官方默认 30000。MCP server 启动慢可以调高。',
        placeholder: '30000',
    },
    MCP_TOOL_TIMEOUT: {
        label: 'MCP 工具超时',
        purpose: '单次 MCP 工具调用的超时',
        tooltip: '官方默认 10000。',
        placeholder: '10000',
    },
    MAX_MCP_OUTPUT_TOKENS: {
        label: 'MCP 输出上限',
        purpose: 'MCP 工具单次返回内容的 token 上限',
        tooltip: '官方默认 8192。超过会被截断。',
        placeholder: '8192',
    },
    CLAUDE_CODE_MAX_CONCURRENT_SUBAGENTS: {
        label: '子 Agent 并发数',
        purpose: '同时运行的子 Agent 数量上限',
        tooltip: '官方默认 20。达到上限后，新的子 Agent 会被拒绝并提示稍后再试。调低可以限制并发和用量。',
        placeholder: '20',
    },
    CLAUDE_CODE_AUTO_BACKGROUND_TIMEOUT_MS: {
        label: '自动转后台等待上限',
        purpose: '前台长命令最多等待多久',
        tooltip: '单位毫秒，不低于 2000。仅在自动后台化生效时起作用；留空表示不额外限制。',
    },
    CLAUDE_ASYNC_AGENT_STALL_TIMEOUT_MS: {
        label: '子 Agent 卡死超时',
        purpose: '子 Agent 多久没有进展就判定为卡死并终止',
        tooltip: '官方默认 600000（10 分钟）。计时器在每次收到流式进展事件时重置；超时会中止该子 Agent 并把卡死信息报告给主对话。',
        placeholder: '600000',
    },
    CLAUDE_AUTO_BACKGROUND_TASKS: {
        label: '自动后台化子 Agent',
        purpose: '强制开启长任务自动转后台',
        tooltip: '开启后，运行约 2 分钟以上的子 Agent 会被强制自动转入后台执行。',
    },
    CLAUDE_CODE_AUTO_COMPACT_WINDOW: {
        label: '自动压缩窗口',
        purpose: '上下文自动压缩的目标窗口大小',
        tooltip: 'tb 默认 200000（1M 模型自动调整为 1000000）。当触发自动压缩时，会保留最近的 N 个 token。调高可以保留更多上下文，但会占用更多配额。',
        placeholder: '200000',
    },
    CLAUDE_AUTOCOMPACT_PCT_OVERRIDE: {
        label: '自动压缩阈值',
        purpose: '上下文自动压缩的触发百分比',
        tooltip: 'tb 默认 80。当上下文使用率达到该百分比时触发自动压缩。调低则更早压缩，调高则更晚。设为 0 禁用。',
        placeholder: '80',
    },
    DISABLE_TELEMETRY: {
        label: '禁用遥测',
        purpose: '关闭 Anthropic 官方遥测上报',
        tooltip: 'tb 默认开启此项以保护内网/隐私环境。',
    },
    DISABLE_ERROR_REPORTING: {
        label: '禁用错误上报',
        purpose: '关闭异常自动上报到 Anthropic',
        tooltip: 'tb 默认开启此项。',
    },
    CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC: {
        label: '禁用非必要流量',
        purpose: '关闭所有非业务请求（更新检查、提示、统计等）',
        tooltip: '最干净的模式，只保留模型调用本身。tb 默认开启。',
    },
    DISABLE_AUTOUPDATER: {
        label: '禁用自动更新',
        purpose: 'Claude Code 不再自动检查/下载新版本',
        tooltip: '通常用于固定版本的部署环境。',
    },
    USE_BUILTIN_RIPGREP: {
        label: '使用内置 ripgrep',
        purpose: 'Claude Code 自带的 ripgrep 优先于系统 PATH',
        tooltip: '官方默认开启。仅在需要用系统自定义 ripgrep 时关闭。',
    },
    CLAUDE_CODE_AUTO_MODE_SERVER: {
        label: '服务端审查',
        purpose: 'auto 模式下由 Anthropic 服务端审查工具调用',
        tooltip: 'tb 默认关闭（0）：Claude Code 自己发送分类器请求，经 tb 网关路由，由上游供应商按 token 计费。开启（1）需要 Anthropic 原生上游，且网关把审查请求与结果原样透传，否则会回退并出现“会话不符合条件”提示。',
    },
    HTTP_PROXY: {
        label: 'HTTP 代理',
        purpose: 'Claude Code 发出 HTTP 请求时使用的代理地址',
        tooltip: '格式：http://host:port。留空则继承系统代理设置。注意：系统代理不会自动排除 localhost，可能导致向本地网关发起的请求被代理拦截而 502。',
        placeholder: 'http://proxy.example.com:8080',
    },
    HTTPS_PROXY: {
        label: 'HTTPS 代理',
        purpose: 'Claude Code 发出 HTTPS 请求时使用的代理地址',
        tooltip: '格式：http://host:port 或 https://host:port。留空则继承系统代理设置。',
        placeholder: 'http://proxy.example.com:8080',
    },
    NO_PROXY: {
        label: '代理排除列表',
        purpose: '不走代理的主机/域名列表',
        tooltip: '逗号分隔，如 "localhost,127.0.0.1,::1"。tb 启动时会自动把 localhost/127.0.0.1/::1 追加进来，即使此处留空也会生效。建议留空（由 tb 自动管理），仅在需要额外排除内网域名时填写。',
        placeholder: 'localhost,127.0.0.1,::1',
    },
};

const FIELDS_TEXT_EN: FieldTextMap = {
    ANTHROPIC_MODEL: {
        label: 'Default model',
        purpose: 'Fallback model used when no specific slot applies',
        tooltip: 'What Claude Code reaches for when no specialized routing matches. tb typically maps this to cc.',
        placeholder: 'cc',
    },
    ANTHROPIC_DEFAULT_HAIKU_MODEL: {
        label: 'Haiku slot',
        purpose: 'Lightweight tasks like commit messages and summaries',
        tooltip: 'Claude Code routes cheap auxiliary calls to the haiku slot. tb points it at haiku.',
        placeholder: 'haiku',
    },
    ANTHROPIC_DEFAULT_SONNET_MODEL: {
        label: 'Sonnet slot',
        purpose: 'Workhorse slot — most chat and code generation lands here',
        tooltip: "Claude Code's default. Unless you pick another model explicitly, normal sessions use the sonnet slot.",
        placeholder: 'sonnet',
    },
    ANTHROPIC_DEFAULT_OPUS_MODEL: {
        label: 'Opus slot',
        purpose: 'Heavier reasoning (plan mode, deep analysis)',
        tooltip: 'More expensive but stronger model. Claude Code uses it when opus is explicitly requested.',
        placeholder: 'opus',
    },
    ANTHROPIC_DEFAULT_FABLE_MODEL: {
        label: 'Fable slot',
        purpose: 'Model used when the fable alias is selected',
        tooltip: 'The model behind the fable alias in Claude Code. tb points it at fable.',
        placeholder: 'fable',
    },
    CLAUDE_CODE_SUBAGENT_MODEL: {
        label: 'Sub-agent model',
        purpose: 'Model used by sub-agents spawned via the Task tool',
        tooltip: 'Sub-agents handle parallel research and independent subtasks. You can give them a cheaper or stronger model.',
        placeholder: 'subagent',
    },
    API_TIMEOUT_MS: {
        label: 'API request timeout',
        purpose: 'Maximum time to wait for a single API response',
        tooltip: 'Anthropic default is 120000 (2 min). Long-running proxied tasks under tb usually want this bumped to 3000000 (50 min).',
        placeholder: '3000000',
    },
    CLAUDE_CODE_MAX_OUTPUT_TOKENS: {
        label: 'Max output tokens',
        purpose: 'Upper bound on tokens in a single response',
        tooltip: 'Too small truncates; too large wastes quota. tb recommends 32000.',
        placeholder: '32000',
    },
    MAX_THINKING_TOKENS: {
        label: 'Thinking token budget',
        purpose: 'Token budget for Extended Thinking',
        tooltip: 'Leave blank to use the model default. Only meaningful for thinking-capable models.',
        placeholder: '(blank = model default)',
    },
    BASH_DEFAULT_TIMEOUT_MS: {
        label: 'Bash default timeout',
        purpose: 'Default timeout for a single Bash tool call',
        tooltip: 'Anthropic default is 120000. Raise it if long scripts (e.g. npm install) tend to time out.',
        placeholder: '120000',
    },
    BASH_MAX_TIMEOUT_MS: {
        label: 'Bash max timeout',
        purpose: 'Ceiling for any Bash timeout Claude requests',
        tooltip: 'The upper limit when Claude sets its own timeout on a Bash call.',
        placeholder: '600000',
    },
    MCP_TIMEOUT: {
        label: 'MCP connect timeout',
        purpose: 'Timeout for MCP server startup and responses',
        tooltip: 'Anthropic default is 30000. Raise it for slow-starting MCP servers.',
        placeholder: '30000',
    },
    MCP_TOOL_TIMEOUT: {
        label: 'MCP tool timeout',
        purpose: 'Timeout for a single MCP tool invocation',
        tooltip: 'Anthropic default is 10000.',
        placeholder: '10000',
    },
    MAX_MCP_OUTPUT_TOKENS: {
        label: 'MCP output cap',
        purpose: 'Max tokens returned from one MCP tool call',
        tooltip: 'Anthropic default is 8192. Anything larger is truncated.',
        placeholder: '8192',
    },
    CLAUDE_CODE_MAX_CONCURRENT_SUBAGENTS: {
        label: 'Subagent concurrency',
        purpose: 'Max number of subagents running at once',
        tooltip: 'Claude Code defaults to 20. Beyond the limit new subagents are refused with a retry-later message. Lower it to cap parallelism and spend.',
        placeholder: '20',
    },
    CLAUDE_CODE_AUTO_BACKGROUND_TIMEOUT_MS: {
        label: 'Auto-background wait cap',
        purpose: 'How long a foreground command may run before it is handled in the background',
        tooltip: 'Milliseconds, minimum 2000. Only applies where auto-backgrounding is active; leave empty for no extra cap.',
    },
    CLAUDE_ASYNC_AGENT_STALL_TIMEOUT_MS: {
        label: 'Subagent stall timeout',
        purpose: 'How long a subagent can go without progress before it is aborted',
        tooltip: 'Anthropic default is 600000 (10 min). The timer resets on every streaming progress event; a stall past this window aborts the subagent and reports it to the parent conversation.',
        placeholder: '600000',
    },
    CLAUDE_AUTO_BACKGROUND_TASKS: {
        label: 'Force auto-background subagents',
        purpose: 'Force-enable automatic backgrounding of long-running subagents',
        tooltip: 'When on, subagents running for roughly 2+ minutes are automatically moved to the background.',
    },
    CLAUDE_CODE_AUTO_COMPACT_WINDOW: {
        label: 'Auto-compact window',
        purpose: 'Target window size for context auto-compaction',
        tooltip: 'tb default is 200000 (auto-adjusted to 1000000 for 1M models). When auto-compaction triggers, keeps the most recent N tokens. Higher values preserve more context but consume more quota.',
        placeholder: '200000',
    },
    CLAUDE_AUTOCOMPACT_PCT_OVERRIDE: {
        label: 'Auto-compact threshold',
        purpose: 'Context auto-compact trigger percentage',
        tooltip: 'tb default is 80. Triggers auto-compaction when context usage reaches this %. Lower = earlier compaction, higher = later. Set to 0 to disable.',
        placeholder: '80',
    },
    DISABLE_TELEMETRY: {
        label: 'Disable telemetry',
        purpose: 'Turn off Anthropic-side telemetry reporting',
        tooltip: 'tb enables this by default to keep internal/private deployments quiet.',
    },
    DISABLE_ERROR_REPORTING: {
        label: 'Disable error reporting',
        purpose: 'Turn off automatic crash uploads to Anthropic',
        tooltip: 'tb enables this by default.',
    },
    CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC: {
        label: 'Disable non-essential traffic',
        purpose: 'Suppress update checks, surveys, and other ambient calls',
        tooltip: 'Cleanest mode — only the model calls themselves go out. tb enables this by default.',
    },
    DISABLE_AUTOUPDATER: {
        label: 'Disable auto-updater',
        purpose: 'Stop Claude Code from checking for new versions',
        tooltip: 'Typical for pinned-version deployments.',
    },
    USE_BUILTIN_RIPGREP: {
        label: 'Use built-in ripgrep',
        purpose: "Prefer Claude Code's bundled ripgrep over system PATH",
        tooltip: "On by default. Disable only if you need to use a custom system ripgrep.",
    },
    CLAUDE_CODE_AUTO_MODE_SERVER: {
        label: 'Server-side review',
        purpose: "Let Anthropic's server review tool calls in auto mode",
        tooltip: "Off (0) by default: Claude Code sends its own classifier requests, which tb routes like any other request and your upstream provider bills as tokens. On (1) needs an Anthropic-native upstream with the gateway passing the review request and results through unchanged; otherwise Claude Code falls back and shows a \"session isn't eligible\" notice.",
    },
    HTTP_PROXY: {
        label: 'HTTP proxy',
        purpose: 'Proxy used for outbound HTTP requests from Claude Code',
        tooltip: 'Format: http://host:port. Leave blank to inherit system proxy settings. Note: system proxies do not automatically bypass localhost, which can cause 502s when proxying requests to the local tb gateway.',
        placeholder: 'http://proxy.example.com:8080',
    },
    HTTPS_PROXY: {
        label: 'HTTPS proxy',
        purpose: 'Proxy used for outbound HTTPS requests from Claude Code',
        tooltip: 'Format: http://host:port or https://host:port. Leave blank to inherit system proxy settings.',
        placeholder: 'http://proxy.example.com:8080',
    },
    NO_PROXY: {
        label: 'No-proxy list',
        purpose: 'Comma-separated hosts that bypass the proxy',
        tooltip: 'e.g. "localhost,127.0.0.1,::1". tb automatically appends localhost/127.0.0.1/::1 at startup even if left blank. Leave blank to let tb manage it automatically; only set this if you need to bypass additional internal hosts.',
        placeholder: 'localhost,127.0.0.1,::1',
    },
};

const FIELDS_TEXT_RU: FieldTextMap = {
    ANTHROPIC_MODEL: {
        label: 'Модель по умолчанию',
        purpose: 'Запасная модель, когда ни один специальный слот не подходит',
        tooltip: 'К ней Claude Code обращается, если специализированная маршрутизация не сработала. В tb это обычно cc или tingly/cc-default.',
        placeholder: 'cc',
    },
    ANTHROPIC_DEFAULT_HAIKU_MODEL: {
        label: 'Слот Haiku',
        purpose: 'Лёгкие задачи: сообщения коммитов, краткие сводки',
        tooltip: 'Claude Code направляет дешёвые вспомогательные вызовы в слот haiku. tb указывает на haiku.',
        placeholder: 'haiku',
    },
    ANTHROPIC_DEFAULT_SONNET_MODEL: {
        label: 'Слот Sonnet',
        purpose: 'Основной слот — сюда идёт большая часть диалога и генерации кода',
        tooltip: 'Значение Claude Code по умолчанию. Если явно не выбрана другая модель, обычные сессии используют слот sonnet.',
        placeholder: 'sonnet',
    },
    ANTHROPIC_DEFAULT_OPUS_MODEL: {
        label: 'Слот Opus',
        purpose: 'Сложные рассуждения (режим планирования, глубокий анализ)',
        tooltip: 'Более дорогая, но более сильная модель. Claude Code использует её, когда opus запрошен явно.',
        placeholder: 'opus',
    },
    ANTHROPIC_DEFAULT_FABLE_MODEL: {
        label: 'Слот Fable',
        purpose: 'Модель, используемая при выборе псевдонима fable',
        tooltip: 'Модель, стоящая за псевдонимом fable в Claude Code. tb указывает на fable.',
        placeholder: 'fable',
    },
    CLAUDE_CODE_SUBAGENT_MODEL: {
        label: 'Модель субагента',
        purpose: 'Модель для субагентов, запускаемых инструментом Task',
        tooltip: 'Субагенты ведут параллельные исследования и независимые подзадачи. Им можно назначить более дешёвую или более сильную модель.',
        placeholder: 'subagent',
    },
    API_TIMEOUT_MS: {
        label: 'Таймаут API-запроса',
        purpose: 'Максимальное время ожидания одного ответа API',
        tooltip: 'Значение Anthropic по умолчанию — 120000 (2 мин). Для長их проксируемых задач в tb обычно поднимают до 3000000 (50 мин).',
        placeholder: '3000000',
    },
    CLAUDE_CODE_MAX_OUTPUT_TOKENS: {
        label: 'Макс. токенов вывода',
        purpose: 'Верхняя граница числа токенов в одном ответе',
        tooltip: 'Слишком мало — ответ обрежется; слишком много — расходуется квота. tb рекомендует 32000.',
        placeholder: '32000',
    },
    MAX_THINKING_TOKENS: {
        label: 'Бюджет рассуждений',
        purpose: 'Бюджет токенов для расширенных рассуждений',
        tooltip: 'Оставьте пустым, чтобы использовать значение модели по умолчанию. Имеет смысл только для моделей с поддержкой рассуждений.',
        placeholder: '(пусто = значение модели)',
    },
    BASH_DEFAULT_TIMEOUT_MS: {
        label: 'Таймаут Bash',
        purpose: 'Таймаут по умолчанию для одного вызова инструмента Bash',
        tooltip: 'Значение Anthropic по умолчанию — 120000. Поднимите, если длинные скрипты (например, npm install) не успевают завершиться.',
        placeholder: '120000',
    },
    BASH_MAX_TIMEOUT_MS: {
        label: 'Макс. таймаут Bash',
        purpose: 'Потолок для любого таймаута Bash, который запрашивает Claude',
        tooltip: 'Верхний предел, когда Claude сам задаёт таймаут для вызова Bash.',
        placeholder: '600000',
    },
    MCP_TIMEOUT: {
        label: 'Таймаут MCP',
        purpose: 'Таймаут запуска и ответов сервера MCP',
        tooltip: 'Значение Anthropic по умолчанию — 30000. Поднимите для медленно стартующих серверов MCP.',
        placeholder: '30000',
    },
    MCP_TOOL_TIMEOUT: {
        label: 'Таймаут инстр. MCP',
        purpose: 'Таймаут одного вызова инструмента MCP',
        tooltip: 'Значение Anthropic по умолчанию — 10000.',
        placeholder: '10000',
    },
    MAX_MCP_OUTPUT_TOKENS: {
        label: 'Лимит вывода MCP',
        purpose: 'Максимум токенов, возвращаемых одним вызовом инструмента MCP',
        tooltip: 'Значение Anthropic по умолчанию — 8192. Всё сверх этого обрезается.',
        placeholder: '8192',
    },
    CLAUDE_CODE_MAX_CONCURRENT_SUBAGENTS: {
        label: 'Параллельность субагентов',
        purpose: 'Максимум одновременно работающих субагентов',
        tooltip: 'По умолчанию в Claude Code — 20. Сверх лимита новые субагенты отклоняются. Уменьшите, чтобы ограничить параллелизм и расходы.',
        placeholder: '20',
    },
    CLAUDE_CODE_AUTO_BACKGROUND_TIMEOUT_MS: {
        label: 'Лимит ожидания до фона',
        purpose: 'Сколько команда может выполняться на переднем плане',
        tooltip: 'Миллисекунды, минимум 2000. Действует только при включённом авто-переводе в фон; пусто — без дополнительного лимита.',
    },
    CLAUDE_ASYNC_AGENT_STALL_TIMEOUT_MS: {
        label: 'Таймаут зависания субагента',
        purpose: 'Сколько времени субагент может не показывать прогресс, прежде чем будет прерван',
        tooltip: 'Значение Anthropic по умолчанию — 600000 (10 мин). Таймер сбрасывается при каждом событии прогресса; при превышении субагент прерывается, и это сообщается в основной диалог.',
        placeholder: '600000',
    },
    CLAUDE_AUTO_BACKGROUND_TASKS: {
        label: 'Принудительный автофон субагентов',
        purpose: 'Принудительно включить автоматический перевод долгих субагентов в фон',
        tooltip: 'При включении субагенты, работающие примерно от 2 минут, автоматически переводятся в фон.',
    },
    CLAUDE_CODE_AUTO_COMPACT_WINDOW: {
        label: 'Окно автосжатия',
        purpose: 'Целевой размер окна при автоматическом сжатии контекста',
        tooltip: 'Значение tb по умолчанию — 200000 (для моделей на 1M автоматически повышается до 1000000). При срабатывании автосжатия сохраняются последние N токенов. Больше значение — больше сохранённого контекста, но и больше расход квоты.',
        placeholder: '200000',
    },
    CLAUDE_AUTOCOMPACT_PCT_OVERRIDE: {
        label: 'Порог автосжатия',
        purpose: 'Процент заполнения контекста, при котором срабатывает автосжатие',
        tooltip: 'Значение tb по умолчанию — 80. Автосжатие срабатывает, когда заполнение контекста достигает этого процента. Меньше — сжатие раньше, больше — позже. 0 отключает автосжатие.',
        placeholder: '80',
    },
    DISABLE_TELEMETRY: {
        label: 'Отключить телеметрию',
        purpose: 'Выключить отправку телеметрии в Anthropic',
        tooltip: 'tb включает это по умолчанию, чтобы внутренние и приватные развёртывания не отправляли лишнего.',
    },
    DISABLE_ERROR_REPORTING: {
        label: 'Отключить отчёты',
        purpose: 'Выключить автоматическую отправку отчётов о сбоях в Anthropic',
        tooltip: 'tb включает это по умолчанию.',
    },
    CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC: {
        label: 'Убрать лишний трафик',
        purpose: 'Подавить проверки обновлений, опросы и прочие фоновые запросы',
        tooltip: 'Самый «чистый» режим — наружу уходят только вызовы моделей. tb включает это по умолчанию.',
    },
    DISABLE_AUTOUPDATER: {
        label: 'Без автообновления',
        purpose: 'Запретить Claude Code проверять наличие новых версий',
        tooltip: 'Обычный выбор для развёртываний с зафиксированной версией.',
    },
    USE_BUILTIN_RIPGREP: {
        label: 'Встроенный ripgrep',
        purpose: 'Предпочитать ripgrep из поставки Claude Code, а не из системного PATH',
        tooltip: 'Включено по умолчанию. Отключайте, только если нужен собственный системный ripgrep.',
    },
    CLAUDE_CODE_AUTO_MODE_SERVER: {
        label: 'Проверка на сервере',
        purpose: 'Проверять вызовы инструментов в режиме auto на сервере Anthropic',
        tooltip: 'По умолчанию выключено (0): Claude Code сам отправляет запросы классификатора, tb маршрутизирует их как обычные, а вышестоящий провайдер тарифицирует токены. Включение (1) требует нативного апстрима Anthropic и прозрачной передачи шлюзом запроса проверки и результатов; иначе Claude Code откатывается и показывает уведомление «сессия не подходит».',
    },
    HTTP_PROXY: {
        label: 'HTTP-прокси',
        purpose: 'Прокси для исходящих HTTP-запросов Claude Code',
        tooltip: 'Формат: http://host:port. Оставьте пустым, чтобы унаследовать системные настройки прокси. Учтите: системные прокси не исключают localhost автоматически, из-за чего запросы к локальному шлюзу tb могут возвращать 502.',
        placeholder: 'http://proxy.example.com:8080',
    },
    HTTPS_PROXY: {
        label: 'HTTPS-прокси',
        purpose: 'Прокси для исходящих HTTPS-запросов Claude Code',
        tooltip: 'Формат: http://host:port или https://host:port. Оставьте пустым, чтобы унаследовать системные настройки прокси.',
        placeholder: 'http://proxy.example.com:8080',
    },
    NO_PROXY: {
        label: 'Исключения прокси',
        purpose: 'Хосты через запятую, которые идут в обход прокси',
        tooltip: 'Например, «localhost,127.0.0.1,::1». tb сам добавляет localhost/127.0.0.1/::1 при запуске, даже если поле пустое. Лучше оставить пустым (tb управляет этим сам) и заполнять, только если нужно исключить дополнительные внутренние хосты.',
        placeholder: 'localhost,127.0.0.1,::1',
    },
};

interface SectionText { title: string; hint: string }
type SectionTextMap = Record<Group, SectionText>;

interface DefaultModeOptionText {
    label: string;
    description: string;
}

export const CLAUDE_CODE_DEFAULT_MODE_OPTIONS: ClaudeCodeDefaultMode[] = ['auto', 'acceptEdits', 'default', 'manual', 'plan', 'delegate', 'dontAsk', 'bypassPermissions'];

// Mirrors agent.DefaultClaudeCodeShowThinkingSummaries in internal/agent/prefs.go.
export const CLAUDE_CODE_DEFAULT_SHOW_THINKING_SUMMARIES = true;

// Mirrors agent.DefaultClaudeCodeCoAuthoredBy: tb leaves Claude's
// Co-Authored-By credit out of commits unless the user turns it on.
export const CLAUDE_CODE_DEFAULT_CO_AUTHORED_BY = false;

// The settings.json keys one Co-Authored-By choice writes, mirroring
// applyCoAuthoredBy in internal/config/apply_config_claude.go: the legacy
// includeCoAuthoredBy for older Claude Code, and attribution (empty = hidden)
// for newer ones. On leaves attribution out so Claude Code's credit returns.
export const coAuthoredBySettings = (include: boolean): Record<string, unknown> => include
    ? { includeCoAuthoredBy: true }
    : { includeCoAuthoredBy: false, attribution: { commit: '', pr: '' } };

const DEFAULT_MODE_TEXT_ZH: Record<ClaudeCodeDefaultMode, DefaultModeOptionText> = {
    acceptEdits: { label: '接受编辑', description: '自动接受文件编辑，其他高风险操作仍按 Claude Code 规则处理。' },
    default: { label: '默认', description: '使用 Claude Code 官方默认权限行为。' },
    manual: { label: '手动确认', description: '工具权限请求需要交互确认。' },
    plan: { label: '计划模式', description: '默认进入 plan mode，先规划再执行。' },
    auto: { label: '自动（推荐）', description: '由 Claude Code 的规则分类器允许、软拒绝或硬拒绝工具调用。' },
    delegate: { label: '委托', description: '把权限决策委托给 Claude Code 支持的外部流程。' },
    dontAsk: { label: '不询问', description: '避免交互式询问；适合无人值守场景。' },
    bypassPermissions: { label: '绕过权限', description: '跳过权限检查；仅在完全可信环境中使用。' },
};

const DEFAULT_MODE_TEXT_EN: Record<ClaudeCodeDefaultMode, DefaultModeOptionText> = {
    acceptEdits: { label: 'Accept edits', description: 'Automatically accepts file edits while leaving riskier actions to Claude Code rules.' },
    default: { label: 'Default', description: 'Use Claude Code\'s built-in default permission behavior.' },
    manual: { label: 'Manual approval', description: 'Require interactive approval for tool permission requests.' },
    plan: { label: 'Plan mode', description: 'Start in plan mode by default before implementation.' },
    auto: { label: 'Auto (recommended)', description: 'Use Claude Code\'s rule classifier to allow, soft-deny, or hard-deny tool calls.' },
    delegate: { label: 'Delegate', description: 'Delegate permission decisions to Claude Code\'s supported external flow.' },
    dontAsk: { label: 'Don\'t ask', description: 'Avoid interactive prompts; useful for unattended setups.' },
    bypassPermissions: { label: 'Bypass permissions', description: 'Skip permission checks; use only in fully trusted environments.' },
};

const DEFAULT_MODE_TEXT_RU: Record<ClaudeCodeDefaultMode, DefaultModeOptionText> = {
    acceptEdits: { label: 'Принимать правки', description: 'Правки файлов принимаются автоматически, более рискованные действия остаются на усмотрение правил Claude Code.' },
    default: { label: 'По умолчанию', description: 'Встроенное поведение прав доступа Claude Code.' },
    manual: { label: 'Ручное подтверждение', description: 'Каждый запрос прав на инструмент требует интерактивного подтверждения.' },
    plan: { label: 'Режим планирования', description: 'Начинать в режиме планирования, до реализации.' },
    auto: { label: 'Авто (рекомендуется)', description: 'Классификатор правил Claude Code сам разрешает, мягко или жёстко отклоняет вызовы инструментов.' },
    delegate: { label: 'Делегирование', description: 'Передать решения о правах внешнему процессу, поддерживаемому Claude Code.' },
    dontAsk: { label: 'Не спрашивать', description: 'Избегать интерактивных запросов; удобно для работы без присмотра.' },
    bypassPermissions: { label: 'Обходить проверку прав', description: 'Пропускать проверки прав; только в полностью доверенном окружении.' },
};

export const CLAUDE_CODE_DEFAULT_MODE_TEXT: Record<AppLanguage, Record<ClaudeCodeDefaultMode, DefaultModeOptionText>> = {
    zh: DEFAULT_MODE_TEXT_ZH,
    en: DEFAULT_MODE_TEXT_EN,
    ru: DEFAULT_MODE_TEXT_RU,
};

const DEFAULT_MODE_SECTION_TEXT: Record<AppLanguage, SectionText> = {
    zh: {
        title: '默认权限模式',
        hint: '写入 settings.json 的 permissions.defaultMode（同时兼容旧版 Claude Code 读取的顶层 defaultMode）；tb 推荐 auto。',
    },
    en: {
        title: 'Default permission mode',
        hint: 'Writes permissions.defaultMode in settings.json (also mirrored to the legacy top-level defaultMode for older Claude Code installs); tb recommends auto.',
    },
    ru: {
        title: 'Режим прав по умолчанию',
        hint: 'Записывает permissions.defaultMode в settings.json (дублируется в устаревший defaultMode верхнего уровня для старых версий Claude Code); tb рекомендует auto.',
    },
};

interface ToggleSettingText {
    title: string;
    hint: string;
    label: string;
    tooltip: string;
}

const SHOW_THINKING_SUMMARIES_TEXT: Record<AppLanguage, ToggleSettingText> = {
    zh: {
        title: '思考摘要',
        hint: '写入 settings.json 的顶层 showThinkingSummaries；不是 env 变量。',
        label: '显示思考摘要',
        tooltip: '开启后 Claude Code 会在回复前展示模型的推理摘要（reasoning）。关闭仅隐藏摘要展示，不影响模型是否思考。',
    },
    en: {
        title: 'Thinking summaries',
        hint: 'Writes the top-level showThinkingSummaries in settings.json; not an env var.',
        label: 'Show thinking summaries',
        tooltip: "When on, Claude Code displays the model's reasoning summary before its reply. Turning it off only hides the summary — it doesn't affect whether the model thinks.",
    },
    ru: {
        title: 'Сводки рассуждений',
        hint: 'Записывает showThinkingSummaries на верхнем уровне settings.json; это не переменная окружения.',
        label: 'Показывать сводки',
        tooltip: 'Когда включено, Claude Code показывает сводку рассуждений модели перед ответом. Выключение лишь скрывает сводку — на то, рассуждает ли модель, это не влияет.',
    },
};

const CO_AUTHORED_BY_TEXT: Record<AppLanguage, ToggleSettingText> = {
    zh: {
        title: '提交署名',
        hint: '同时写入 settings.json 的 includeCoAuthoredBy（旧版 Claude Code）和 attribution（新版）；tb 默认关闭。',
        label: '在提交和 PR 中署名 Claude',
        tooltip: '开启后 Claude Code 会在 git 提交里加 Co-Authored-By: Claude，并在 PR 描述里注明由 Claude Code 生成。关闭时 includeCoAuthoredBy 写 false，attribution 的 commit 和 pr 写为空。',
    },
    en: {
        title: 'Commit attribution',
        hint: 'Writes both includeCoAuthoredBy (older Claude Code) and attribution (newer) in settings.json; tb keeps it off by default.',
        label: 'Credit Claude',
        tooltip: 'When on, Claude Code adds a Co-Authored-By: Claude trailer to git commits and a "Generated with Claude Code" line to PR descriptions. When off, includeCoAuthoredBy is false and attribution.commit / attribution.pr are empty.',
    },
    ru: {
        title: 'Авторство в коммитах',
        hint: 'Записывает в settings.json и includeCoAuthoredBy (старые версии Claude Code), и attribution (новые); в tb по умолчанию выключено.',
        label: 'Указывать Claude',
        tooltip: 'Когда включено, Claude Code добавляет к git-коммитам строку Co-Authored-By: Claude, а к описанию PR — пометку «Generated with Claude Code». Когда выключено, includeCoAuthoredBy = false, а attribution.commit и attribution.pr пустые.',
    },
};

const SECTION_TEXT_ZH: SectionTextMap = {
    behavior: DEFAULT_MODE_SECTION_TEXT.zh,
    model: {
        title: '模型路由',
        hint: '每个槽位对应 Claude Code 内部一个用途，值来自页面上的路由规则：在 Slots 里拆分槽位，在规则卡片上改名或开关 1M。',
    },
    limits: {
        title: '性能与限制',
        hint: '留空 = 不写这个 env，Claude Code 用自己的默认值。',
    },
    switches: {
        title: '隐私与行为',
        hint: '开启 = 设置为 "1"；关闭 = 不写入。',
    },
    network: {
        title: '网络代理',
        hint: '留空 = 不写入。tb 始终自动将 localhost/127.0.0.1/::1 追加到 NO_PROXY，无需手动设置。',
    },
};

const SECTION_TEXT_EN: SectionTextMap = {
    behavior: DEFAULT_MODE_SECTION_TEXT.en,
    model: {
        title: 'Model routing',
        hint: 'Each slot maps to one of Claude Code\'s internal uses. The values come from the routing rules on the page: split slots under Slots, rename a rule or switch its 1M on the rule card.',
    },
    limits: {
        title: 'Performance & limits',
        hint: 'Blank = the env is not written; Claude Code uses its own default.',
    },
    switches: {
        title: 'Privacy & behavior',
        hint: 'On = set to "1"; Off = not written.',
    },
    network: {
        title: 'Network proxy',
        hint: 'Blank = not written. tb always appends localhost/127.0.0.1/::1 to NO_PROXY automatically — no manual entry needed.',
    },
};

const SECTION_TEXT_RU: SectionTextMap = {
    behavior: DEFAULT_MODE_SECTION_TEXT.ru,
    model: {
        title: 'Маршрутизация моделей',
        hint: 'Каждый слот соответствует одному внутреннему назначению в Claude Code. Значения берутся из правил маршрутизации на странице: разделяйте слоты в Slots, переименовывайте правило или переключайте 1M в его карточке.',
    },
    limits: {
        title: 'Производительность и ограничения',
        hint: 'Пусто — переменная не записывается, и Claude Code использует своё значение по умолчанию.',
    },
    switches: {
        title: 'Приватность и поведение',
        hint: 'Вкл — записывается «1»; выкл — не записывается.',
    },
    network: {
        title: 'Сетевой прокси',
        hint: 'Пусто — не записывается. tb всегда сам добавляет localhost/127.0.0.1/::1 в NO_PROXY, вручную указывать не нужно.',
    },
};

interface UIText {
    oneMTooltip: string;
    modelFromRule: string;
}

const UI_TEXT_ZH: UIText = {
    oneMTooltip: '启用 1M 上下文窗口（在模型 ID 末尾追加 [1m]，需路由的目标模型支持）',
    modelFromRule: '由路由规则决定：在规则卡片上改名或开关 1M，应用时写入的就是规则当前的值',
};

const UI_TEXT_EN: UIText = {
    oneMTooltip: 'Enable the 1M context window (appends [1m] to the model ID; the routed target model must support it).',
    modelFromRule: 'Set by the routing rule: rename it or switch 1M on the rule card, and Apply writes what the rule says now.',
};

const UI_TEXT_RU: UIText = {
    oneMTooltip: 'Включить контекстное окно 1M (к ID модели добавляется [1m]; целевая модель маршрута должна это поддерживать).',
    modelFromRule: 'Задаётся правилом маршрутизации: переименуйте его или переключите 1M в карточке правила, и «Применить» запишет текущее значение правила.',
};

export const CLAUDE_CODE_FIELDS_TEXT: Record<AppLanguage, FieldTextMap> = { zh: FIELDS_TEXT_ZH, en: FIELDS_TEXT_EN, ru: FIELDS_TEXT_RU };
const SECTION_TEXT: Record<AppLanguage, SectionTextMap> = { zh: SECTION_TEXT_ZH, en: SECTION_TEXT_EN, ru: SECTION_TEXT_RU };
const UI_TEXT: Record<AppLanguage, UIText> = { zh: UI_TEXT_ZH, en: UI_TEXT_EN, ru: UI_TEXT_RU };

// ── Default prefs derivation ───────────────────────────────────────────
// Build initial prefs from the active routing rules, mirroring how the
// legacy modal picks models per slot. Anything not derivable falls back
// to tb's canonical defaults.

interface DerivePrefsInput {
    rules: any[];
    /** Slots with a rule of their own (the rest follow the default rule). */
    slots?: string[];
}

export const derivePrefsFromRules = ({ rules, slots = [] }: DerivePrefsInput): ClaudeCodePrefs => {
    const defaultRule = rules.find((r: any) => r?.uuid === 'builtin:claude_code:cc');
    // The active rule of a split slot (mirrors the backend's
    // ClaudeCodeSlotModels), undefined when the slot follows the default rule.
    const splitRule = (variant: string) => (slots.includes(variant)
        ? rules.find((r: any) => r?.uuid === `builtin:claude_code:${variant}` && r.active !== false && r.request_model)
        : undefined);
    const modelForVariant = (variant: string): string =>
        splitRule(variant)?.request_model || defaultRule?.request_model || 'cc';

    // Get the 1M context window flag from a specific rule. Rules here come
    // straight from the API (snake_case flags); accept the camelCase shape
    // too in case a converted rule object is passed in.
    const getContext1MStateForRule = (rule: any): boolean => {
        if (!rule || !rule.flags) return false;
        return rule.flags?.context_1m || rule.flags?.context1m || false;
    };

    const getContext1MStateForVariant = (variant: string): boolean =>
        getContext1MStateForRule(splitRule(variant) ?? defaultRule);

    // Any slot's rule, split ones included (mirrors the backend's GenerateCCEnv).
    const context1MEnabled = ['default', 'haiku', 'sonnet', 'opus', 'fable', 'subagent'].some(getContext1MStateForVariant);

    // Apply 1M suffix to models if their corresponding rule has context1m enabled
    const apply1MSuffix = (model: string, variant: string): string => {
        const variantContext1M = getContext1MStateForVariant(variant);
        return with1M(model, variantContext1M);
    };

    return {
        ANTHROPIC_MODEL: apply1MSuffix(modelForVariant('default'), 'default'),
        ANTHROPIC_DEFAULT_HAIKU_MODEL: apply1MSuffix(modelForVariant('haiku'), 'haiku'),
        ANTHROPIC_DEFAULT_SONNET_MODEL: apply1MSuffix(modelForVariant('sonnet'), 'sonnet'),
        ANTHROPIC_DEFAULT_OPUS_MODEL: apply1MSuffix(modelForVariant('opus'), 'opus'),
        ANTHROPIC_DEFAULT_FABLE_MODEL: apply1MSuffix(modelForVariant('fable'), 'fable'),
        CLAUDE_CODE_SUBAGENT_MODEL: apply1MSuffix(modelForVariant('subagent'), 'subagent'),

        API_TIMEOUT_MS: '3000000',
        CLAUDE_CODE_MAX_OUTPUT_TOKENS: '32000',
        CLAUDE_CODE_AUTO_COMPACT_WINDOW: context1MEnabled ? '1000000' : '200000',
        CLAUDE_AUTOCOMPACT_PCT_OVERRIDE: '80',

        DISABLE_TELEMETRY: '1',
        DISABLE_ERROR_REPORTING: '1',
        CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC: '1',
        CLAUDE_CODE_AUTO_MODE_SERVER: '0',
    };
};

// ── Materialize prefs to the env map the backend will write ────────────
// Mirrors internal/agent/prefs.go ToEnv(): strip empties, inject the
// server-resolved base URL + auth token.
// appendNoProxy mirrors the Go appendNoProxy helper in internal/agent/prefs.go.
const appendNoProxy = (current: string, ...hosts: string[]): string => {
    const existing = new Set(current ? current.split(',').map(h => h.trim()) : []);
    let result = current;
    for (const h of hosts) {
        if (!existing.has(h)) {
            result = result ? result + ',' + h : h;
            existing.add(h);
        }
    }
    return result;
};

export const prefsToEnvPreview = (
    prefs: ClaudeCodePrefs,
    baseURL: string,
    token: string,
): Record<string, string> => {
    const out: Record<string, string> = {};
    for (const [k, v] of Object.entries(prefs)) {
        if (v === undefined || v === '') continue;
        out[k] = v;
    }
    out.ANTHROPIC_BASE_URL = baseURL.replace(/\/$/, '') + '/tingly/claude_code';
    out.ANTHROPIC_AUTH_TOKEN = token;
    // Mirror Go's ToEnv(): always ensure localhost entries are in NO_PROXY
    out.NO_PROXY = appendNoProxy(out.NO_PROXY ?? '', 'localhost', '127.0.0.1', '::1');
    return out;
};

// ── Field row (3-column, single line) ──────────────────────────────────
// Layout:  [ Label + (i) ]   [ ENV_NAME code badge ]   [ control · right ]
// Switches and inputs are right-aligned in column 3 — Android-style "row
// with trailing control" so the page reads as a compact list, not a form.

interface FieldRowProps {
    field: FieldStruct;
    text: FieldText;
    oneMTooltip: string;
    modelFromRule: string;
    prefs: ClaudeCodePrefs;
    setPrefs: (next: ClaudeCodePrefs) => void;
}

const FieldRow: React.FC<FieldRowProps> = ({ field, text, oneMTooltip, modelFromRule, prefs, setPrefs }) => {
    const value = prefs[field.envName] ?? '';
    const setValue = (next: string) => setPrefs({ ...prefs, [field.envName]: next });

    const richTooltip = (
        <Box sx={{ maxWidth: 280 }}>
            <Typography variant="caption" sx={{ display: 'block', mb: 0.5 }}>{text.purpose}</Typography>
            <Typography variant="caption" sx={{ display: 'block', opacity: 0.85 }}>{text.tooltip}</Typography>
        </Box>
    );

    return (
        <Box
            sx={{
                display: 'grid',
                gridTemplateColumns: CLAUDE_CONFIG_ROW_COLUMNS,
                alignItems: 'center',
                columnGap: 2,
                rowGap: 1,
                px: 1.5,
                py: 1.1,
                minHeight: 56,
            }}
        >
            {/* Col 1 — Label + info icon */}
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.5, minWidth: 0 }}>
                <Typography variant="body2" noWrap sx={{
                    fontWeight: 600,
                    color: 'text.primary',
                }}>{text.label}</Typography>
                <Tooltip placement="top" arrow title={richTooltip}>
                    <InfoOutlinedIcon sx={{ fontSize: 14, color: 'text.disabled', cursor: 'help' }} />
                </Tooltip>
            </Box>
            {/* Col 2 — env name as a subtle code badge */}
            <Box sx={{ minWidth: 0 }}>
                <Box component="span" sx={CLAUDE_CONFIG_KEY_SX}>
                    {field.envName}
                </Box>
            </Box>
            {/* Col 3 — control, right-aligned */}
            <Box sx={{ display: 'flex', alignItems: 'center', justifyContent: 'flex-end', gap: 1.5, minWidth: 0 }}>
                {field.kind === 'bool' && (
                    <Switch
                        size="small"
                        checked={value === '1'}
                        onChange={(_, c) => setValue(c ? '1' : (field.offValue ?? ''))}
                    />
                )}
                {(field.kind === 'int' || field.kind === 'text') && (
                    <TextField
                        size="small"
                        value={value}
                        onChange={(e) => setValue(e.target.value)}
                        placeholder={text.placeholder}
                        sx={{ width: field.kind === 'text' ? 320 : 180 }}
                        slotProps={{
                            input: {
                                endAdornment: field.unit
                                    ? <InputAdornment position="end"><Typography variant="caption" sx={{
                                    color: "text.disabled"
                                }}>{field.unit}</Typography></InputAdornment>
                                    : undefined,
                                sx: { fontSize: fontSizes.md },
                            }
                        }}
                    />
                )}
                {/* A model slot is the rule's request_model (and its 1M flag):
                    Apply writes what the rule says, so it is shown, not edited. */}
                {field.kind === 'model' && (
                    <Tooltip title={modelFromRule} arrow placement="top">
                        <TextField
                            size="small"
                            value={value.replace(/\[1m\]$/, '')}
                            sx={{ width: 280 }}
                            slotProps={{
                                input: {
                                    readOnly: true,
                                    sx: { fontFamily: fontMono, fontSize: fontSizes.md, color: 'text.secondary' },
                                },
                            }}
                        />
                    </Tooltip>
                )}
                {field.kind === 'model' && (
                    <Tooltip title={oneMTooltip} arrow placement="top">
                        <Box sx={{ display: 'flex', alignItems: 'center', flexShrink: 0 }}>
                            <Typography variant="caption" sx={{ mr: 0.25, color: 'text.secondary', letterSpacing: 0.5 }}>1M</Typography>
                            <Switch
                                size="small"
                                checked={has1M(value)}
                                disabled={true}
                                sx={{
                                    '& .Mui-checked': {
                                        color: has1M(value) ? 'primary.main' : 'text.disabled',
                                    },
                                    '& .Mui-checked + .MuiSwitch-track': {
                                        backgroundColor: has1M(value) ? 'primary.main' : 'text.disabled',
                                    },
                                }}
                            />
                        </Box>
                    </Tooltip>
                )}
            </Box>
        </Box>
    );
};

// ── Section ────────────────────────────────────────────────────────────

interface SectionProps {
    group: Group;
    lang: AppLanguage;
    prefs: ClaudeCodePrefs;
    setPrefs: (p: ClaudeCodePrefs) => void;
    compaction?: boolean;
}

const COMPACTION_KEYS: ReadonlySet<keyof ClaudeCodePrefs> = new Set([
    'CLAUDE_CODE_AUTO_COMPACT_WINDOW',
    'CLAUDE_AUTOCOMPACT_PCT_OVERRIDE',
]);

const COMPACTION_TEXT: Record<AppLanguage, SectionText> = {
    zh: { title: '上下文压缩', hint: '设置自动压缩的窗口和触发阈值。' },
    en: { title: 'Context compaction', hint: 'Set the auto-compaction window and trigger threshold.' },
    ru: { title: 'Сжатие контекста', hint: 'Настройте окно и порог автоматического сжатия.' },
};

const Section: React.FC<SectionProps> = ({ group, lang, prefs, setPrefs, compaction = false }) => {
    const [expanded, setExpanded] = React.useState(group === 'model'); // Only model group expanded by default
    const meta = compaction ? COMPACTION_TEXT[lang] : SECTION_TEXT[lang][group];
    const fieldsText = CLAUDE_CODE_FIELDS_TEXT[lang];
    const { oneMTooltip, modelFromRule } = UI_TEXT[lang];
    const fields = CLAUDE_CODE_FIELD_STRUCT.filter(f => f.group === group && COMPACTION_KEYS.has(f.envName) === compaction);
    const hasAdvancedFields = fields.some(f => f.advanced);

    const toggleExpanded = () => setExpanded(!expanded);

    return (
        <Box sx={{ border: '1px solid', borderColor: 'divider', borderRadius: radius.card, overflow: 'hidden' }}>
            <Box
                onClick={hasAdvancedFields ? toggleExpanded : undefined}
                sx={{
                    display: 'flex',
                    alignItems: 'center',
                    gap: 1.5,
                    px: 1.5,
                    py: 1.15,
                    bgcolor: 'action.hover',
                    cursor: hasAdvancedFields ? 'pointer' : 'default',
                }}
            >
                <Box sx={{ flex: 1, minWidth: 0 }}>
                    <Typography variant="subtitle1" sx={{ fontWeight: 600, color: 'text.primary', lineHeight: 1.35 }}>{meta.title}</Typography>
                    <Typography variant="body2" sx={{ mt: 0.25, color: 'text.secondary', lineHeight: 1.45 }}>{meta.hint}</Typography>
                </Box>
                {hasAdvancedFields && (
                    <IconButton
                        size="small"
                        onClick={(event) => {
                            event.stopPropagation();
                            toggleExpanded();
                        }}
                        aria-label={expanded ? `Collapse ${meta.title}` : `Expand ${meta.title}`}
                        sx={{
                            transition: 'transform 0.2s',
                            transform: expanded ? 'rotate(180deg)' : 'rotate(0deg)',
                            p: 0.5,
                        }}
                    >
                        <ExpandMoreIcon fontSize="small" />
                    </IconButton>
                )}
            </Box>
            <Collapse in={expanded} timeout={300}>
                <Stack divider={<Divider flexItem sx={{ mx: 1.5 }} />} sx={{ borderTop: '1px solid', borderColor: 'divider' }}>
                    {fields.map(f => (
                        <FieldRow
                            key={f.envName}
                            field={f}
                            text={fieldsText[f.envName]}
                            oneMTooltip={oneMTooltip}
                            modelFromRule={modelFromRule}
                            prefs={prefs}
                            setPrefs={setPrefs}
                        />
                    ))}
                </Stack>
            </Collapse>
        </Box>
    );
};

// ── Main panel ─────────────────────────────────────────────────────────

interface QuickConfigPanelProps {
    prefs: ClaudeCodePrefs;
    setPrefs: (p: ClaudeCodePrefs) => void;
    defaultMode: ClaudeCodeDefaultMode;
    setDefaultMode: (mode: ClaudeCodeDefaultMode) => void;
}

// Shared shell for a single "top-level settings.json key" row: a titled card
// with one label/key-badge/control row. Both DefaultModeSection (Select) and
// ShowThinkingSummariesSection (Switch) are peers of this — same JSON layer
// (not an env var, unlike the FieldRow-driven prefs groups below), just a
// different control in column 3.
const SettingsRowSection: React.FC<{
    title: string;
    hint: string;
    label: string;
    tooltip: string;
    settingsKey: string;
    control: React.ReactNode;
}> = ({ title, hint, label, tooltip, settingsKey, control }) => (
    <Box sx={{ border: '1px solid', borderColor: 'divider', borderRadius: radius.card, overflow: 'hidden' }}>
        <Box sx={{ px: 1.5, py: 1.15, bgcolor: 'action.hover' }}>
            <Typography variant="subtitle1" sx={{ fontWeight: 600, color: 'text.primary', lineHeight: 1.35 }}>{title}</Typography>
            <Typography variant="body2" sx={{ mt: 0.25, color: 'text.secondary', lineHeight: 1.45 }}>{hint}</Typography>
        </Box>
        <Box sx={{ display: 'grid', gridTemplateColumns: CLAUDE_CONFIG_ROW_COLUMNS, alignItems: 'center', columnGap: 2, rowGap: 1, px: 1.5, py: 1.1, minHeight: 56, borderTop: '1px solid', borderColor: 'divider' }}>
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.5, minWidth: 0 }}>
                <Typography variant="body2" noWrap sx={{
                    fontWeight: 600,
                    color: 'text.primary',
                }}>{label}</Typography>
                <Tooltip placement="top" arrow title={tooltip}>
                    <InfoOutlinedIcon sx={{ fontSize: 14, color: 'text.disabled', cursor: 'help' }} />
                </Tooltip>
            </Box>
            <Box sx={{ minWidth: 0 }}>
                <Box component="span" sx={CLAUDE_CONFIG_KEY_SX}>
                    {settingsKey}
                </Box>
            </Box>
            <Box sx={{ display: 'flex', alignItems: 'center', justifyContent: 'flex-end', minWidth: 0 }}>
                {control}
            </Box>
        </Box>
    </Box>
);

const DefaultModeSection: React.FC<{
    lang: AppLanguage;
    defaultMode: ClaudeCodeDefaultMode;
    setDefaultMode: (mode: ClaudeCodeDefaultMode) => void;
}> = ({ lang, defaultMode, setDefaultMode }) => {
    // The row's own label comes from the locale files rather than the inline
    // bundles above: it names a Claude Code concept the rest of claudeCode.*
    // already covers, not one of this panel's dev-facing env descriptions.
    const { t } = useTranslation();
    const meta = DEFAULT_MODE_SECTION_TEXT[lang];
    const text = CLAUDE_CODE_DEFAULT_MODE_TEXT[lang];
    const selectedText = text[defaultMode];

    return (
        <SettingsRowSection
            title={meta.title}
            hint={meta.hint}
            label={t('claudeCode.defaultModeLabel')}
            tooltip={`${selectedText.label}: ${selectedText.description}`}
            settingsKey="permissions.defaultMode"
            control={
                <FormControl size="small" sx={{ width: 360 }}>
                    <Select
                        value={defaultMode}
                        onChange={(e) => setDefaultMode(e.target.value as ClaudeCodeDefaultMode)}
                        renderValue={(value) => {
                            const mode = value as ClaudeCodeDefaultMode;
                            return (
                                <Box sx={{ display: 'flex', alignItems: 'baseline', justifyContent: 'space-between', gap: 2, width: '100%' }}>
                                    <Typography component="span" variant="body2">{text[mode].label}</Typography>
                                    <Typography
                                        component="span"
                                        variant="caption"
                                        sx={{
                                            color: "text.secondary",
                                            fontFamily: fontMono
                                        }}>{mode}</Typography>
                                </Box>
                            );
                        }}
                        MenuProps={{
                            slotProps: { paper: { sx: { maxHeight: 320, width: 360 } }, list: { sx: { py: 0.5 } } },
                        }}
                        sx={{
                            height: 40,
                            '& .MuiSelect-select': {
                                display: 'flex',
                                alignItems: 'center',
                                py: 1,
                            },
                        }}
                    >
                        {CLAUDE_CODE_DEFAULT_MODE_OPTIONS.map((mode) => (
                            <MenuItem key={mode} value={mode} sx={{ minHeight: 40, py: 1 }}>
                                <Tooltip title={text[mode].description} arrow placement="left">
                                    <Box sx={{ display: 'flex', alignItems: 'baseline', justifyContent: 'space-between', gap: 2, width: '100%' }}>
                                        <Typography variant="body2">{text[mode].label}</Typography>
                                        <Typography
                                            variant="caption"
                                            sx={{
                                                color: "text.secondary",
                                                fontFamily: fontMono
                                            }}>{mode}</Typography>
                                    </Box>
                                </Tooltip>
                            </MenuItem>
                        ))}
                    </Select>
                </FormControl>
            }
        />
    );
};

const ShowThinkingSummariesSection: React.FC<{
    lang: AppLanguage;
    checked: boolean;
    onChange: (checked: boolean) => void;
}> = ({ lang, checked, onChange }) => {
    const text = SHOW_THINKING_SUMMARIES_TEXT[lang];

    return (
        <SettingsRowSection
            title={text.title}
            hint={text.hint}
            label={text.label}
            tooltip={text.tooltip}
            settingsKey="showThinkingSummaries"
            control={
                <Switch
                    size="small"
                    checked={checked}
                    onChange={(_, c) => onChange(c)}
                />
            }
        />
    );
};

// One switch for two keys: the badge names both, and Apply writes both
// (coAuthoredBySettings / applyCoAuthoredBy).
const CoAuthoredBySection: React.FC<{
    lang: AppLanguage;
    checked: boolean;
    onChange: (checked: boolean) => void;
}> = ({ lang, checked, onChange }) => {
    const text = CO_AUTHORED_BY_TEXT[lang];

    return (
        <SettingsRowSection
            title={text.title}
            hint={text.hint}
            label={text.label}
            tooltip={text.tooltip}
            settingsKey="attribution + includeCoAuthoredBy"
            control={
                <Switch
                    size="small"
                    checked={checked}
                    onChange={(_, c) => onChange(c)}
                />
            }
        />
    );
};

const AUTO_MODE_SERVER_TEXT: Record<AppLanguage, Pick<ToggleSettingText, 'title' | 'hint'>> = {
    zh: {
        title: 'Auto 模式审查',
        hint: '写入 env CLAUDE_CODE_AUTO_MODE_SERVER；tb 默认关闭。',
    },
    en: {
        title: 'Auto mode review',
        hint: 'Writes the env CLAUDE_CODE_AUTO_MODE_SERVER; tb keeps it off by default.',
    },
    ru: {
        title: 'Проверка в режиме auto',
        hint: 'Записывает env CLAUDE_CODE_AUTO_MODE_SERVER; в tb по умолчанию выключено.',
    },
};

// A top-level row for the one env that changes what auto mode costs. It
// writes an explicit '1' / '0' (never an empty value) so a user's "off" is
// kept instead of falling back to Claude Code's own default.
const AutoModeServerSection: React.FC<{
    lang: AppLanguage;
    prefs: ClaudeCodePrefs;
    setPrefs: (p: ClaudeCodePrefs) => void;
}> = ({ lang, prefs, setPrefs }) => {
    const text = AUTO_MODE_SERVER_TEXT[lang];
    const fieldText = CLAUDE_CODE_FIELDS_TEXT[lang].CLAUDE_CODE_AUTO_MODE_SERVER;

    return (
        <SettingsRowSection
            title={text.title}
            hint={text.hint}
            label={fieldText.label}
            tooltip={fieldText.tooltip}
            settingsKey="CLAUDE_CODE_AUTO_MODE_SERVER"
            control={
                <Switch
                    size="small"
                    checked={prefs.CLAUDE_CODE_AUTO_MODE_SERVER === '1'}
                    onChange={(_, c) => setPrefs({ ...prefs, CLAUDE_CODE_AUTO_MODE_SERVER: c ? '1' : '0' })}
                />
            }
        />
    );
};

const WEB_FETCH_PREFLIGHT_TEXT: Record<AppLanguage, ToggleSettingText> = {
    zh: { title: 'WebFetch 域名安全检查', hint: '开启后所有 WebFetch 域名跳过 Anthropic 安全检查；默认关闭。', label: '跳过安全检查', tooltip: '开启后所有 WebFetch 域名都将跳过 Anthropic 的安全检查；权限规则仍然生效，且不能解决目标网站无法连接的问题。' },
    en: { title: 'WebFetch domain safety check', hint: 'When enabled, all WebFetch domains skip Anthropic’s safety check; off by default.', label: 'Skip safety check', tooltip: 'All WebFetch domains bypass Anthropic’s safety check when enabled. Permission rules still apply; this does not fix connectivity to the destination.' },
    ru: { title: 'Проверка доменов WebFetch', hint: 'При включении все домены WebFetch обходят проверку Anthropic; по умолчанию выключено.', label: 'Пропускать проверку', tooltip: 'При включении все домены WebFetch обходят проверку Anthropic. Правила доступа сохраняются; это не устраняет проблемы соединения с сайтом.' },
};

interface QuickConfigPanelWithBehaviorProps extends QuickConfigPanelProps {
    skipWebFetchPreflight: boolean;
    setSkipWebFetchPreflight: (skip: boolean) => void;
    showThinkingSummaries: boolean;
    setShowThinkingSummaries: (show: boolean) => void;
    coAuthoredBy: boolean;
    setCoAuthoredBy: (include: boolean) => void;
}

const ClaudeCodeQuickConfig: React.FC<QuickConfigPanelWithBehaviorProps> = ({
    prefs,
    setPrefs,
    defaultMode,
    setDefaultMode,
    skipWebFetchPreflight,
    setSkipWebFetchPreflight,
    showThinkingSummaries,
    setShowThinkingSummaries,
    coAuthoredBy,
    setCoAuthoredBy,
}) => {
    const lang = useAppLanguage();
    const webFetchText = WEB_FETCH_PREFLIGHT_TEXT[lang];
    // Model slots are derived from routing rules, so only the settings a user
    // typed in by hand count as "customised".
    const customizedCount = CLAUDE_CODE_FIELD_STRUCT.filter(f =>
        f.kind !== 'model' && f.group !== 'behavior' && !COMPACTION_KEYS.has(f.envName) && String((prefs as Record<string, unknown>)[f.envName] ?? '') !== '').length;

    return (
        <Box sx={{ display: 'flex', flexDirection: 'column', gap: 1.5 }}>
            <Section group="model" lang={lang} prefs={prefs} setPrefs={setPrefs} compaction />
            <DefaultModeSection lang={lang} defaultMode={defaultMode} setDefaultMode={setDefaultMode} />
            <AutoModeServerSection lang={lang} prefs={prefs} setPrefs={setPrefs} />
            <SettingsRowSection
                title={webFetchText.title} hint={webFetchText.hint} label={webFetchText.label}
                tooltip={webFetchText.tooltip} settingsKey="skipWebFetchPreflight"
                control={<Switch size="small" checked={skipWebFetchPreflight} onChange={(_, checked) => setSkipWebFetchPreflight(checked)} slotProps={{ input: { "aria-label": webFetchText.label } }} />}
            />
            <ShowThinkingSummariesSection lang={lang} checked={showThinkingSummaries} onChange={setShowThinkingSummaries} />
            <CoAuthoredBySection lang={lang} checked={coAuthoredBy} onChange={setCoAuthoredBy} />
            <AdvancedSection customizedCount={customizedCount}>
                <Box sx={{ display: 'flex', flexDirection: 'column', gap: 1.5 }}>
                    <Section group="model" lang={lang} prefs={prefs} setPrefs={setPrefs} />
                    <Section group="limits" lang={lang} prefs={prefs} setPrefs={setPrefs} />
                    <Section group="switches" lang={lang} prefs={prefs} setPrefs={setPrefs} />
                    <Section group="network" lang={lang} prefs={prefs} setPrefs={setPrefs} />
                </Box>
            </AdvancedSection>
        </Box>
    );
};

export default ClaudeCodeQuickConfig;
