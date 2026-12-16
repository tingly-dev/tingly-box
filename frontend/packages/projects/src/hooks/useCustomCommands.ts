import { useCallback, useEffect, useState } from 'react';
import { unwrap, type CustomCommand, type CustomCommandInfo, type ProjectsApi } from '../client';
import { useApi } from '../client/scope';

// A thread's composer skills are the project's .agents/skills (Agent Skills),
// with Claude Code's .claude/skills and .claude/commands and config.json
// commands as read-compatible fallbacks. The cache is keyed by thread id: a
// thread's skills are read once, and moving to another project never serves
// (or saves) the previous project's set. A failed read is not cached, so the
// next mount tries again and `ready` stays false until a read succeeds.

interface CommandsState {
    commands: CustomCommandInfo[];
    editable: boolean;
}

const empty: CommandsState = { commands: [], editable: true };

const cache = new Map<string, CommandsState>();
const inflight = new Map<string, Promise<CommandsState>>();
interface Listener { threadId: string; setState: (state: CommandsState) => void }
const listeners = new Set<Listener>();

function publish(threadId: string, state: CommandsState) {
    cache.set(threadId, state);
    for (const listener of listeners) {
        if (listener.threadId === threadId) listener.setState(state);
    }
}

// Keys carry the backend: a remote host's thread is not this box's.
function load({ api }: ProjectsApi, threadId: string, key: string): Promise<CommandsState> {
    return unwrap(api.GET('/api/v1/projects/threads/{id}/commands', { params: { path: { id: threadId } } }))
        .then((r) => {
            const state = { commands: r.commands ?? [], editable: r.editable };
            publish(key, state);
            return state;
        });
}

export interface CustomCommandsManager extends CommandsState {
    /** True once this thread's skills have been read; false before and after a failed read. */
    ready: boolean;
    /** Replaces the project's own skills; every composer of the thread refreshes. */
    save: (commands: CustomCommand[]) => Promise<void>;
}

/** The composer skills of a thread's project, and how to edit them. */
export function useCustomCommands(threadId?: string): CustomCommandsManager {
    const client = useApi();
    const key = threadId ? `${client.key}:${threadId}` : undefined;
    const [state, setState] = useState<CommandsState>(() => (key && cache.get(key)) || empty);
    const [ready, setReady] = useState<boolean>(() => !key || cache.has(key));

    useEffect(() => {
        if (!threadId || !key) return;
        const listener: Listener = { threadId: key, setState };
        listeners.add(listener);

        const cached = cache.get(key);
        if (cached) {
            setState(cached);
            setReady(true);
            return () => { listeners.delete(listener); };
        }

        setState(empty);
        setReady(false);
        let alive = true;
        let request = inflight.get(key);
        if (!request) {
            request = load(client, threadId, key).finally(() => inflight.delete(key));
            inflight.set(key, request);
        }
        void request.then(
            (s) => { if (alive) { setState(s); setReady(true); } },
            () => { /* not cached: a remount retries; editing stays unavailable */ },
        );
        return () => { alive = false; listeners.delete(listener); };
    }, [client, threadId, key]);

    const save = useCallback(async (commands: CustomCommand[]) => {
        if (!threadId) return;
        const r = await unwrap(client.api.PUT('/api/v1/projects/threads/{id}/commands', {
            params: { path: { id: threadId } },
            body: { commands },
        }));
        publish(`${client.key}:${threadId}`, { commands: r.commands ?? [], editable: r.editable });
    }, [client, threadId]);

    return { ...state, ready, save };
}
