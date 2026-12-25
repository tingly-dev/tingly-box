// Shared utilities for TokenHistoryChart components

import type { ChartDataPoint, TimeSeriesData } from './types';
import { formatNumber } from '@/features/dashboard/chartStyles';
import { assessCacheBucket } from './lowCache';

/**
 * Parse an API timestamp — either Unix seconds (the backend bucketing emits
 * Unix-second strings) or an ISO string (older/mock payloads) — to epoch ms.
 * Returns NaN when it cannot be parsed.
 */
export const parseTimestampMs = (timestamp: string): number => {
    if (!timestamp) return NaN;
    const timestampNum = parseInt(timestamp, 10);
    if (!isNaN(timestampNum) && timestampNum > 1000000000 && timestampNum < 9999999999) {
        return timestampNum * 1000;
    }
    return new Date(timestamp).getTime();
};

/**
 * Typical spacing between consecutive buckets, in ms, used to decide whether
 * the last bucket is still accumulating. Falls back to `fallbackMs` when there
 * are fewer than two points. Median (not mean) so a single gap from a quiet
 * period does not inflate the whole cadence.
 */
export const medianTimestampStep = (timestamps: string[], fallbackMs: number): number => {
    const times = timestamps.map(parseTimestampMs).filter((t) => Number.isFinite(t)).sort((a, b) => a - b);
    if (times.length < 2) return fallbackMs;
    const diffs: number[] = [];
    for (let i = 1; i < times.length; i += 1) {
        const d = times[i] - times[i - 1];
        if (d > 0) diffs.push(d);
    }
    if (!diffs.length) return fallbackMs;
    diffs.sort((a, b) => a - b);
    return diffs[Math.floor(diffs.length / 2)];
};

export const formatTimeLabel = (timestamp: string, isDayMode: boolean): string => {
    if (!timestamp) return '';

    let date: Date;
    const timestampNum = parseInt(timestamp, 10);

    if (!isNaN(timestampNum) && timestampNum > 1000000000 && timestampNum < 9999999999) {
        date = new Date(timestampNum * 1000);
    } else {
        date = new Date(timestamp);
    }

    if (isNaN(date.getTime())) {
        console.warn('Invalid timestamp:', timestamp);
        return '';
    }

    const pad = (n: number) => String(n).padStart(2, '0');

    if (isDayMode) {
        return `${pad(date.getMonth() + 1)}/${pad(date.getDate())}`;
    }

    return `${pad(date.getMonth() + 1)}/${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`;
};

export const formatTooltipTime = (timestamp: string, isDayMode: boolean): string => {
    if (!timestamp) return timestamp;

    let date: Date;
    const timestampNum = parseInt(timestamp, 10);

    if (!isNaN(timestampNum) && timestampNum > 1000000000 && timestampNum < 9999999999) {
        date = new Date(timestampNum * 1000);
    } else {
        date = new Date(timestamp);
    }

    if (isNaN(date.getTime())) {
        return timestamp;
    }

    const options: Intl.DateTimeFormatOptions = {
        month: 'short',
        day: 'numeric',
    };

    // Only show time in hour mode, not in day mode
    if (!isDayMode) {
        options.hour = '2-digit';
        options.minute = '2-digit';
    }

    return date.toLocaleDateString('en-US', options);
};

/**
 * Map API buckets to chart points and attach the low-cache assessment.
 *
 * `bucketMs` is the bucket's coverage (1 day for the daily chart, the observed
 * cadence for the 5-minute chart); `nowMs` fixes which bucket is still
 * accumulating so it is never flagged as low cache.
 */
export const formatChartData = (
    data: TimeSeriesData[],
    isDayMode: boolean,
    bucketMs: number,
    nowMs: number = Date.now(),
): ChartDataPoint[] => {
    return data.map((item) => {
        const cache = item.cache_read_tokens || 0;
        const input = item.input_tokens || 0;
        const assessment = assessCacheBucket({
            cacheReadTokens: cache,
            inputTokens: input,
            bucketStartMs: parseTimestampMs(item.timestamp),
            bucketMs,
            nowMs,
        });
        return {
            timestamp: item.timestamp,
            time: formatTimeLabel(item.timestamp, isDayMode),
            timeFull: formatTooltipTime(item.timestamp, isDayMode),
            inputTokens: item.input_tokens,
            outputTokens: item.output_tokens,
            cacheTokens: cache,
            cacheWriteTokens: item.cache_write_tokens || 0,
            ...assessment,
        };
    });
};

export const calculateLabelInterval = (dataLength: number): number => {
    if (dataLength <= 7) return 0;
    if (dataLength <= 14) return 1;
    if (dataLength <= 30) return 4;
    return Math.ceil(dataLength / 6);
};

export const formatYAxis = formatNumber;

export const formatTooltipValue = formatNumber;

