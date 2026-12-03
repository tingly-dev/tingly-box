import { useEffect, useState } from 'react';
import { api, unwrap, type CustomCommandInfo } from '../client';

// Config-defined composer commands are the same for every thread, so one read
// serves the page. A failed read is not cached; the next mount tries again.
let cache: CustomCommandInfo[] | null = null;
let inflight: Promise<CustomCommandInfo[]> | null = null;

function load(threadId: string): Promise<CustomCommandInfo[]> {
    return unwrap(api.GET('/api/v1/threads/{id}/commands', { params: { path: { id: threadId } } }))
        .then((r) => {
            const commands = r.commands ?? [];
            cache = commands;
            return commands;
        })
        .catch(() => []);
}

/** The config-defined composer commands a thread's composer offers. */
export function useCustomCommands(threadId?: string): CustomCommandInfo[] {
    const [commands, setCommands] = useState<CustomCommandInfo[]>(() => cache ?? []);
    useEffect(() => {
        if (!threadId || cache) return;
        let alive = true;
        if (!inflight) inflight = load(threadId).finally(() => { inflight = null; });
        void inflight.then((c) => { if (alive) setCommands(c); });
        return () => { alive = false; };
    }, [threadId]);
    return commands;
}
