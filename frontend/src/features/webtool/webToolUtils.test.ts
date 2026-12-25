import { describe, expect, it } from 'vitest';
import { draftRequest, effectiveTools, emptyDraft, keyFreeSources, keyInvalid, rowState, sourceSummary, toggleRuleTool, unreadyTools, type Inherited, type WebToolSetup } from './webToolUtils';

const setup = (over: Partial<WebToolSetup> = {}): WebToolSetup => ({
    tools: [
        { name: 'mcp_web_search', backend: 'deepseek', backends: ['deepseek', 'serper', 'keenable', 'duckduckgo', 'firecrawl'], state: 'needs_key' },
        { name: 'mcp_web_fetch', backend: 'jina', backends: ['deepseek', 'jina', 'firecrawl'], state: 'ready' },
    ],
    keys: { DEEPSEEK_API_KEY: { set: false }, SERPER_API_KEY: { set: false } },
    ...over,
});

describe('rowState', () => {
    it('reports a missing key, and ready once one is typed', () => {
        const s = setup();
        expect(rowState(s, emptyDraft(), 'mcp_web_search')).toBe('needs_key');
        expect(rowState(s, { backends: {}, keys: { DEEPSEEK_API_KEY: 'sk-1' } }, 'mcp_web_search')).toBe('ready');
        expect(rowState(s, emptyDraft(), 'mcp_web_fetch')).toBe('ready');
    });

    it('uses the saved key and honours a pending removal', () => {
        const s = setup({ keys: { DEEPSEEK_API_KEY: { set: true, hint: 'sk-…1234' }, SERPER_API_KEY: { set: false } } });
        expect(rowState(s, emptyDraft(), 'mcp_web_search')).toBe('ready');
        expect(rowState(s, { backends: {}, keys: { DEEPSEEK_API_KEY: '' } }, 'mcp_web_search')).toBe('needs_key');
        // Switching Search to Serper needs the (unset) Serper key.
        expect(rowState(s, { backends: { mcp_web_search: 'serper' }, keys: {} }, 'mcp_web_search')).toBe('needs_key');
        expect(rowState(s, { backends: { mcp_web_search: 'jina' }, keys: {} }, 'mcp_web_search')).toBe('invalid');
        // Keenable (opt-in) needs its own key.
        expect(rowState(s, { backends: { mcp_web_search: 'keenable' }, keys: {} }, 'mcp_web_search')).toBe('needs_key');
        expect(rowState(s, { backends: { mcp_web_search: 'keenable' }, keys: { KEENABLE_API_KEY: 'k' } }, 'mcp_web_search')).toBe('ready');
        // DuckDuckGo needs no key at all.
        expect(rowState(s, { backends: { mcp_web_search: 'duckduckgo' }, keys: {} }, 'mcp_web_search')).toBe('ready');
        // Jina Reader's key is optional: ready with or without it, even when removed.
        expect(rowState(s, emptyDraft(), 'mcp_web_fetch')).toBe('ready');
        expect(rowState(s, { backends: {}, keys: { JINA_API_KEY: '' } }, 'mcp_web_fetch')).toBe('ready');
        expect(rowState(s, { backends: {}, keys: { JINA_API_KEY: 'j' } }, 'mcp_web_fetch')).toBe('ready');
        // Firecrawl's key is optional for both Search and Fetch.
        expect(rowState(s, { backends: { mcp_web_search: 'firecrawl' }, keys: {} }, 'mcp_web_search')).toBe('ready');
        expect(rowState(s, { backends: { mcp_web_fetch: 'firecrawl' }, keys: {} }, 'mcp_web_fetch')).toBe('ready');
        expect(rowState(s, { backends: { mcp_web_search: 'firecrawl' }, keys: { FIRECRAWL_API_KEY: 'fc-1' } }, 'mcp_web_search')).toBe('ready');
    });
});

describe('draftRequest', () => {
    it('sends only changes, trimmed, and null when nothing changed', () => {
        const s = setup();
        expect(draftRequest(s, emptyDraft())).toBeNull();
        expect(draftRequest(s, { backends: { mcp_web_fetch: 'jina' }, keys: {} })).toBeNull();
        expect(draftRequest(s, { backends: { mcp_web_search: 'serper' }, keys: { SERPER_API_KEY: ' k ', DEEPSEEK_API_KEY: '' } }))
            .toEqual({ backends: { mcp_web_search: 'serper' }, keys: { SERPER_API_KEY: 'k', DEEPSEEK_API_KEY: '' } });
    });

    it('flags keys with inner whitespace', () => {
        expect(keyInvalid('a b')).toBe(true);
        expect(keyInvalid(' ab ')).toBe(false);
        expect(keyInvalid(undefined)).toBe(false);
    });
});

describe('rule selection', () => {
    const agent: Inherited = { tools: ['mcp_web_search', 'mcp_web_fetch'] };
    const off: Inherited = { tools: [] };

    it('shows the inherited set until the rule has its own', () => {
        expect(effectiveTools('', agent)).toEqual(agent.tools);
        expect(effectiveTools('mcp_web_fetch', agent)).toEqual(['mcp_web_fetch']);
        expect(effectiveTools('none', agent)).toEqual([]);
    });

    it('copies the inherited set on the first change', () => {
        expect(toggleRuleTool('', agent, 'mcp_web_fetch')).toBe('mcp_web_search');
        expect(toggleRuleTool('', off, 'mcp_web_fetch')).toBe('mcp_web_fetch');
        expect(toggleRuleTool('none', agent, 'mcp_web_fetch')).toBe('mcp_web_fetch');
    });

    it('stores none only when empty would turn the inherited tools back on', () => {
        expect(toggleRuleTool('mcp_web_search', agent, 'mcp_web_search')).toBe('none');
        expect(toggleRuleTool('mcp_web_search', off, 'mcp_web_search')).toBe('');
    });
});

describe('agent switch helpers', () => {
    it('lists the tools that cannot run yet, and the key-free sources to suggest', () => {
        const s = setup();
        expect(unreadyTools(s, emptyDraft())).toEqual(['mcp_web_search']);
        expect(unreadyTools(s, { backends: { mcp_web_search: 'duckduckgo' }, keys: {} })).toEqual([]);
        expect(unreadyTools(s, { backends: { mcp_web_search: 'firecrawl' }, keys: {} })).toEqual([]);
        expect(keyFreeSources(s, 'mcp_web_search')).toEqual(['DuckDuckGo', 'Firecrawl']);
        expect(keyFreeSources(s, 'mcp_web_fetch')).toEqual(['Jina Reader', 'Firecrawl']);
    });

    it('names the saved sources for the chip', () => {
        expect(sourceSummary(setup())).toBe('DeepSeek / Jina Reader');
        expect(sourceSummary(setup(), ['mcp_web_fetch'])).toBe('Jina Reader');
    });
});
