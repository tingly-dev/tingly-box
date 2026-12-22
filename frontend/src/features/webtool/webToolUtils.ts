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

export const BACKEND_LABELS: Record<string, string> = { deepseek: 'DeepSeek', serper: 'Serper', keenable: 'Keenable', duckduckgo: 'DuckDuckGo', jina: 'Jina Reader', firecrawl: 'Firecrawl' };
export const TOOL_LABELS: Record<string, string> = { mcp_web_search: 'Web Search', mcp_web_fetch: 'Web Fetch' };

// The key each backend takes (mirrors webtools.KeyEnv); '' = none.
const BACKEND_KEY: Record<string, string> = { deepseek: 'DEEPSEEK_API_KEY', serper: 'SERPER_API_KEY', keenable: 'KEENABLE_API_KEY', jina: 'JINA_API_KEY', firecrawl: 'FIRECRAWL_API_KEY' };
export const keyEnvFor = (backend: string) => BACKEND_KEY[backend] ?? '';

// Backends that work without their key (mirrors webtools.KeyOptional).
const OPTIONAL_KEY = new Set(['jina', 'firecrawl']);
export const keyOptional = (backend: string) => OPTIONAL_KEY.has(backend);

/** How a source stands on keys, for the source menu: none, optional, or required (''). */
export const keyNeed = (backend: string): 'none' | 'optional' | '' =>
    !keyEnvFor(backend) ? 'none' : keyOptional(backend) ? 'optional' : '';

// Unsaved edits. A key absent from `keys` is unchanged; '' removes it.
export interface WebToolDraft {
    backends: Record<string, string>;
    keys: Record<string, string>;
}

export const emptyDraft = (): WebToolDraft => ({ backends: {}, keys: {} });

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
    if (!Object.keys(backends).length && !Object.keys(keys).length) return null;
    return { backends, keys };
};
