// The page's one all-projects event stream (GET /api/v1/projects/events):
// thread status changes with their project's counts, project changes, IM
// binding and schedule changes. The rail's waiting dot reads it on every
// page, and the Projects pages join it through ProjectsHost.allEvents rather
// than opening a second connection. Ref-counted: the first subscriber opens
// it, the last one closes it; it reconnects when it drops and tells every
// subscriber, so each can re-read what it may have missed. Kept page-free:
// the nav loads it eagerly.
import { listenEvents } from '@projects/client/eventStream';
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
export { RETRY_MS } from '@projects/client/eventStream';
// A stream that keeps being refused (signed out, Projects off on the server)
// is retried less and less often, up to this; every page keeps it open.
export const MAX_RETRY_MS = 60_000;

interface Subscriber {
    onEvent: (ev: ProjectsStreamEvent) => void;
    onReopen?: () => void;
}

const subscribers = new Set<Subscriber>();
let close: (() => void) | undefined;

function open(): () => void {
    return listenEvents<ProjectsStreamEvent>(projectsFetch, PROJECTS_EVENTS_URL, event => {
        noteProjectsNews();
        subscribers.forEach(s => s.onEvent(event));
    }, () => {
        noteProjectsNews();
        subscribers.forEach(s => s.onReopen?.());
    }, MAX_RETRY_MS);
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
