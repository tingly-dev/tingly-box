import { isValidElement } from 'react';
import { matchRoutes, Navigate, type RouteObject } from 'react-router-dom';
import { localStore } from '@/utils/browserStorage';
import { lastAgentPath, rememberAgentPath } from '@/features/scenario/lastAgent';

const storageKey = 'layout.lastPage';

export function createNavigationMemory(routes: RouteObject[]) {
    // Validate stored URLs against the same routes used to render the app.
    // Only pages inside the signed-in layout participate.
    function destination(value: string) {
        if (!value.startsWith('/') || value.startsWith('//') || value.includes('\\')) return;
        let url: URL;
        try {
            url = new URL(value, window.location.href);
        } catch {
            return;
        }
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

    function save({ pathname, search }: Pick<Location, 'pathname' | 'search'>) {
        const page = destination(pathname + search);
        if (!page) return;
        // No separate copy of the Agent URL: Gateway owns its visibility fallback.
        localStore.set(storageKey, rememberAgentPath(pathname) ? null : page);
    }

    function restore() {
        const { pathname, search, hash } = window.location;
        if (pathname !== '/' || search || hash) return;
        const saved = localStore.get(storageKey);
        if (saved === undefined) return;
        const page = (saved && destination(saved)) || destination(lastAgentPath());
        if (!page) return;
        try {
            window.history.replaceState(window.history.state, '', page);
        } catch {
            // Let the root route handle browsers that restrict history changes.
        }
    }

    return { save, restore };
}
