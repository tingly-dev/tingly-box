import { api, unwrap, type Thread } from '../client';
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
    unwrap(api.GET('/api/v1/projects/{id}/threads', { params: { path: { id: folderId } } }))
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

/**
 * The background tasks of running sessions, read from the thread
 * (`GET /threads/{id}`, the stream does not carry them). A row asks again
 * whenever its session changes; the reads are shared between rows of the same
 * session and spaced at least TASKS_MIN_MS apart, with one trailing read so
 * the last change is still seen.
 */
export const TASKS_MIN_MS = 5_000;

type Task = { task_id: string; description: string };

interface TaskEntry {
    tasks: Task[];
    listeners: Set<() => void>;
    /** When the last read started. */
    at: number;
    inflight: boolean;
    /** Asked again while a read was out or too soon: read once more after. */
    again: boolean;
    /** The session's updated_at last asked for. */
    version?: string;
    timer?: ReturnType<typeof setTimeout>;
}

const taskEntries = new Map<string, TaskEntry>();
const NO_TASKS: Task[] = [];

export const getThreadTasks = (threadId: string): Task[] => taskEntries.get(threadId)?.tasks ?? NO_TASKS;

const taskEntry = (threadId: string): TaskEntry => {
    let e = taskEntries.get(threadId);
    if (!e) {
        e = { tasks: NO_TASKS, listeners: new Set(), at: 0, inflight: false, again: false };
        taskEntries.set(threadId, e);
    }
    return e;
};

function readTasks(threadId: string, e: TaskEntry) {
    e.inflight = true;
    e.again = false;
    e.at = Date.now();
    unwrap(api.GET('/api/v1/projects/threads/{id}', { params: { path: { id: threadId } } }))
        .then((d) => {
            if (taskEntries.get(threadId) !== e) return;
            e.tasks = d.background_tasks ?? NO_TASKS;
            e.listeners.forEach((l) => l());
        })
        .catch(() => {
            // Without the tasks the session row is still right.
        })
        .finally(() => {
            e.inflight = false;
            if (e.again && taskEntries.get(threadId) === e) schedule(threadId, e);
        });
}

function schedule(threadId: string, e: TaskEntry) {
    if (e.inflight || e.timer !== undefined) {
        e.again = true;
        return;
    }
    const wait = e.at + TASKS_MIN_MS - Date.now();
    if (wait <= 0) {
        readTasks(threadId, e);
        return;
    }
    e.timer = setTimeout(() => {
        e.timer = undefined;
        if (taskEntries.get(threadId) === e) readTasks(threadId, e);
    }, wait);
}

/**
 * Asks for a session's tasks as of `version` (its updated_at): read now, or
 * as soon as the spacing allows; a version already asked for is not read
 * again, so every row of the same session asking costs one read.
 */
export function askTasks(threadId: string, version: string) {
    const e = taskEntry(threadId);
    if (e.version === version) return;
    e.version = version;
    schedule(threadId, e);
}

/** Watches a session's tasks; returns the leave function. Reads come from askTasks. */
export function subscribeThreadTasks(threadId: string, onChange: () => void): () => void {
    const entry = taskEntry(threadId);
    entry.listeners.add(onChange);
    return () => {
        entry.listeners.delete(onChange);
        if (entry.listeners.size > 0) return;
        clearTimeout(entry.timer);
        if (taskEntries.get(threadId) === entry) taskEntries.delete(threadId);
    };
}

/** For tests. */
export function resetThreadTasks() {
    taskEntries.forEach((e) => clearTimeout(e.timer));
    taskEntries.clear();
}
