import type { ConfigProvider } from '@/features/routing/RoutingGraphTypes';
import { normalizeProviderTiers } from './utils';

function provider(uuid: string, tier?: number): ConfigProvider {
    return { uuid, provider: `provider-${uuid}`, model: `model-${uuid}`, tier };
}

describe('normalizeProviderTiers', () => {
    it('renumbers the tiers in use from T0 without gaps', () => {
        const normalized = normalizeProviderTiers([
            provider('a', 2),
            provider('b', 4),
            provider('c', 4),
            provider('d', 7),
        ]);

        expect(normalized.map(({ tier }) => tier)).toEqual([0, 1, 1, 2]);
    });

    it('closes a gap after the last provider in a tier is removed', () => {
        const normalized = normalizeProviderTiers([
            provider('primary', 0),
            provider('fallback', 2),
        ]);

        expect(normalized.map(({ tier }) => tier)).toEqual([0, 1]);
    });

    it('treats an omitted tier as T0', () => {
        const normalized = normalizeProviderTiers([
            provider('default'),
            provider('fallback', 3),
        ]);

        expect(normalized.map(({ tier }) => tier)).toEqual([0, 1]);
    });

    it('does not mutate provider objects supplied by React state', () => {
        const providers = [provider('a', 3), provider('b', 8)];
        const normalized = normalizeProviderTiers(providers);

        expect(providers.map(({ tier }) => tier)).toEqual([3, 8]);
        expect(normalized.map(({ tier }) => tier)).toEqual([0, 1]);
        expect(normalized[0]).not.toBe(providers[0]);
        expect(normalized[1]).not.toBe(providers[1]);
    });

    it('handles an empty provider list', () => {
        expect(normalizeProviderTiers([])).toEqual([]);
    });
});
