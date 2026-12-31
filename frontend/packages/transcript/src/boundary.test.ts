import { describe, expect, it } from 'vitest';

// The transcript never knows its hosts: it imports only React, MUI, i18n, the
// Markdown engine, the highlighter, @tingly/ui and its own files — not
// Projects, and not @tingly/composer (the two packages sit side by side).
const SOURCES = import.meta.glob(['./**/*.{ts,tsx}', '!./**/*.test.{ts,tsx}'], { query: '?raw', import: 'default', eager: true }) as Record<string, string>;
const ALLOWED = /^(react|react-dom|react-i18next|i18next|@mui\/material(\/.*)?|@tabler\/icons-react|@ant-design\/x-markdown|prism-react-renderer|@tingly\/ui(\/.*)?|\.\/.*)$/;

describe('@tingly/transcript imports', () => {
    it('reaches no host package', () => {
        const bad = Object.entries(SOURCES).flatMap(([file, src]) =>
            [...src.matchAll(/(?:^\s*(?:import|export)\b[^;]*?\bfrom\s+|\bimport\()['"]([^'"]+)['"]/gm)].map((m) => m[1]).filter((spec) => !ALLOWED.test(spec)).map((spec) => `${file}: ${spec}`));
        expect(Object.keys(SOURCES).length).toBeGreaterThan(10);
        expect(bad).toEqual([]);
    });
});
