import { isValidElement } from 'react';
import { matchRoutes, Navigate, type RouteObject } from 'react-router-dom';
import { lastAgentPath, rememberAgentPath } from '@/features/scenario/lastAgent';

const storageKey = 'layout.lastPage';

export function createPageMemory(routes: RouteObject[]) {
    // Validate stored URLs against the same routes used to render the app.
    // Only pages inside the signed-in layout participate.
    function destination(value: string) {
        if (!value.startsWith('/') || value.startsWith('//') || value.includes('\\')) return;
        const url = new URL(value, window.location.href);
        if (url.origin !== window.location.origin || url.pathname.startsWith('//')) return;
        const matches = matchRoutes(routes, url.pathname);
        const route = matches?.at(-1)?.route;
        if (!matches?.some(m => m.route.handle?.remember) || !route || route.handle?.remember === false) return;
        if (isValidElement(route.element) && route.element.type === Navigate) return;
        if (matches?.at(-1)?.params.profileId === 'new') return;

        // Never replay actions or copy arbitrary query strings into storage.
        const search = new URLSearchParams();
        for (const key of route.handle?.restoreParams ?? []) {
            const param = url.searchParams.get(key);
            if (param) search.set(key, param);
        }
        if (route.handle?.requiredParam && !search.has(route.handle.requiredParam)) return;
        return url.pathname + (search.size ? '?' + search.toString() : '');
    }

    function rememberPage({ pathname, search }: LocationParts) {
        try {
            const page = destination(pathname + search);
            if (!page) return;
            // Gateway already tracks its last visible configuration.
            if (rememberAgentPath(pathname)) localStorage.removeItem(storageKey);
            else localStorage.setItem(storageKey, page);
        } catch {
            // Storage can be unavailable.
        }
    }

    function restoreLastPage() {
        const { pathname, search, hash } = window.location;
        if (pathname !== '/' || search || hash) return;
        try {
            const saved = localStorage.getItem(storageKey);
            const page = (saved && destination(saved)) || destination(lastAgentPath());
            if (page) window.history.replaceState(window.history.state, '', page);
        } catch {
            // Leave the normal root route in charge if storage or history is unavailable.
        }
    }

    return { rememberPage, restoreLastPage };
}

type LocationParts = Pick<Location, 'pathname' | 'search'>;
