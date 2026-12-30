import { describe, expect, it } from 'vitest';
import { SCENARIOS } from './scenarioRegistry';

describe('scenario registry', () => {
    it('lists Amp as a hideable agent page', () => {
        const amp = SCENARIOS.find((s) => s.id === 'amp');
        expect(amp).toBeDefined();
        expect(amp?.path).toBe('/agent/amp');
        expect(amp?.labelKey).toBe('layout.nav.useAmp');
        expect(amp?.descKey).toBe('scenarioOverview.descriptions.amp');
        expect(amp?.hideable).toBe(true);
        // The icon is rendered through the shared brand-icon component.
        expect(amp?.icon(20)).toBeTruthy();
    });
});
