import { useCallback, useEffect, useState } from 'react';
import { api, unwrap, type CustomCommand, type CustomCommandInfo } from '../client';

// A thread's composer skills are the project's .agents/skills (Agent Skills),
// with Claude Code's .claude/skills and .claude/commands and config.json
// commands as read-compatible fallbacks, the same for every thread of the
// project, so one read serves the page. Saving updates every mounted composer
// at once. A failed read is not cached; the next mount tries again.

interface CommandsState {
    commands: CustomCommandInfo[];
    editable: boolean;
}

const empty: CommandsState = { commands: [], editable: true };

let cache: CommandsState | null = null;
let inflight: Promise<CommandsState> | null = null;
const listeners = new Set<(state: CommandsState) => void>();

function publish(state: CommandsState) {
    cache = state;
    for (const listener of listeners) listener(state);
}

function load(threadId: string): Promise<CommandsState> {
    return unwrap(api.GET('/api/v1/threads/{id}/commands', { params: { path: { id: threadId } } }))
        .then((r) => {
            const state = { commands: r.commands ?? [], editable: r.editable };
            publish(state);
            return state;
        })
        .catch(() => empty);
}

export interface CustomCommandsManager extends CommandsState {
    /** Replaces the project's own commands; the composer refreshes everywhere. */
    save: (commands: CustomCommand[]) => Promise<void>;
}

/** The composer commands of a thread's project, and how to edit them. */
export function useCustomCommands(threadId?: string): CustomCommandsManager {
    const [state, setState] = useState<CommandsState>(() => cache ?? empty);
    useEffect(() => {
        listeners.add(setState);
        if (threadId && !cache) {
            let alive = true;
            if (!inflight) inflight = load(threadId).finally(() => { inflight = null; });
            void inflight.then((s) => { if (alive) setState(s); });
            return () => { alive = false; listeners.delete(setState); };
        }
        return () => { listeners.delete(setState); };
    }, [threadId]);

    const save = useCallback(async (commands: CustomCommand[]) => {
        if (!threadId) return;
        const r = await unwrap(api.PUT('/api/v1/threads/{id}/commands', {
            params: { path: { id: threadId } },
            body: { commands },
        }));
        publish({ commands: r.commands ?? [], editable: r.editable });
    }, [threadId]);

    return { ...state, save };
}
