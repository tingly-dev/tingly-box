import { useEffect, useState } from 'react';
import { api, unwrap, type Thread } from '../client';
import { useNotify } from './useNotify';
import { readLocal, removeLocal } from '../utils/storage';

/** A pin the page is showing before the server's row carries it, by thread id. */
type Overrides = Record<string, string | null>;

/** The scopes whose old browser pins were already sent, so a remount does not send them twice. */
const migrated = new Set<string>();

const save = (id: string, at: string | null) => unwrap(at
    ? api.POST('/api/v1/projects/threads/{id}/pin', { params: { path: { id } } })
    : api.POST('/api/v1/projects/threads/{id}/unpin', { params: { path: { id } } }));

/**
 * A page's thread pins, stored on the backend as each thread's `pinned_at`
 * (newest pin first), so they follow the user across browsers.
 *
 * A toggle moves the row at once and saves behind it; a failed save puts it
 * back and says why. The override falls away when the row itself carries the
 * value, which is when the save's event (or a reload) reached this page.
 *
 * A browser's pins from before they were the server's (`overview.pinned.<scope>`)
 * are sent once when the page first has its threads, then the old key goes:
 * pins are only added, so a second browser can only add its own. Only a page
 * with the scope's whole list migrates (`migrate`); a single thread's panel
 * would otherwise drop the old pins it does not show and clear the key.
 */
export function useThreadPins(scope: string, threads: Thread[], { migrate = true } = {}): [(th: Thread) => string | null, (id: string) => void] {
    const notify = useNotify();
    const [overrides, setOverrides] = useState<Overrides>({});

    useEffect(() => {
        setOverrides((cur) => {
            const next: Overrides = {};
            let changed = false;
            for (const [id, at] of Object.entries(cur)) {
                const th = threads.find((t) => t.id === id);
                if (th && (th.pinned_at ?? null) === at) changed = true;
                else next[id] = at;
            }
            return changed ? next : cur;
        });
    }, [threads]);

    useEffect(() => {
        // Wait for the page's threads: the old pins name threads that must exist here.
        if (!migrate || threads.length === 0 || migrated.has(scope)) return;
        migrated.add(scope);
        const key = `overview.pinned.${scope}`;
        const raw = readLocal(key);
        if (raw == null) return;
        let ids: string[] = [];
        try {
            const v: unknown = JSON.parse(raw);
            if (Array.isArray(v)) ids = v.filter((x): x is string => typeof x === 'string');
        } catch {
            ids = [];
        }
        // The old list ran newest first; send the oldest pin first, so the
        // server's times (its own now) keep the same order.
        const known = threads.filter((th) => ids.includes(th.id) && th.pinned_at == null)
            .sort((a, b) => ids.indexOf(b.id) - ids.indexOf(a.id));
        const stamps = known.map(() => new Date().toISOString());
        void Promise.allSettled(known.map((th, i) => save(th.id, stamps[i])))
            .then((results) => {
                const sent: Overrides = {};
                results.forEach((r, i) => { if (r.status === 'fulfilled') sent[known[i].id] = stamps[i]; });
                if (Object.keys(sent).length > 0) setOverrides((cur) => ({ ...cur, ...sent }));
                removeLocal(key);
            });
    }, [scope, threads, migrate]);

    const pinnedAt = (th: Thread) => (th.id in overrides ? overrides[th.id] : th.pinned_at ?? null);

    const toggle = (id: string) => {
        const th = threads.find((t) => t.id === id);
        if (!th) return;
        const before = th.id in overrides ? overrides[th.id] : th.pinned_at ?? null;
        const at = before ? null : new Date().toISOString();
        setOverrides((cur) => ({ ...cur, [id]: at }));
        save(id, at).catch((e: Error) => {
            setOverrides((cur) => ({ ...cur, [id]: before }));
            notify(e.message, 'error');
        });
    };

    return [pinnedAt, toggle];
}
