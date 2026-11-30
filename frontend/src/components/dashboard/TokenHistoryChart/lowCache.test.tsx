import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, render } from '@testing-library/react';
import { ThemeProvider, createTheme } from '@mui/material/styles';
import {
    LOW_CACHE_HIT_RATE_THRESHOLD_PERCENT,
    assessCacheBucket,
    computeCacheHitRate,
    isPartialBucket,
    lowCacheTone,
    summarizeLowCache,
} from './lowCache';
import { formatChartData } from './utils';
import { LowCacheMark } from './components';
import type { TimeSeriesData } from './types';

vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key }) }));

afterEach(cleanup);

const HOUR = 60 * 60 * 1000;
const NOW = Date.parse('2026-11-30T12:00:00Z');

describe('computeCacheHitRate', () => {
    it('is cache_read / (cache_read + input) as a percentage', () => {
        expect(computeCacheHitRate(800, 200)).toBeCloseTo(80);
    });

    it('treats an all-cache bucket as 100% (no input is not a miss)', () => {
        expect(computeCacheHitRate(1000, 0)).toBe(100);
    });

    it('treats an all-input bucket as 0%', () => {
        expect(computeCacheHitRate(0, 1000)).toBe(0);
    });

    it('returns 0 rather than NaN with no prompt traffic at all', () => {
        expect(computeCacheHitRate(0, 0)).toBe(0);
    });
});

describe('isPartialBucket', () => {
    it('is true for the bucket that contains now (inclusive start, exclusive end)', () => {
        expect(isPartialBucket(NOW, HOUR, NOW)).toBe(true);
        expect(isPartialBucket(NOW, HOUR, NOW + HOUR - 1)).toBe(true);
    });

    it('is false for a closed bucket', () => {
        expect(isPartialBucket(NOW - 2 * HOUR, HOUR, NOW)).toBe(false);
        expect(isPartialBucket(NOW, HOUR, NOW + HOUR)).toBe(false);
        expect(isPartialBucket(NOW, HOUR, NOW - 1)).toBe(false);
    });

    it('is false for an unparsable bucket start', () => {
        expect(isPartialBucket(NaN, HOUR, NOW)).toBe(false);
    });
});

describe('assessCacheBucket', () => {
    const closed = (cacheReadTokens: number, inputTokens: number) => assessCacheBucket({
        cacheReadTokens,
        inputTokens,
        bucketStartMs: NOW - 2 * HOUR,
        bucketMs: HOUR,
        nowMs: NOW,
    });

    it('flags a completed bucket below the threshold', () => {
        const result = closed(100, 900);
        expect(result.cacheHitRate).toBeCloseTo(10);
        expect(result.isLowCache).toBe(true);
        expect(result.isPartial).toBe(false);
    });

    it('does not flag exactly at the threshold (strictly below)', () => {
        const result = closed(LOW_CACHE_HIT_RATE_THRESHOLD_PERCENT, 100 - LOW_CACHE_HIT_RATE_THRESHOLD_PERCENT);
        expect(result.cacheHitRate).toBeCloseTo(LOW_CACHE_HIT_RATE_THRESHOLD_PERCENT);
        expect(result.isLowCache).toBe(false);
    });

    it('does not flag a bucket with no prompt traffic', () => {
        const result = closed(0, 0);
        expect(result.hasPromptTraffic).toBe(false);
        expect(result.isLowCache).toBe(false);
    });

    it('does not flag the in-progress bucket even when its rate is low', () => {
        const result = assessCacheBucket({
            cacheReadTokens: 10,
            inputTokens: 990,
            bucketStartMs: NOW - 30 * 60 * 1000,
            bucketMs: HOUR,
            nowMs: NOW,
        });
        expect(result.isPartial).toBe(true);
        expect(result.isLowCache).toBe(false);
    });

    it('treats cache writes already inside input as misses via the denominator', () => {
        // input_tokens already contains the write portion, so 900 miss-ish
        // tokens against 100 reads is 10%, not a fabricated higher rate.
        expect(closed(100, 900).cacheHitRate).toBeCloseTo(10);
    });
});

describe('lowCacheTone', () => {
    it('escalates to error below the critical rate and is warning above it', () => {
        expect(lowCacheTone(10)).toBe('error');
        expect(lowCacheTone(20)).toBe('warning');
    });
});

describe('summarizeLowCache', () => {
    const point = (cacheHitRate: number, isLowCache: boolean, hasPromptTraffic = true, isPartial = false) =>
        ({ cacheHitRate, isLowCache, hasPromptTraffic, isPartial });

    it('counts low buckets and the lowest rate, excluding partial and empty buckets', () => {
        const summary = summarizeLowCache([
            point(10, true),
            point(55, false),
            point(5, true),
            point(8, false, true, true), // in progress — excluded
            point(0, false, false), // no traffic — excluded
        ]);
        expect(summary.lowCount).toBe(2);
        expect(summary.evaluatedCount).toBe(3);
        expect(summary.minHitRate).toBeCloseTo(5);
    });

    it('reports an empty summary when there is nothing to evaluate', () => {
        expect(summarizeLowCache([])).toEqual({ lowCount: 0, evaluatedCount: 0, minHitRate: null });
    });
});

describe('formatChartData low-cache annotation', () => {
    const row = (timestamp: string, cache: number, input: number): TimeSeriesData => ({
        timestamp,
        request_count: 1,
        input_tokens: input,
        output_tokens: 10,
        cache_read_tokens: cache,
        cache_write_tokens: 0,
    });

    it('flags a closed low-cache bucket', () => {
        const [point] = formatChartData([row('2026-11-28T00:00:00Z', 100, 900)], true, 24 * HOUR, NOW);
        expect(point.isLowCache).toBe(true);
        expect(point.cacheHitRate).toBeCloseTo(10);
    });

    it('does not flag an empty bucket', () => {
        const [point] = formatChartData([row('2026-11-29T00:00:00Z', 0, 0)], true, 24 * HOUR, NOW);
        expect(point.hasPromptTraffic).toBe(false);
        expect(point.isLowCache).toBe(false);
    });

    it('does not flag the ongoing day bucket', () => {
        // Bucket starts at today's midnight and still contains NOW.
        const [point] = formatChartData([row('2026-11-30T00:00:00Z', 100, 900)], true, 24 * HOUR, NOW);
        expect(point.isPartial).toBe(true);
        expect(point.isLowCache).toBe(false);
    });

    it('parses Unix-second timestamps from the backend', () => {
        const unixSeconds = String(Math.floor((NOW - 2 * 24 * HOUR) / 1000));
        const [point] = formatChartData([row(unixSeconds, 100, 900)], true, 24 * HOUR, NOW);
        expect(point.isLowCache).toBe(true);
    });
});

describe('LowCacheMark', () => {
    it('renders a warning dot at the requested position', () => {
        const { container } = render(
            <ThemeProvider theme={createTheme()}>
                <svg>
                    <LowCacheMark cx={10} cy={20} tone="error" />
                </svg>
            </ThemeProvider>,
        );
        const circle = container.querySelector('circle');
        expect(circle).not.toBeNull();
        expect(circle?.getAttribute('cx')).toBe('10');
        expect(circle?.getAttribute('cy')).toBe('20');
    });
});
