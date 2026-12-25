import { afterEach } from 'vitest';
import { formatBytes, formatTokens, timeAgo, shortModel } from './format';
import { noteServerDate, resetServerClock } from './serverClock';
import { estimateTokens } from './tokens';

test('formatTokens shows concrete compact values', () => {
    expect(formatTokens(950)).toBe('950');
    expect(formatTokens(12_345)).toBe('12.3k');
    expect(formatTokens(100_000)).toBe('100k');
    expect(formatTokens(1_500_000)).toBe('1.5M');
});

test('formatBytes', () => {
    expect(formatBytes(78)).toBe('78 B');
    expect(formatBytes(3 * (1 << 30) + (1 << 29))).toBe('3.5 GB');
    expect(formatBytes(2048)).toBe('2 KB');
});

test('estimateTokens matches the backend estimate', () => {
    // Same cases as internal/knowledge TestEstimateTokens.
    expect(estimateTokens('')).toBe(0);
    expect(estimateTokens('abcd')).toBe(1);
    expect(estimateTokens('abcde')).toBe(2);
    expect(estimateTokens('你好世界')).toBe(4);
});

test('timeAgo survives a locale tag Intl rejects', () => {
    const iso = new Date(Date.now() - 120_000).toISOString();
    expect(() => timeAgo(iso, 'en-US@posix')).not.toThrow();
    expect(timeAgo(iso, 'en-US')).toBe('2 minutes ago');
});

describe('timeAgo on a server clock that differs from the browser', () => {
    afterEach(() => {
        vi.useRealTimers();
        resetServerClock();
    });

    test('measures against the server clock', () => {
        vi.useFakeTimers({ now: Date.parse('2026-11-04T13:48:53Z') });
        noteServerDate('Wed, 04 Nov 2026 13:45:49 GMT');
        expect(timeAgo('2026-11-04T13:45:39Z', 'en-US')).toBe('10 seconds ago');
    });
});

describe('shortModel', () => {
    it('keeps the family and version first: no provider path, claude- prefix or date stamp', () => {
        expect(shortModel('claude-haiku-4-5')).toBe('haiku-4-5');
        expect(shortModel('anthropic/claude-sonnet-4-5-20250929-custom-long-name')).toBe('sonnet-4-5-custom-long-name');
        expect(shortModel('openrouter/google/gemini-2.5-pro-preview-06-05')).toBe('gemini-2.5-pro-preview-06-05');
        expect(shortModel('claude-opus-4-1-20250805')).toBe('opus-4-1');
        expect(shortModel('通义千问-企业版-超长模型名称')).toBe('通义千问-企业版-超长模型名称');
        expect(shortModel('sonnet')).toBe('sonnet');
    });

    it('never empties a name it cannot shorten', () => {
        expect(shortModel('')).toBe('');
        expect(shortModel(undefined)).toBe('');
        expect(shortModel('claude-')).toBe('claude-');
        expect(shortModel('weird/')).toBe('weird');
    });
});
