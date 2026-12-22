import { useCallback, useEffect, useState } from 'react';
import { api, onHost, unwrap, type components } from '../client';
import { hostOf } from '../utils/hosts';

export type SavedMessage = components['schemas']['Bookmark'];
export type SideMessage = { side: 'question' | 'answer'; text: string; receipt: string };
const changed = 'projects:bookmarks-changed';

export async function saveBookmark(project: string, id: string, target: string, remove: boolean, side?: SideMessage) {
    const params = { path: { id, target }, query: { project } };
    const route = '/api/v1/projects/threads/{id}/bookmarks/{target}';
    if (remove) await unwrap(api.DELETE(route, { params }));
    else await unwrap(api.PUT(route, { params, body: side ?? {} }));
    window.dispatchEvent(new Event(changed));
}

// No persistent cache: never display another scope's excerpts during a switch.
export function useBookmarks(project?: string, thread?: string, host?: string, localOnly?: boolean) {
    const scope = JSON.stringify([project, thread, host, localOnly]);
    const [state, setState] = useState<{ scope: string; rows?: SavedMessage[]; error?: boolean; partial?: boolean }>({ scope });
    const [version, setVersion] = useState(0);
    const refresh = useCallback(() => setVersion(n => n + 1), []);
    useEffect(() => {
        if (project === '' || thread === '') return;
        const controller = new AbortController();
        const { signal } = controller;
        unwrap(api.GET('/api/v1/projects/bookmarks', {
            params: { query: { project, thread, ...(localOnly && !project && { local: true }) } }, ...onHost(host ?? hostOf(project)), signal, cache: 'no-store',
        })).then(result => {
            if (signal.aborted) return;
            const rows = [...result.bookmarks].sort((a, b) => Date.parse(b.created_at) - Date.parse(a.created_at));
            setState({ scope, rows, partial: 'partial' in result && result.partial === true });
        }).catch(() => { if (!signal.aborted) setState({ scope, error: true }); });
        return () => controller.abort();
    }, [project, thread, scope, version, host, localOnly]);
    useEffect(() => {
        window.addEventListener(changed, refresh);
        window.addEventListener('focus', refresh);
        return () => {
            window.removeEventListener(changed, refresh);
            window.removeEventListener('focus', refresh);
        };
    }, [refresh]);
    return { ...(state.scope === scope ? state : {}), refresh };
}
