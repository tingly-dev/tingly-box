// Low-cache annotation for the usage dashboard time-series charts.
//
// Definition (canonical — see .design/usage-analytics.md §"Cache hit rate"):
//
//   cache_hit_rate = cache_read / (cache_read + input)
//
// Cache writes are already part of `input` (`cache_write_tokens ⊂ input_tokens`),
// so a write counts as a miss in the denominator — the same reading the stat
// cards use via getCacheHitRate() in ../chartStyles.
//
// A bucket is flagged as "low cache" only when all of these hold:
//   - it has prompt traffic (cache_read + input > 0). An empty bucket, or one
//     that only carries output/error tokens, has no prompt to judge — that is
//     not a 0% miss and must not be reported as one.
//   - it is a closed bucket, not the bucket that contains "now" (today's
//     ongoing day / 5-minute bucket). That bucket holds a small, unrepresentative
//     sample and would otherwise flag spuriously while it is still filling.
//   - its hit rate is below LOW_CACHE_HIT_RATE_THRESHOLD_PERCENT.
//
// There is no per-user setting yet: the threshold is one exported constant so
// every chart, tooltip and the summary chip read the same number. Making it
// configurable later means threading this value through, not hunting literals.

/** Buckets below this cache hit rate (%) are highlighted. */
export const LOW_CACHE_HIT_RATE_THRESHOLD_PERCENT = 30;

/** Below this the highlight escalates from "warning" to "error". */
export const LOW_CACHE_CRITICAL_HIT_RATE_PERCENT = 20;

export type CacheTone = 'warning' | 'error';

export interface CacheBucketAssessment {
    /** Cache hit rate as a percentage (0..100). 0 when there is no prompt traffic. */
    cacheHitRate: number;
    /** Whether the bucket has any prompt tokens to judge (cache_read + input > 0). */
    hasPromptTraffic: boolean;
    /** Whether the bucket contains "now", i.e. it is still accumulating. */
    isPartial: boolean;
    /** Whether the bucket should be highlighted as low cache. */
    isLowCache: boolean;
}

/** cache_read / (cache_read + input) as a percentage; 0 with no prompt traffic. */
export const computeCacheHitRate = (cacheReadTokens: number, inputTokens: number): number => {
    const denominator = (cacheReadTokens || 0) + (inputTokens || 0);
    return denominator > 0 ? (cacheReadTokens / denominator) * 100 : 0;
};

/** True when [bucketStartMs, bucketStartMs + bucketMs) contains `nowMs`. */
export const isPartialBucket = (bucketStartMs: number, bucketMs: number, nowMs: number): boolean =>
    Number.isFinite(bucketStartMs) &&
    bucketMs > 0 &&
    bucketStartMs <= nowMs &&
    nowMs < bucketStartMs + bucketMs;

/** Classify one bucket for the low-cache annotation. */
export const assessCacheBucket = ({
    cacheReadTokens,
    inputTokens,
    bucketStartMs,
    bucketMs,
    nowMs,
}: {
    cacheReadTokens: number;
    inputTokens: number;
    bucketStartMs: number;
    bucketMs: number;
    nowMs: number;
}): CacheBucketAssessment => {
    const cacheRead = Math.max(0, cacheReadTokens || 0);
    const input = Math.max(0, inputTokens || 0);
    const hasPromptTraffic = cacheRead + input > 0;
    const cacheHitRate = computeCacheHitRate(cacheRead, input);
    const isPartial = isPartialBucket(bucketStartMs, bucketMs, nowMs);
    const isLowCache =
        hasPromptTraffic &&
        !isPartial &&
        cacheHitRate < LOW_CACHE_HIT_RATE_THRESHOLD_PERCENT;
    return { cacheHitRate, hasPromptTraffic, isPartial, isLowCache };
};

/** Status tone for a low-cache highlight: warning, escalating to error when very low. */
export const lowCacheTone = (cacheHitRate: number): CacheTone =>
    cacheHitRate < LOW_CACHE_CRITICAL_HIT_RATE_PERCENT ? 'error' : 'warning';

export interface LowCacheSummary {
    /** Number of buckets flagged low cache. */
    lowCount: number;
    /** Number of buckets that were eligible for judging (traffic + closed). */
    evaluatedCount: number;
    /** Lowest hit rate among evaluated buckets (%), or null when none were evaluated. */
    minHitRate: number | null;
}

/** Aggregate the low-cache reading across a chart's buckets for the summary chip. */
export const summarizeLowCache = (
    points: Pick<CacheBucketAssessment, 'isLowCache' | 'hasPromptTraffic' | 'isPartial' | 'cacheHitRate'>[],
): LowCacheSummary => {
    let lowCount = 0;
    let evaluatedCount = 0;
    let minHitRate: number | null = null;
    for (const point of points) {
        if (!point.hasPromptTraffic || point.isPartial) continue;
        evaluatedCount += 1;
        if (minHitRate === null || point.cacheHitRate < minHitRate) {
            minHitRate = point.cacheHitRate;
        }
        if (point.isLowCache) lowCount += 1;
    }
    return { lowCount, evaluatedCount, minHitRate };
};
