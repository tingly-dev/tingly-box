// The page's one all-projects event stream (GET /api/v1/projects/events):
// thread status changes with their project's counts, project changes, IM
// binding and schedule changes. The rail's waiting dot reads it on every
// page, and the Projects pages join it through ProjectsHost.allEvents rather
// than opening a second connection. Ref-counted: the first subscriber opens
// it, the last one closes it; it reconnects when it drops and tells every
// subscriber, so each can re-read what it may have missed. Kept page-free:
// the nav loads it eagerly.
import { projectsFetch } from './projectsApi';
import { noteProjectsNews } from './projectsList';

/** One frame of the stream (the Projects package's ProjectEvent). */
export interface ProjectsStreamEvent {
    type: string;
    project_id: string;
    data: unknown;
    /** On a thread event: the project's thread counts after the change. */
    threads?: { waiting?: number; failed?: number };
}

export const PROJECTS_EVENTS_URL = '/api/v1/projects/events';
export const RETRY_MS = 2000;
// A stream that keeps being refused (signed out, Projects off on the server)
// is retried less and less often, up to this; every page keeps it open.
export const MAX_RETRY_MS = 60_000;

interface Subscriber {
    onEvent: (ev: ProjectsStreamEvent) => void;
    onReopen?: () => void;
}

const subscribers = new Set<Subscriber>();
let close: (() => void) | undefined;

/** Hands each `data:` payload of a server-sent event stream to onData; resolves when it ends. */
export async function readEventStream(res: Response, onData: (data: string) => void): Promise<void> {
    if (!res.ok || !res.body) throw new Error(`${res.status} ${res.statusText}`);
    const reader = res.body.getReader();
    const decoder = new TextDecoder();
    let buf = '';
    for (;;) {
        const { done, value } = await reader.read();
        if (done) return;
        buf += decoder.decode(value, { stream: true });
        let idx: number;
        while ((idx = buf.indexOf('\n\n')) >= 0) {
            const frame = buf.slice(0, idx);
            buf = buf.slice(idx + 2);
            for (const line of frame.split('\n')) {
                if (line.startsWith('data: ')) onData(line.slice(6));
            }
        }
    }
}

function open(): () => void {
    const abort = new AbortController();
    const { signal } = abort;
    void (async () => {
        let first = true;
        let retry = RETRY_MS;
        while (!signal.aborted) {
            try {
                const res = await projectsFetch(PROJECTS_EVENTS_URL, { headers: { Accept: 'text/event-stream' }, signal });
                if (res.ok) {
                    retry = RETRY_MS;
                    // Anything may have changed while it was down: a list read from before is not reused.
                    if (!first) {
                        noteProjectsNews();
                        subscribers.forEach((s) => s.onReopen?.());
                    }
                }
                first = false;
                await readEventStream(res, (data) => {
                    let ev: ProjectsStreamEvent;
                    try {
                        ev = JSON.parse(data) as ProjectsStreamEvent;
                    } catch {
                        return; // a malformed frame
                    }
                    noteProjectsNews();
                    subscribers.forEach((s) => s.onEvent(ev));
                });
            } catch {
                // offline or refused: retry below
            }
            if (signal.aborted) return;
            await new Promise((r) => setTimeout(r, retry));
            retry = Math.min(retry * 2, MAX_RETRY_MS);
        }
    })();
    return () => abort.abort();
}

/**
 * Joins the stream: onEvent gets every frame, onReopen runs after each
 * reconnect (not the first open). Returns the leave function.
 */
export function subscribeProjectsEvents(onEvent: (ev: ProjectsStreamEvent) => void, onReopen?: () => void): () => void {
    const sub: Subscriber = { onEvent, onReopen };
    subscribers.add(sub);
    if (!close) close = open();
    return () => {
        subscribers.delete(sub);
        if (subscribers.size === 0) {
            close?.();
            close = undefined;
        }
    };
}
