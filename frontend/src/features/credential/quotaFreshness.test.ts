import {describe, expect, it} from 'vitest';
import {QUOTA_FRESH_FOR_MS, isQuotaCurrent} from './quotaFreshness';

describe('isQuotaCurrent', () => {
    const now = Date.parse('2026-12-20T12:00:00Z');
    const ago = (ms: number) => new Date(now - ms).toISOString();

    it("goes by the server's verdict when it sends one", () => {
        expect(isQuotaCurrent({freshness: 'fresh', fetched_at: ago(2 * QUOTA_FRESH_FOR_MS)}, now)).toBe(true);
        for (const f of ['stale', 'failed', 'unauthorized']) {
            expect(isQuotaCurrent({freshness: f, fetched_at: ago(0)}, now)).toBe(false);
        }
    });

    it('judges an older server the same way: an error or a day old is not current', () => {
        expect(isQuotaCurrent({fetched_at: ago(60_000)}, now)).toBe(true);
        expect(isQuotaCurrent({fetched_at: ago(60_000), last_error: 'unexpected status code: 403'}, now)).toBe(false);
        expect(isQuotaCurrent({fetched_at: ago(QUOTA_FRESH_FOR_MS + 1)}, now)).toBe(false);
    });

    it('keeps route segments without a time current, as before', () => {
        expect(isQuotaCurrent({}, now)).toBe(true);
        expect(isQuotaCurrent(undefined, now)).toBe(false);
    });
});
