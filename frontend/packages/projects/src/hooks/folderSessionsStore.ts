import { api, unwrap, type Thread } from '../client';
import { hostOf } from '../utils/hosts';
import { subscribeProjectList } from './projectListStore';
import type { ProjectEvent } from './useProjectEvents';

/**
 * The sessions of the working folders the sidebars show open, by folder: read
 * once when a folder is first opened, then kept current by the all-projects
 * stream's thread frames (each carries the whole thread), so a session that
 * changes does not make the folder's list be read again. A folder is read
 * again only when the stream reconnects (frames may have been missed). Shared:
 * two sidebars that show the same folder read it once. Ref-counted per
 * folder; the stream is joined through the project list while any folder is
 * watched.
 */
interface Entry {
    list: Thread[] | null;
    subscribers: number;
    listeners: Set<() => void>;
    latest: number;
    /** Frames that arrived while a read was on its way: its answer may predate them. */
    sinceRead: Thread[] | null;
}

const entries = new Map<string, Entry>();
let leaveStream: (() => void) | undefined;

export const getFolderSessions = (folderId: string): Thread[] | null => entries.get(folderId)?.list ?? null;

const notify = (e: Entry) => e.listeners.forEach((l) => l());

/** A list with the thread added or replaced. */
const upsert = (list: Thread[], th: Thread): Thread[] => {
    const i = list.findIndex((x) => x.id === th.id);
    return i < 0 ? [...list, th] : list.map((x, j) => (j === i ? th : x));
};

function read(folderId: string) {
    const e = entries.get(folderId);
    if (!e) return;
    const request = ++e.latest;
    e.sinceRead = [];
    unwrap(api.GET('/api/v1/projects/{id}/threads', {
        params: { path: { id: folderId } },
        // Restoring expanded rows and catching up after stream loss are passive.
        headers: hostOf(folderId) ? { 'X-Projects-Background': '1' } : undefined,
    }))
        .then((r) => {
            if (entries.get(folderId) !== e || request !== e.latest) return;
            let list = r.threads ?? [];
            for (const th of e.sinceRead ?? []) list = upsert(list, th);
            e.sinceRead = null;
            e.list = list;
            notify(e);
        })
        .catch(() => {
            // The folder row still works without its sessions; keep what it showed.
            if (request === e.latest) e.sinceRead = null;
        });
}

function onEvent(ev: ProjectEvent) {
    if (ev.type !== 'thread') return;
    const e = entries.get(ev.project_id);
    if (!e) return;
    const th = ev.data as Thread;
    if (!th?.id) return;
    e.sinceRead?.push(th);
    if (e.list) {
        e.list = upsert(e.list, th);
        notify(e);
    }
}

function onReopen() {
    for (const id of entries.keys()) read(id);
}

/** Watches a folder's sessions; returns the leave function. */
export function subscribeFolderSessions(folderId: string, onChange: () => void): () => void {
    let e = entries.get(folderId);
    if (!e) {
        e = { list: null, subscribers: 0, listeners: new Set(), latest: 0, sinceRead: null };
        entries.set(folderId, e);
    }
    const entry = e;
    entry.listeners.add(onChange);
    if (entry.subscribers++ === 0) {
        if (!leaveStream) leaveStream = subscribeProjectList(() => undefined, onEvent, onReopen);
        read(folderId);
    }
    return () => {
        entry.listeners.delete(onChange);
        if (--entry.subscribers > 0) return;
        entries.delete(folderId);
        if (entries.size === 0) {
            leaveStream?.();
            leaveStream = undefined;
        }
    };
}

/** For tests. */
export function resetFolderSessions() {
    entries.clear();
    leaveStream?.();
    leaveStream = undefined;
}
