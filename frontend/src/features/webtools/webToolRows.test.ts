import { describe, expect, it } from 'vitest';
import { draftRequest, emptyDraft, keyInvalid, rowState, type WebToolSetup } from './webToolRows';

const setup = (over: Partial<WebToolSetup> = {}): WebToolSetup => ({
    tools: [
        { name: 'mcp_web_search', backend: 'deepseek', backends: ['deepseek', 'serper'], state: 'needs_key' },
        { name: 'mcp_web_fetch', backend: 'jina', backends: ['deepseek', 'jina'], state: 'ready' },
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
