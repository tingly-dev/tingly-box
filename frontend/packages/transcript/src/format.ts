import { serverNow } from './serverClock';

/** Intl rejects some tags browsers report (a POSIX "en-US@posix", say) and
 * would take the page down with it; fall back to the runtime default. */
function relativeFormat(locale: string, style: 'long' | 'narrow' = 'long'): Intl.RelativeTimeFormat {
    try {
        return new Intl.RelativeTimeFormat(locale, { numeric: 'auto', style });
    } catch {
        return new Intl.RelativeTimeFormat(undefined, { numeric: 'auto', style });
    }
}

/** Relative time ("3 min ago") using the browser's locale; `short` is the narrow form ("3m ago") for tight rows. */
export function timeAgo(iso: string | undefined, locale: string, short = false, now: number = serverNow()): string {
    if (!iso) return '';
    const diff = (new Date(iso).getTime() - now) / 1000;
    const rtf = relativeFormat(locale, short ? 'narrow' : 'long');
    const abs = Math.abs(diff);
    if (abs < 60) return rtf.format(Math.round(diff), 'second');
    if (abs < 3600) return rtf.format(Math.round(diff / 60), 'minute');
    if (abs < 86400) return rtf.format(Math.round(diff / 3600), 'hour');
    if (abs < 86400 * 30) return rtf.format(Math.round(diff / 86400), 'day');
    if (abs < 86400 * 365) return rtf.format(Math.round(diff / (86400 * 30)), 'month');
    return rtf.format(Math.round(diff / (86400 * 365)), 'year');
}
