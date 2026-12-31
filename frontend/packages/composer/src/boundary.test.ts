import { describe, expect, it } from 'vitest';

// The core never knows its hosts: it imports only React, MUI, Tabler icons,
// react-i18next, @tingly/ui and its own files (.design/composer-package.md).
const SOURCES = import.meta.glob(['./**/*.{ts,tsx}', '!./**/*.test.{ts,tsx}'], { query: '?raw', import: 'default', eager: true }) as Record<string, string>;
const ALLOWED = /^(react|react-dom|react-i18next|@mui\/material(\/.*)?|@tabler\/icons-react|@tingly\/ui(\/.*)?|\.\/.*)$/;

describe('@tingly/composer imports', () => {
    it('reaches no host package', () => {
        const bad = Object.entries(SOURCES).flatMap(([file, src]) =>
            [...src.matchAll(/\bfrom\s+['"]([^'"]+)['"]/g)].map((m) => m[1]).filter((spec) => !ALLOWED.test(spec)).map((spec) => `${file}: ${spec}`));
        expect(Object.keys(SOURCES).length).toBeGreaterThan(5);
        expect(bad).toEqual([]);
    });
});
