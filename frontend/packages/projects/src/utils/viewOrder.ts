// A view's own order: the default is creation order (the `seq` numbering), and
// a user may drag rows into a custom order that lives only in this browser.
// The custom order is an overlay over the rows the server returns; it never
// touches the backend, the thread numbers or anything IM sees. See
// .design/list-order-and-numbering.md.
import { readLocal, writeLocal, removeLocal } from './storage';

/** Created (default), recent activity, or the user's own order. */
export type OrderMode = 'created' | 'recent' | 'custom';

/** The few fields ordering needs; a Thread has all of them. */
export interface Orderable {
    id: string;
    seq?: number;
    created_at?: string;
    updated_at?: string;
}

const orderKey = (scope: string) => `overview.order.v1.${scope}`;
const modeKey = (scope: string) => `overview.orderMode.v1.${scope}`;

/** The saved custom order of a view, or [] when the user has not dragged. */
export function readSavedOrder(scope: string): string[] {
    try {
        const v: unknown = JSON.parse(readLocal(orderKey(scope)) ?? '[]');
        return Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string') : [];
    } catch {
        return [];
    }
}

export function writeSavedOrder(scope: string, ids: string[]) {
    writeLocal(orderKey(scope), JSON.stringify(ids));
}

export function clearSavedOrder(scope: string) {
    removeLocal(orderKey(scope));
}

export function readOrderMode(scope: string): OrderMode {
    const v = readLocal(modeKey(scope));
    return v === 'recent' || v === 'custom' ? v : 'created';
}

export function writeOrderMode(scope: string, mode: OrderMode) {
    writeLocal(modeKey(scope), mode);
}

const bySeq = (a: Orderable, b: Orderable) =>
    (a.seq ?? 0) - (b.seq ?? 0)
    || (a.created_at ?? '').localeCompare(b.created_at ?? '')
    || a.id.localeCompare(b.id);

/** Creation order: the default, and the base a custom order is laid over. */
export function byCreation<T extends Orderable>(items: T[]): T[] {
    return [...items].sort(bySeq);
}

/** Most recently updated first; a row's activity moves it here, by request. */
export function byRecent<T extends Orderable>(items: T[]): T[] {
    return [...items].sort((a, b) =>
        (b.updated_at ?? '').localeCompare(a.updated_at ?? '') || a.id.localeCompare(b.id));
}

/**
 * Lay a saved custom order over creation order. Rows in the saved order keep
 * it (a stale id whose row is gone is dropped). A new row — one not in the
 * saved order yet, which for threads is the newest `seq` — is inserted after
 * the last saved row that comes before it in creation order, so it lands at
 * its creation-order position instead of being appended arbitrarily.
 */
export function applySavedOrder<T extends Orderable>(created: T[], savedIds: string[]): T[] {
    if (savedIds.length === 0) return created;
    const byId = new Map(created.map((it) => [it.id, it]));
    const rank = new Map(created.map((it, i) => [it.id, i]));
    const seen = new Set<string>();
    const out: T[] = [];
    for (const id of savedIds) {
        const it = byId.get(id);
        if (it && !seen.has(id)) {
            out.push(it);
            seen.add(id);
        }
    }
    for (const it of created) {
        if (seen.has(it.id)) continue;
        const r = rank.get(it.id) ?? 0;
        let at = 0;
        for (let i = 0; i < out.length; i++) {
            if ((rank.get(out[i].id) ?? 0) < r) at = i + 1;
        }
        out.splice(at, 0, it);
    }
    return out;
}

/** The rows in the order a view asks for. */
export function orderFor<T extends Orderable>(items: T[], mode: OrderMode, savedIds: string[]): T[] {
    if (mode === 'custom') return applySavedOrder(byCreation(items), savedIds);
    if (mode === 'recent') return byRecent(items);
    return byCreation(items);
}

/** Move `fromId` next to `toId`: below it when moving down, above it when moving up. */
export function moveInOrder(ids: string[], fromId: string, toId: string): string[] {
    const from = ids.indexOf(fromId);
    const to = ids.indexOf(toId);
    if (from < 0 || to < 0 || from === to) return ids;
    const next = ids.slice();
    next.splice(from, 1);
    const at = next.indexOf(toId);
    next.splice(from < to ? at + 1 : at, 0, fromId);
    return next;
}
