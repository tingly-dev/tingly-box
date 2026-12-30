// Whether a quota reading describes the provider now (.design/quota-freshness.md).
// The server judges it (`freshness`): a reading kept past a failed or refused
// fetch, or one older than a day, is last-known — shown dimmed with a "Last
// known, not current" line, never as current quota. A server too old to send
// `freshness` is judged here the same way from `last_error` and `fetched_at`.

/** How long a successful reading counts as current; matches quota.DefaultFreshFor. */
export const QUOTA_FRESH_FOR_MS = 24 * 60 * 60 * 1000;

export interface QuotaFreshnessFields {
    freshness?: string | null;
    last_error?: string | null;
    fetched_at?: string | null;
}

export function isQuotaCurrent(q: QuotaFreshnessFields | undefined | null, now = Date.now()): boolean {
    if (!q) return false;
    if (q.freshness) return q.freshness === 'fresh';
    if (q.last_error) return false;
    const fetchedAt = q.fetched_at ? Date.parse(q.fetched_at) : NaN;
    // No time to judge by (an older server's route segments): as before, current.
    return !Number.isFinite(fetchedAt) || now - fetchedAt <= QUOTA_FRESH_FOR_MS;
}

/** Opacity for figures that are not current, the same dimming QuotaCell has always used. */
export const NOT_CURRENT_OPACITY = 0.5;
