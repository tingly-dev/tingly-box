import { useEffect, useEffectEvent } from 'react';
import { listenEvents } from '../client/sharedEvents';
import { useProjectsHost } from '../host/ProjectsHost';
import type { ThreadCounts } from '../client';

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

/** Re-read the project on reconnect to catch up on missed events. */
export function useProjectEvents(projectId: string, onEvent: (ev: ProjectEvent) => void, onOpen?: () => void) {
    const { eventOptions } = useProjectsHost();
    const handleEvent = useEffectEvent(onEvent);
    const handleOpen = useEffectEvent(() => onOpen?.());
    useEffect(() => {
        if (!projectId) return;
        return listenEvents<ProjectEvent>(projectId, ev => handleEvent(ev), () => handleOpen(), eventOptions);
    }, [projectId, eventOptions]);
}
