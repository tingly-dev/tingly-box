import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { isFolder, type ProjectSummary, type Thread } from '../../client';
import { RELOAD_DEBOUNCE_MS, subscribeProjectList } from '../../hooks/projectListStore';
import { localApi } from '../../client/scope';
import { useProjectList } from '../../hooks/useProjectList';
import type { ProjectEvent } from '../../hooks/useProjectEvents';
import { bindChannel, listChannelBindings, unbindChannel, type ChannelBinding } from '../../client/channelBindings';
import { useProjectsHost, type ImBot, type ImChat, type ProjectsHost } from '../../host/ProjectsHost';

/** Fired on window when a binding was added, moved or removed, so every view of them refreshes. */
export const IM_BINDINGS_CHANGED = 'tingly-projects:im-bindings-changed';

// The stream says when bindings change; this only catches what it may have dropped.
export const SAFETY_MS = 5 * 60_000;

/** The key a chat is known by across bindings and the host's chat list. */
export const chatKey = (platform: string, chatId: string) => `${platform}\u0000${chatId}`;

/**
 * Where opening a bound chat lands: the bound thread it talks to, or the
 * place itself for a new session.
 */
export function imDestination(b: ChannelBinding | undefined, place: ProjectSummary | undefined, paths: ProjectsHost['paths']): string {
    // A thread other than the project's main one is opened on its own.
    const thread = b && place && b.thread_id !== place.main_thread_id ? `?thread=${encodeURIComponent(b.thread_id)}` : '';
    const folderPath = place && isFolder(place) ? paths.folder(place.path) : '';
    return folderPath
        ? `${folderPath}${b?.thread_id && !b.folder ? `${folderPath.includes('?') ? '&' : '?'}session=${encodeURIComponent(b.thread_id)}` : ''}`
        : `${paths.project(b?.project_id ?? '')}${thread}`;
}

/**
 * Where a chat is bound: a project, a folder, or one thread.
 */
export type BindTarget = { project_id: string } | { thread_id: string };

/**
 * A thread's title, number or agent as the bindings show them, from the
 * thread event that changed it; the same list when no binding names it.
 */
export function withThread(list: ChannelBinding[], t: Pick<Thread, 'id' | 'title' | 'seq' | 'agent'>): ChannelBinding[] {
    // The binding omits an empty title, number or agent; the thread may not.
    const title = t.title || undefined;
    const seq = t.seq || undefined;
    const agent = t.agent || undefined;
    let changed = false;
    const next = list.map((b) => {
        let row = b;
        if (b.thread_id === t.id && !b.folder && ((b.focus_title || undefined) !== title || (b.focus_seq || undefined) !== seq || (b.focus_agent || undefined) !== agent)) {
            row = { ...row, focus_title: title, focus_seq: seq, focus_agent: agent };
        }
        if (b.target_thread_id === t.id && ((b.target_title || undefined) !== title || (b.target_seq || undefined) !== seq)) {
            row = { ...row, target_title: title, target_seq: seq };
        }
        changed ||= row !== b;
        return row;
    });
    return changed ? next : list;
}

/**
 * Every IM binding. `null` until the first answer. Read once, then again when
 * the all-projects stream says a binding changed (here, in another tab or
 * from a chat), when a project changes (archiving a folder drops the chats
 * waiting in it), after the stream reconnects, when one changes here, when
 * the tab comes back, and on a slow safety poll. A thread event updates the
 * thread's title and number in place.
 */
export function useChannelBindings(enabled: boolean) {
    const [bindings, setBindings] = useState<ChannelBinding[] | null>(null);
    const [error, setError] = useState<string | null>(null);

    useEffect(() => {
        if (!enabled) return;
        // Only the latest request may land, and none after unmount.
        let latest = 0;
        const load = () => {
            if (document.visibilityState === 'hidden') return;
            const request = ++latest;
            listChannelBindings()
                .then((list) => {
                    if (request !== latest) return;
                    setBindings(list);
                    setError(null);
                })
                .catch((e: Error) => {
                    // Keep the last list; the first failure leaves an empty one and says why.
                    if (request !== latest) return;
                    setBindings((cur) => cur ?? []);
                    setError(e.message);
                });
        };
        let soon: number | undefined;
        const loadSoon = () => {
            window.clearTimeout(soon);
            soon = window.setTimeout(load, RELOAD_DEBOUNCE_MS);
        };
        const onEvent = (ev: ProjectEvent) => {
            if (ev.type === 'channel_bindings') loadSoon();
            else if (ev.type === 'project' && (ev.data as { id?: string } | null)?.id) loadSoon();
            else if (ev.type === 'thread' && ev.data) setBindings((cur) => cur && withThread(cur, ev.data as Thread));
        };
        load();
        // Joins the page's one list and its stream (the sidebar's); opens nothing of its own.
        // IM bindings are this box's own (its bots), so they follow its list.
        const leave = subscribeProjectList(localApi, () => undefined, onEvent, load);
        const timer = window.setInterval(load, SAFETY_MS);
        window.addEventListener(IM_BINDINGS_CHANGED, load);
        document.addEventListener('visibilitychange', load);
        return () => {
            latest = -1;
            leave();
            window.clearTimeout(soon);
            window.clearInterval(timer);
            window.removeEventListener(IM_BINDINGS_CHANGED, load);
            document.removeEventListener('visibilitychange', load);
        };
    }, [enabled]);

    const bind = useCallback(async (chat: { platform: string; chatId: string; botUuid: string; alias?: string }, target: BindTarget) => {
        // The alias is saved with the binding as the last-known name, for when the chat can no longer be looked up.
        const b = await bindChannel({ platform: chat.platform, chat_id: chat.chatId, bot_uuid: chat.botUuid, chat_title: chat.alias ?? '', ...target });
        window.dispatchEvent(new Event(IM_BINDINGS_CHANGED));
        return b;
    }, []);

    const unbind = useCallback(async (id: string) => {
        await unbindChannel(id);
        window.dispatchEvent(new Event(IM_BINDINGS_CHANGED));
    }, []);

    const byChat = useMemo(() => new Map((bindings ?? []).map((b) => [chatKey(b.platform, b.chat_id), b])), [bindings]);

    return { bindings, byChat, error, bind, unbind };
}

/** The host's bots and the chats each has seen. Empty when the host has no IM. */
export function useImChats(enabled: boolean) {
    const { im } = useProjectsHost();
    const [state, setState] = useState<{ bots: ImBot[]; chats: ImChat[] } | null>(null);
    // Only the latest load may land, and none after unmount.
    const latest = useRef(0);

    const load = useCallback(async () => {
        if (!im) return;
        const request = ++latest.current;
        try {
            const bots = await im.listBots();
            // A bot whose chats cannot be read still shows; only its chats are missing.
            const lists = await Promise.all(bots.map((b) => im.listChats(b).catch(() => [] as ImChat[])));
            if (request === latest.current) setState({ bots, chats: lists.flat() });
        } catch {
            if (request === latest.current) setState((cur) => cur ?? { bots: [], chats: [] });
        }
    }, [im]);

    useEffect(() => {
        if (enabled) void load();
        const ref = latest;
        return () => {
            ref.current = -1;
        };
    }, [enabled, load]);

    return { bots: state?.bots ?? null, chats: state?.chats ?? null, reload: load };
}

/** Every project and folder by id, for saying where a chat is bound and which projects a chat can move to. */
export function useProjectDirectory(enabled: boolean): Map<string, ProjectSummary> {
    const { all } = useProjectList(enabled);
    return useMemo(() => new Map((all ?? []).map((p) => [p.id, p])), [all]);
}
