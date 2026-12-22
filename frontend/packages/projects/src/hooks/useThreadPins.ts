import { useEffect, useState } from 'react';
import { api, unwrap, type Thread } from '../client';
import { useNotify } from './useNotify';
import { readLocal, removeLocal } from '../utils/storage';

/**
 * A pin the page is showing before the server's row carries it: the row's
 * `pinned_at` when the pin was made, and the one to show instead.
 */
type Override = { baseline: string | null; at: string | null };
type Overrides = Record<string, Override>;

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
 * back and says why. The override falls away when the row moves away from what
 * it held when the pin was made — the save's event, or a pin changed in another
 * browser — so the row's own value wins from then on.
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
            let changed = false;
            const next: Overrides = {};
            for (const [id, o] of Object.entries(cur)) {
                const th = threads.find((t) => t.id === id);
                if (th && (th.pinned_at ?? null) !== o.baseline) changed = true;
                else next[id] = o;
            }
            return changed ? next : cur;
        });
    }, [threads]);

    useEffect(() => {
        // Wait for the page's threads: the old pins name threads that must exist here.
        if (!migrate || threads.length === 0 || migrated.has(scope)) return;
        const key = `overview.pinned.${scope}`;
        const raw = readLocal(key);
        if (raw == null) {
            migrated.add(scope);
            return;
        }
        let ids: string[] = [];
        try {
            const v: unknown = JSON.parse(raw);
            if (Array.isArray(v)) ids = v.filter((x): x is string => typeof x === 'string');
        } catch {
            ids = [];
        }
        if (ids.length === 0) {
            migrated.add(scope);
            removeLocal(key);
            return;
        }
        const known = threads.filter((th) => ids.includes(th.id) && th.pinned_at == null)
            .sort((a, b) => ids.indexOf(b.id) - ids.indexOf(a.id));
        // None of the old ids is in this list: it is another scope's for a render
        // while the parent switches. Wait for this scope's own list to migrate it.
        if (known.length === 0) return;
        migrated.add(scope);
        // The old list ran newest first: send the oldest pin first, one at a time,
        // so the server's own times keep that order.
        void (async () => {
            const sent: Overrides = {};
            let failed = false;
            for (const th of known) {
                const at = new Date().toISOString();
                try {
                    await save(th.id, at);
                    sent[th.id] = { baseline: th.pinned_at ?? null, at };
                } catch {
                    failed = true;
                }
            }
            if (Object.keys(sent).length > 0) setOverrides((cur) => ({ ...cur, ...sent }));
            // The old key goes only when every pin in it is on the server; a
            // failure or an id this list does not have keeps it for next time.
            if (!failed && known.length === ids.length) removeLocal(key);
        })();
    }, [scope, threads, migrate]);

    const pinnedAt = (th: Thread) => (th.id in overrides ? overrides[th.id].at : th.pinned_at ?? null);

    const toggle = (id: string) => {
        const th = threads.find((t) => t.id === id);
        if (!th) return;
        const baseline = th.pinned_at ?? null;
        const shown = th.id in overrides ? overrides[th.id].at : baseline;
        const at = shown ? null : new Date().toISOString();
        const prev = overrides[id];
        setOverrides((cur) => ({ ...cur, [id]: { baseline, at } }));
        save(id, at).catch((e: Error) => {
            setOverrides((cur) => {
                const next = { ...cur };
                if (prev) next[id] = prev;
                else delete next[id];
                return next;
            });
            notify(e.message, 'error');
        });
    };

    return [pinnedAt, toggle];
}
