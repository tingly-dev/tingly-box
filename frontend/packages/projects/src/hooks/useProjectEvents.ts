import { useEffect, useEffectEvent } from 'react';
import type { ProjectsApi, ThreadCounts } from '../client';
import { localApi, useApi } from '../client/scope';

export interface ProjectEvent {
    /**
     * `channel_bindings` (an IM binding changed anywhere; no project) and
     * `schedules` (a schedule of the project changed or ran) carry no data:
     * the page reads its list again. `next_prompt` carries a thread's
     * suggested next prompt ({ thread_id, text }; empty text takes it back).
     */
    type: 'message_delta' | 'thread' | 'thread_event' | 'project' | 'coordinator' | 'channel_bindings' | 'schedules' | 'next_prompt';
    project_id: string;
    data: unknown;
    /** On a thread event: the project's thread counts after the change. */
    threads?: ThreadCounts;
}

const RETRY_MS = 2000;

/**
 * Reads a server-sent event stream and hands each `data:` payload to
 * onData. Resolves when the stream ends; rejects when it cannot be opened.
 */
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
export function openEventStream(url: string, onEvent: (ev: ProjectEvent) => void, onOpen?: () => void, client: Pick<ProjectsApi, 'apiFetch'> = localApi): () => void {
    const abort = new AbortController();
    const { signal } = abort;
    void (async () => {
        let first = true;
        while (!signal.aborted) {
            try {
                const res = await client.apiFetch(url, {
                    headers: { Accept: 'text/event-stream' },
                    signal,
                });
                if (res.ok && !first) onOpen?.();
                first = false;
                await readEventStream(res, (data) => {
                    try {
                        onEvent(JSON.parse(data) as ProjectEvent);
                    } catch {
                        // ignore malformed frames
                    }
                });
            } catch {
                // offline or refused: retry below
            }
            if (signal.aborted) return;
            await new Promise((r) => setTimeout(r, RETRY_MS));
        }
    })();
    return () => abort.abort();
}

function useEventStream(url: string, onEvent: (ev: ProjectEvent) => void, onOpen?: () => void) {
    const handleEvent = useEffectEvent(onEvent);
    const handleOpen = useEffectEvent(() => onOpen?.());
    const client = useApi();

    useEffect(() => {
        if (!url) return;
        return openEventStream(url, (ev) => handleEvent(ev), () => handleOpen(), client);
    }, [client, url]);
}
