// Web Tool rows: one row per builtin web tool (source, the key that source
// needs, status, Test). The source and keys are shared by every rule and agent
// (stored once on the server-webtools source); only the rule's own selection
// (web_tool flag) is per rule. See .design/webtool.md.
import type { components } from '@/client';

export type WebToolSetup = components['schemas']['WebToolSetup'];
export type WebToolStatus = components['schemas']['WebToolStatus'];

export const WEB_TOOLS = ['mcp_web_search', 'mcp_web_fetch'] as const;

/** The rule flag that selects web tools for a rule. */
export const WEB_TOOL_FLAG = 'web_tool';

export const BACKEND_LABELS: Record<string, string> = { deepseek: 'DeepSeek', serper: 'Serper', keenable: 'Keenable', duckduckgo: 'DuckDuckGo', jina: 'Jina Reader' };
export const TOOL_LABELS: Record<string, string> = { mcp_web_search: 'Web Search', mcp_web_fetch: 'Web Fetch' };

// The key each backend takes (mirrors webtools.KeyEnv); '' = none.
const BACKEND_KEY: Record<string, string> = { deepseek: 'DEEPSEEK_API_KEY', serper: 'SERPER_API_KEY', keenable: 'KEENABLE_API_KEY', jina: 'JINA_API_KEY' };
export const keyEnvFor = (backend: string) => BACKEND_KEY[backend] ?? '';

// Backends that work without their key (mirrors webtools.KeyOptional).
const OPTIONAL_KEY = new Set(['jina']);
export const keyOptional = (backend: string) => OPTIONAL_KEY.has(backend);

/** How a source stands on keys, for the source menu: none, optional, or required (''). */
export const keyNeed = (backend: string): 'none' | 'optional' | '' =>
    !keyEnvFor(backend) ? 'none' : keyOptional(backend) ? 'optional' : '';

// Unsaved edits. A key absent from `keys` is unchanged; '' removes it. A
// proxy field absent from `proxy` is unchanged.
export interface WebToolDraft {
    backends: Record<string, string>;
    keys: Record<string, string>;
    proxy?: ProxyDraft;
}

export const emptyDraft = (): WebToolDraft => ({ backends: {}, keys: {} });

// The proxy web-tool requests leave through (webproxy on the server):
// none = the server's default (its HTTP(S)_PROXY env still applies), global =
// the System quick proxy, custom = its own URL. Passwords come back as ***;
// sending such a URL back keeps the stored password.
export type ProxyMode = 'none' | 'global' | 'custom';
export const PROXY_MODES: ProxyMode[] = ['none', 'global', 'custom'];
export interface ProxyDraft {
    mode?: ProxyMode;
    url?: string;
    no_proxy?: string;
}

/** The proxy settings with the draft applied. */
export const draftProxy = (setup: WebToolSetup, draft: WebToolDraft): Required<ProxyDraft> => ({
    mode: draft.proxy?.mode ?? ((setup.proxy?.mode as ProxyMode | undefined) || 'none'),
    url: draft.proxy?.url ?? setup.proxy?.url ?? '',
    no_proxy: draft.proxy?.no_proxy ?? setup.proxy?.no_proxy ?? '',
});

// http(s) / socks5(h), optional user[:pass]@, a host or [IPv6], optional port; no path.
const PROXY_URL_RE = /^(https?|socks5h?):\/\/(?:[^\s@/]+@)?(?:\[[0-9a-fA-F:.]+\]|[^\s@/:?#[\]]+)(?::\d{1,5})?\/?$/i;
const NO_PROXY_RE = /^[A-Za-z0-9.*:/[\]_,\s-]*$/;

/** Why the draft proxy cannot be saved ('url_required' | 'url_invalid' | 'no_proxy_invalid'), or ''. */
export const proxyError = (setup: WebToolSetup, draft: WebToolDraft): string => {
    const proxy = draftProxy(setup, draft);
    if (!NO_PROXY_RE.test(proxy.no_proxy)) return 'no_proxy_invalid';
    if (proxy.mode !== 'custom') return '';
    const url = proxy.url.trim();
    if (!url) return 'url_required';
    if (!PROXY_URL_RE.test(url)) return 'url_invalid';
    const port = url.match(/:(\d+)\/?$/)?.[1];
    if (port && (Number(port) < 1 || Number(port) > 65535)) return 'url_invalid';
    return '';
};

/** The proxy part of a request: only the fields the draft changed, or undefined. */
export const proxyRequest = (setup: WebToolSetup, draft: WebToolDraft): components['schemas']['WebToolProxyRequest'] | undefined => {
    const saved = draftProxy(setup, emptyDraft());
    const next = draftProxy(setup, draft);
    const out: components['schemas']['WebToolProxyRequest'] = {};
    if (next.mode !== saved.mode) out.mode = next.mode;
    if (next.url.trim() !== saved.url) out.url = next.url.trim();
    if (next.no_proxy.trim() !== saved.no_proxy) out.no_proxy = next.no_proxy.trim();
    return Object.keys(out).length ? out : undefined;
};

export type RowState = 'ready' | 'needs_key' | 'invalid';

const savedRow = (setup: WebToolSetup, tool: string) => setup.tools?.find((row) => row.name === tool);

export const draftBackend = (setup: WebToolSetup, draft: WebToolDraft, tool: string) =>
    draft.backends[tool] ?? savedRow(setup, tool)?.backend ?? 'deepseek';

/** Whether the row's key will be present after Save. */
export const willHaveKey = (setup: WebToolSetup, draft: WebToolDraft, tool: string) => {
    const keyEnv = keyEnvFor(draftBackend(setup, draft, tool));
    if (!keyEnv) return true;
    const edited = draft.keys[keyEnv];
    return edited === undefined ? !!setup.keys?.[keyEnv]?.set : edited.trim() !== '';
};

/** A key is a single token: no inner whitespace. */
export const keyInvalid = (value: string | undefined) => !!value && /\s/.test(value.trim());

/** The row's status with the draft applied: whether its source has what it needs. */
export const rowState = (setup: WebToolSetup, draft: WebToolDraft, tool: string): RowState => {
    const backend = draftBackend(setup, draft, tool);
    if (!savedRow(setup, tool)?.backends?.includes(backend)) return 'invalid';
    return keyOptional(backend) || willHaveKey(setup, draft, tool) ? 'ready' : 'needs_key';
};

/** The tools whose source would not work after Save (what turning Web Tool on needs first). */
export const unreadyTools = (setup: WebToolSetup, draft: WebToolDraft, tools: readonly string[] = WEB_TOOLS) =>
    tools.filter((tool) => rowState(setup, draft, tool) !== 'ready');

/** The sources a tool can use without entering a key, by label (to suggest instead). */
export const keyFreeSources = (setup: WebToolSetup, tool: string) =>
    (savedRow(setup, tool)?.backends ?? []).filter((backend) => keyNeed(backend) !== '').map((backend) => BACKEND_LABELS[backend] ?? backend);

/** "DuckDuckGo / Jina Reader": the saved source of each tool, for the plugin chip. */
export const sourceSummary = (setup: WebToolSetup, tools: readonly string[] = WEB_TOOLS) =>
    tools.map((tool) => {
        const backend = draftBackend(setup, emptyDraft(), tool);
        return BACKEND_LABELS[backend] ?? backend;
    }).join(' / ');

/** The rule's web_tool value meaning "no web tool for this rule" (typ.WebToolNone). */
export const WEB_TOOL_NONE = 'none';

/** What a rule with no web_tool of its own gets: its agent's Web Tool toggle. */
export interface Inherited {
    tools: string[];
}

export const parseWebTool = (raw: string | undefined) =>
    (raw ?? '').split(',').map((part) => part.trim()).filter(Boolean);

/** The tools a rule actually gets: its own selection, none, or the inherited set. */
export const effectiveTools = (raw: string | undefined, inherited: Inherited): string[] => {
    const own = parseWebTool(raw);
    if (own.length === 0) return inherited.tools;
    return own[0] === WEB_TOOL_NONE ? [] : own;
};

/**
 * The web_tool value after toggling tool. The first change copies what the
 * rule inherited into its own selection, so what is shown is what is saved;
 * unticking the last tool stores "none" when that is needed to keep it off.
 */
export const toggleRuleTool = (raw: string | undefined, inherited: Inherited, tool: string): string => {
    const current = effectiveTools(raw, inherited);
    const next = WEB_TOOLS.filter((name) => (name === tool ? !current.includes(name) : current.includes(name)));
    if (next.length === 0) return inherited.tools.length > 0 ? WEB_TOOL_NONE : '';
    return next.join(',');
};

/** The PUT body for the draft, or null when nothing changed. */
export const draftRequest = (setup: WebToolSetup, draft: WebToolDraft): components['schemas']['WebToolSetupRequest'] | null => {
    const backends: Record<string, string> = {};
    for (const [tool, backend] of Object.entries(draft.backends)) {
        if (backend !== savedRow(setup, tool)?.backend) backends[tool] = backend;
    }
    const keys: Record<string, string> = {};
    for (const [env, value] of Object.entries(draft.keys)) keys[env] = value.trim();
    const proxy = proxyRequest(setup, draft);
    if (!Object.keys(backends).length && !Object.keys(keys).length && !proxy) return null;
    return proxy ? { backends, keys, proxy } : { backends, keys };
};

/** Whether the draft has an input Save must not send. */
export const draftInvalid = (setup: WebToolSetup, draft: WebToolDraft) =>
    Object.values(draft.keys).some(keyInvalid) || proxyError(setup, draft) !== '';
