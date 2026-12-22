import { useCallback, useMemo, useSyncExternalStore } from 'react';
import { readLocal, watchLocal, writeLocal } from '../utils/storage';

// Pinned threads are a per-browser convenience, like the board's view choice:
// the key is scoped to the project, and a bad or missing value means none.
const pinKey = (projectId: string) => `overview.pinned.${projectId}`;

// The board and an open thread's header show the same pin side by side, so
// every reader hears a write. `unsaved` holds what storage would not take.
const listeners = new Set<() => void>();
const unsaved = new Map<string, string>();

const readRaw = (key: string) => unsaved.get(key) ?? readLocal(key) ?? '[]';

function parsePins(raw: string): string[] {
    try {
        const v: unknown = JSON.parse(raw);
        return Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string') : [];
    } catch {
        return [];
    }
}

function togglePin(key: string, id: string) {
    const ids = parsePins(readRaw(key));
    const next = JSON.stringify(ids.includes(id) ? ids.filter((x) => x !== id) : [id, ...ids]);
    writeLocal(key, next);
    if (readLocal(key) === next) unsaved.delete(key);
    else unsaved.set(key, next);
    listeners.forEach((notify) => notify());
}

/** The project's thread ids pinned to the top of the Overview board, remembered per browser; newest pin first. */
export function usePinnedThreads(projectId: string): [string[], (id: string) => void] {
    const key = pinKey(projectId);
    const subscribe = useCallback((notify: () => void) => {
        listeners.add(notify);
        const unwatch = watchLocal(key, notify);
        return () => { listeners.delete(notify); unwatch(); };
    }, [key]);
    const raw = useSyncExternalStore(subscribe, () => readRaw(key));
    const ids = useMemo(() => parsePins(raw), [raw]);
    return [ids, (id) => togglePin(key, id)];
}
