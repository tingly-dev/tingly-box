import { unwrap, type Project, type ProjectsApi, type ProjectSummary } from '../client';
import { localApi } from '../client/scope';
import { PROJECTS_CHANGED } from '../host/ProjectsHost';
import { openEventStream, type ProjectEvent } from './useProjectEvents';

// The stream keeps the list fresh; the poll only catches what it may have dropped.
export const POLL_MS = 5 * 60_000;
/**
 * A remote backend's list is polled, not streamed: its events would hold one
 * more of the browser's six connections to this box (shared with every
 * request the open page makes), which measured a third slower page loads per
 * stream (.design/remote-hosts.md D13). The open page's own project stream
 * stays live.
 */
export const REMOTE_POLL_MS = 20_000;

/** Whether a backend's list comes with a live stream (this box's) or by polling (a remote host's). */
export const listStreams = (client: ProjectsApi): boolean => client.key === localApi.key;
export const RELOAD_DEBOUNCE_MS = 300;

/**
 * The one project list of the page: a module-level store, so the sidebar, the
 * folder page and the IM project directory (which may sit under different
 * host providers) read the same answer from a single event stream, poll and
 * request. Ref-counted: the first subscriber starts the stream and poll, the
 * last one stops them. Events update the rows they name in place; the list is
 * fetched again only for a project it does not have, on a reconnect, when the
 * tab comes back, on a page's report and on the slow poll. One store per
 * backend: a remote host's list (.design/remote-hosts.md D13) is its own.
 */
type RowUpdate = (p: ProjectSummary) => ProjectSummary | null;

interface Store {
    client: ProjectsApi;
    list: ProjectSummary[] | null;
    subscribers: number;
    changeListeners: Set<() => void>;
    eventListeners: Set<(ev: ProjectEvent) => void>;
    openListeners: Set<() => void>;
    latest: number;
    /**
     * While a fetch is on its way, the row updates applied meanwhile, by
     * project: its answer may predate them, so they are applied on top of it.
     */
    sinceFetch: Map<string, RowUpdate> | null;
    timer?: number;
    stop?: () => void;
}

const stores = new Map<string, Store>();

function storeFor(client: ProjectsApi): Store {
    let store = stores.get(client.key);
    if (!store) {
        store = {
            client,
            list: null,
            subscribers: 0,
            changeListeners: new Set(),
            eventListeners: new Set(),
            openListeners: new Set(),
            latest: 0,
            sinceFetch: null,
        };
        stores.set(client.key, store);
    }
    return store;
}

export const getProjectList = (client: ProjectsApi = localApi): ProjectSummary[] | null => storeFor(client).list;

/** Fetch now. Only the latest answer lands. */
export function reloadProjectList(client: ProjectsApi = localApi): void {
    reload(storeFor(client));
}

function reload(store: Store): void {
    if (document.visibilityState === 'hidden') return;
    const request = ++store.latest;
    store.sinceFetch = new Map();
    unwrap(store.client.api.GET('/api/v1/projects'))
        .then((r) => {
            if (request !== store.latest) return;
            let list = r.projects;
            store.sinceFetch?.forEach((update, id) => {
                list = applyRow(list, id, update) ?? list;
            });
            store.sinceFetch = null;
            store.list = list;
            store.changeListeners.forEach((l) => l());
        })
        .catch(() => {
            // Unreachable: keep the last list.
            if (request === store.latest) store.sinceFetch = null;
        });
}

/**
 * Events, page reports and tab changes come in bursts (a turn writes many,
 * and a page reports each): one reload per debounce window, whoever asked.
 */
export function reloadProjectListSoon(client: ProjectsApi = localApi): void {
    reloadSoon(storeFor(client));
}

function reloadSoon(store: Store): void {
    window.clearTimeout(store.timer);
    store.timer = window.setTimeout(() => reload(store), RELOAD_DEBOUNCE_MS);
}

/** The list with one row updated (or removed); null when it does not have the row. */
function applyRow(list: ProjectSummary[], id: string, update: RowUpdate): ProjectSummary[] | null {
    const i = list.findIndex((p) => p.id === id);
    if (i < 0) return null;
    const row = update(list[i]);
    return row ? list.map((p, j) => (j === i ? row : p)) : list.filter((_, j) => j !== i);
}

/** Updates one row; false when the list does not have it. */
function patchRow(store: Store, id: string, update: RowUpdate): boolean {
    const next = store.list && applyRow(store.list, id, update);
    if (!next) return false;
    store.list = next;
    const prev = store.sinceFetch?.get(id);
    store.sinceFetch?.set(id, prev ? (p) => { const r = prev(p); return r && update(r); } : update);
    store.changeListeners.forEach((l) => l());
    return true;
}

/** Applies a thread or project event to its row; anything it cannot apply is fetched. */
function applyEvent(store: Store, ev: ProjectEvent) {
    if (ev.type === 'thread') {
        const counts = ev.threads;
        if (!counts || !patchRow(store, ev.project_id, (p) => ({ ...p, threads: counts }))) reloadSoon(store);
    } else if (ev.type === 'project') {
        const d = ev.data as Partial<Project>;
        // A memory change ({memory}) is not on the row.
        if (!d.id) return;
        if (!patchRow(store, d.id, (p) => (d.archived_at ? null : { ...p, ...d })) && !d.archived_at) reloadSoon(store);
    } else if (ev.type === 'thread_event' && (ev.data as { kind?: string } | null)?.kind === 'decision') {
        // A decision card was asked, answered or closed: the row's open decisions changed.
        reloadSoon(store);
    }
}

/**
 * Stars or unstars a project (the same `starred` field as the project page's
 * star). The row moves at once; a failed save puts it back and throws.
 */
export async function setProjectStarred(client: ProjectsApi, id: string, starred: boolean): Promise<void> {
    const store = storeFor(client);
    patchRow(store, id, (p) => ({ ...p, starred }));
    try {
        await unwrap(client.api.PATCH('/api/v1/projects/{id}', { params: { path: { id } }, body: { starred } }));
    } catch (e) {
        patchRow(store, id, (p) => ({ ...p, starred: !starred }));
        throw e;
    }
    window.dispatchEvent(new Event(PROJECTS_CHANGED));
}

type AllEvents =(onEvent: (ev: ProjectEvent) => void, onReopen: () => void) => () => void;

const ALL_EVENTS_URL = '/api/v1/projects/events';
let localEvents: AllEvents | undefined;

/**
 * Where this box's stream comes from: the host's shared one
 * (ProjectsHost.allEvents) or, without it, a connection of the list's own.
 * Takes effect on the next start; the provider sets it before any page
 * subscribes. A remote backend always opens its own.
 */
export function setAllEventsSource(source: AllEvents | undefined): void {
    localEvents = source;
}

function eventsFor(client: ProjectsApi): AllEvents {
    if (!listStreams(client)) return () => () => undefined;
    if (localEvents) return localEvents;
    return (on, reopen) => openEventStream(ALL_EVENTS_URL, on, reopen, client);
}

function start(store: Store): () => void {
    const onEvent = (ev: ProjectEvent) => {
        applyEvent(store, ev);
        store.eventListeners.forEach((l) => l(ev));
    };
    const onOpen = () => {
        reload(store);
        store.openListeners.forEach((l) => l());
    };
    const soon = () => reloadSoon(store);
    reload(store);
    const poll = window.setInterval(() => reload(store), listStreams(store.client) ? POLL_MS : REMOTE_POLL_MS);
    window.addEventListener(PROJECTS_CHANGED, soon);
    document.addEventListener('visibilitychange', soon);
    const close = eventsFor(store.client)(onEvent, onOpen);
    return () => {
        store.latest++;
        store.sinceFetch = null;
        window.clearInterval(poll);
        window.clearTimeout(store.timer);
        window.removeEventListener(PROJECTS_CHANGED, soon);
        document.removeEventListener('visibilitychange', soon);
        close();
    };
}

/** Joins the shared list; returns the leave function. */
export function subscribeProjectList(
    client: ProjectsApi,
    onChange: () => void,
    onProjectEvent?: (ev: ProjectEvent) => void,
    onReopen?: () => void,
): () => void {
    const store = storeFor(client);
    store.changeListeners.add(onChange);
    if (onProjectEvent) store.eventListeners.add(onProjectEvent);
    if (onReopen) store.openListeners.add(onReopen);
    if (store.subscribers++ === 0) store.stop = start(store);
    return () => {
        store.changeListeners.delete(onChange);
        if (onProjectEvent) store.eventListeners.delete(onProjectEvent);
        if (onReopen) store.openListeners.delete(onReopen);
        if (--store.subscribers === 0) {
            store.stop?.();
            store.stop = undefined;
        }
    };
}
