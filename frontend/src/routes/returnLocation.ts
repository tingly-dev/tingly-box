import { createPath, type Path } from 'react-router-dom';
import { sessionStore } from '@/utils/browserStorage';

const redirectKey = 'redirectAfterLogin';

export function localUrl(value: string): URL | undefined {
    if (!value.startsWith('/') || value.startsWith('//') || value.includes('\\')) return;
    try {
        const url = new URL(value, window.location.href);
        if (url.origin === window.location.origin && !url.pathname.startsWith('//')) return url;
    } catch {
        // Ignore malformed stored locations.
    }
}

// A sign-in round trip keeps the full requested location. Only navigation
// memory filters query parameters for future launches.
export function saveLoginReturn(location: Path | null) {
    sessionStore.set(redirectKey, location && createPath(location));
}

export function loginDestination({ search, state }: { search: string; state?: { from?: Path } | null }) {
    const next = new URLSearchParams(search).get('next');
    const from = state?.from;
    const target = next || (from?.pathname && createPath(from)) || sessionStore.get(redirectKey);
    const url = target && localUrl(target);
    if (!url || /^\/login(?:\/|$)/i.test(url.pathname)) return '/';
    return createPath(url);
}
