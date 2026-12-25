// The page's one all-projects event stream (GET /api/v1/projects/events):
// thread status changes with their project's counts, project changes, IM
// binding and schedule changes. The rail's waiting dot reads it on every
// page, and the Projects pages join it through ProjectsHost.allEvents rather
// than opening a second connection. Ref-counted: the first subscriber opens
// it, the last one closes it; it reconnects when it drops and tells every
// subscriber, so each can re-read what it may have missed. Kept page-free:
// the nav loads it eagerly.
import { listenEvents } from '@projects/client/sharedEvents';
import { getApiBaseUrl } from '@/utils/protocol';
import { getControlApiHeaders } from './openapi';
import { forgetInflight } from './coalescedFetch';
import { noteProjectsNews } from './projectsList';

/** One frame of the stream (the Projects package's ProjectEvent). */
export interface ProjectsStreamEvent {
    type: string;
    project_id: string;
    data: unknown;
    /** On a thread event: the project's thread counts after the change. */
    threads?: { waiting?: number; failed?: number };
}

export async function projectEventOptions() {
    const [base, headers] = await Promise.all([getApiBaseUrl(), getControlApiHeaders()]);
    return { base, authorization: headers.Authorization, invalidate: forgetInflight };
}

interface Subscriber {
    onEvent: (ev: ProjectsStreamEvent) => void;
    onReopen?: () => void;
}

const subscribers = new Set<Subscriber>();
let close: (() => void) | undefined;

function open(): () => void {
    return listenEvents<ProjectsStreamEvent>('', event => {
        noteProjectsNews();
        subscribers.forEach(s => s.onEvent(event));
    }, () => {
        noteProjectsNews();
        subscribers.forEach(s => s.onReopen?.());
    }, projectEventOptions);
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
