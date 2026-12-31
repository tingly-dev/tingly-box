
/** 12345 → "12.3k", 1500000 → "1.5M". Token counts are shown as concrete values. */
export function formatTokens(n: number): string {
    if (n >= 1_000_000) return `${trim(n / 1_000_000)}M`;
    if (n >= 1_000) return `${trim(n / 1_000)}k`;
    return String(n);
}

function trim(x: number): string {
    return x >= 100 ? String(Math.round(x)) : x.toFixed(1).replace(/\.0$/, '');
}

// One byte formatter for Projects and its composer.
export { formatBytes } from '@tingly/composer';

// Relative times are the transcript's (its cards show them too).
export { timeAgo } from '@tingly/transcript/format';

/** The last part of a folder path (either separator), or the path itself for a root. */
export function folderName(path: string): string {
    return path.replace(/[\\/]+$/, '').split(/[\\/]/).pop() || path;
}

/**
 * A model id as short as it still reads, for a pill (the full id is in its
 * title): without a provider path (`openrouter/anthropic/…`), the `claude-`
 * every Claude model starts with, and a date stamp (`-20250929`), so what is
 * left starts with the family and version and a cut at the end hides only the
 * least telling part.
 */
export function shortModel(model: string | undefined): string {
    const id = (model ?? '').trim();
    const short = (id.split('/').filter(Boolean).pop() ?? '').replace(/^claude-/, '').replace(/-\d{8}(?=-|$)/, '');
    return short || id;
}
