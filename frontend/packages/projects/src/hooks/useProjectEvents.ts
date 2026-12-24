import { useEffect, useEffectEvent } from 'react';
import { listenEvents } from '../client/eventStream';
import { apiFetch, type ThreadCounts } from '../client';

export interface ProjectEvent {
    /**
     * `channel_bindings` (an IM binding changed anywhere; no project) and
     * `schedules` (a schedule of the project changed or ran) carry no data:
     * the page reads its list again. `next_prompt` carries a thread's
     * suggested next prompt ({ thread_id, text }; empty text takes it back).
     */
    type: 'thread_models_reset' | 'message_delta' | 'thread' | 'thread_event' | 'project' | 'coordinator' | 'channel_bindings' | 'schedules' | 'next_prompt';
    project_id: string;
    data: unknown;
    /** On a thread event: the project's thread counts after the change. */
    threads?: ThreadCounts;
}

/**
 * Subscribes to a project's live event stream, reconnecting when it drops.
 * onOpen runs on every reconnect so the page can re-fetch anything it missed
 * while offline. The stream is read with fetch rather than EventSource so it
 * goes through the host's authentication like every other request.
 */
export function useProjectEvents(projectId: string, onEvent: (ev: ProjectEvent) => void, onOpen?: () => void) {
    // Transcript entries come clipped, as the pages read them (useTranscript).
    useEventStream(projectId ? `/api/v1/projects/${projectId}/events?clip=true` : '', onEvent, onOpen);
}

/**
 * Opens a live event stream outside React, reconnecting when it drops, and
 * returns the function that closes it. onOpen runs on every reconnect.
 */
export function openEventStream(url: string, onEvent: (ev: ProjectEvent) => void, onOpen?: () => void): () => void {
    return listenEvents(apiFetch, url, onEvent, onOpen);
}

function useEventStream(url: string, onEvent: (ev: ProjectEvent) => void, onOpen?: () => void) {
    const handleEvent = useEffectEvent(onEvent);
    const handleOpen = useEffectEvent(() => onOpen?.());

    useEffect(() => {
        if (!url) return;
        return openEventStream(url, (ev) => handleEvent(ev), () => handleOpen());
    }, [url]);
}
