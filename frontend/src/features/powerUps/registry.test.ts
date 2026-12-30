import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';
import en from '@/i18n/locales/en';
import zh from '@/i18n/locales/zh';
import ru from '@/i18n/locales/ru';
import { POWER_UP_FLAGS } from '@/constants/powerUpFlags';
import { POWER_UPS } from './registry';

// The backend's power-up switches: constant.KnownExtensionBoolFlags, keys
// resolved through their `ExtensionXxx = "value"` constants.
function backendPowerUpFlags(): string[] {
    const src = readFileSync(resolve(__dirname, '../../../../internal/constant/flag.go'), 'utf8');
    const consts = new Map([...src.matchAll(/^\s*(Extension\w+)\s*=\s*"([^"]+)"/gm)].map((m) => [m[1], m[2]]));
    const body = src.match(/var KnownExtensionBoolFlags = map\[string\]bool\{([\s\S]*?)\n\}/);
    expect(body, 'KnownExtensionBoolFlags not found in flag.go').not.toBeNull();
    return [...body![1].matchAll(/^\s*(Extension\w+)\s*:\s*true/gm)].map((m) => {
        const value = consts.get(m[1]);
        expect(value, `${m[1]} has no string constant`).toBeDefined();
        return value!;
    });
}

const lookup = (dict: Record<string, unknown>, key: string): unknown =>
    key.split('.').reduce<unknown>((node, part) => (node as Record<string, unknown> | undefined)?.[part], dict);

describe('power-up registry completeness', () => {
    // A flag the backend can switch but the registry lacks would be missing
    // from both the gear and System → Experimental: that is how Remote was
    // left out of the gear.
    it('has a row for every backend power-up flag, and no other', () => {
        expect([...POWER_UP_FLAGS].sort()).toEqual(backendPowerUpFlags().sort());
    });

    it('lists the registry rows in the flag order', () => {
        expect(POWER_UPS.map((p) => p.key)).toEqual([...POWER_UP_FLAGS]);
    });

    it.each([['en', en], ['zh', zh], ['ru', ru]] as const)('has every row label in %s', (_lng, dict) => {
        for (const p of POWER_UPS) {
            for (const key of [p.nameKey, p.descriptionKey, p.enabledNotice?.key]) {
                if (!key) continue;
                expect(typeof lookup(dict, key), `${p.key}: ${key}`).toBe('string');
            }
            expect(p.nameKey || p.name, `${p.key} has no name`).toBeTruthy();
        }
    });
});

