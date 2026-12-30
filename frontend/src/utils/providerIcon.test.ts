import { beforeEach, describe, expect, it, vi } from 'vitest';

// The two catalog sources the icon lookup reads from: the slim ?view=icons
// projection and, while that stands down, the full catalog.
const slim = vi.hoisted(() => ({ current: null as Record<string, any> | null }));
const full = vi.hoisted(() => ({ current: {} as Record<string, any> }));

vi.mock('@/services/providerIconCatalog', () => ({
    getProviderIconCatalogSync: () => slim.current,
    useProviderIconCatalogLoaded: () => {},
}));
vi.mock('@/services/serviceProviders', () => ({
    getServiceProvidersSync: () => full.current,
    useProviderCatalogLoaded: () => {},
}));

const { providerIconId } = await import('./providerIcon');

beforeEach(() => {
    slim.current = null;
    full.current = {};
});

describe('providerIconId', () => {
    it('answers a Tingly-Box upstream by its route', () => {
        expect(providerIconId({ api_base: 'https://edge.example.com/tingly/claude_code' })).toBe('tinglybox');
        expect(providerIconId({ api_base: 'http://localhost:12315/tingly/openai' })).toBe('tinglybox');
    });

    it('answers an OAuth provider by its issuer', () => {
        expect(providerIconId({ oauth_detail: { provider_type: 'claude_code' } })).toBe('claudecode');
        expect(providerIconId({ oauth_detail: { issuer: 'kimi_code_intl' } })).toBe('kimi');
        expect(providerIconId({ oauth_detail: { issuer: 'some_new_issuer' } })).toBe('some_new_issuer');
    });

    it('matches a plain API-key provider by its API host', () => {
        slim.current = {
            'openai-com': { id: 'openai-com', icon: 'openai', canonical_domain: 'api.openai.com', base_url_openai: 'https://api.openai.com/v1' },
        };
        expect(providerIconId({ api_base: 'https://api.openai.com/v1' })).toBe('openai');
        expect(providerIconId({ api_base: 'api.openai.com' })).toBe('openai');
        // A dot-separated suffix of the catalog host still matches.
        expect(providerIconId({ api_base: 'https://eu.api.openai.com/v1' })).toBe('openai');
        expect(providerIconId({ api_base: 'https://api.anthropic.com' })).toBeUndefined();
    });

    it('prefers the longest matching host', () => {
        slim.current = {
            broad: { id: 'broad', icon: 'broad', canonical_domain: 'example.com' },
            narrow: { id: 'narrow', icon: 'narrow', canonical_domain: 'api.example.com' },
        };
        expect(providerIconId({ api_base: 'https://api.example.com/v1' })).toBe('narrow');
        expect(providerIconId({ api_base: 'https://www.example.com' })).toBe('broad');
    });

    it('skips OAuth templates, which are picked by issuer instead', () => {
        slim.current = {
            'claude-code': { id: 'claude-code', icon: 'claudecode', auth_type: 'oauth', canonical_domain: 'api.anthropic.com' },
            anthropic: { id: 'anthropic', icon: 'anthropic', canonical_domain: 'api.anthropic.com' },
        };
        expect(providerIconId({ api_base: 'https://api.anthropic.com' })).toBe('anthropic');
    });

    it('falls back to the full catalog when the slim projection is not loaded', () => {
        full.current = {
            anthropic: { id: 'anthropic', icon: 'anthropic', canonical_domain: 'api.anthropic.com' },
        };
        expect(providerIconId({ api_base: 'https://api.anthropic.com' })).toBe('anthropic');
    });

    it('returns undefined when nothing matches', () => {
        expect(providerIconId(undefined)).toBeUndefined();
        expect(providerIconId({})).toBeUndefined();
        expect(providerIconId({ api_base: '' })).toBeUndefined();
    });
});
