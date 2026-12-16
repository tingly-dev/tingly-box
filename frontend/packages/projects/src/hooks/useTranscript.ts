import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { unwrap, type ProjectsApi, type Subagent, type ThreadEvent } from '../client';
import { useApi } from '../client/scope';
import type { SubagentSteps } from '../transcript';

/**
 * How many of the latest events a thread opens with; older ones load on
 * request, PAGE at a time. Small, so a thread opens fast on a slow link: a
 * turn is a few dozen events.
 */
export const TAIL = 50;
export const PAGE = 100;
/** Threads whose transcript is kept for going back to them. */
const CACHE_MAX = 20;

interface Transcript {
    /**
     * The loaded part of the conversation, every usage event (the status
     * line totals them), and the steps of the subagents that were opened.
     */
    events: ThreadEvent[];
    /** Older conversation events exist that are not loaded. */
    more: boolean;
    /** Subagents (by Agent call) whose steps were read, and whether older steps exist. */
    agents: Record<string, { more: boolean }>;
}


/**
 * Reads a subagent's steps when its card opens, and finds a subagent in a
 * transcript read a page at a time: the whole list, one subagent's own
 * events, and the conversation back to where it was called.
 */
export interface TranscriptSubagents extends SubagentSteps {
    /** Every subagent of the thread, oldest first. */
    list: () => Promise<Subagent[]>;
    /** A call's own events (the call, its result, its task events), whether or not they are loaded. */
    own: (call: string) => Promise<ThreadEvent[]>;
    /**
     * Loads the conversation back to a tool call, so it can be shown in
     * place. eventId is the call's event when known (a subagent's list row).
     */
    locate: (call: string, eventId?: string) => Promise<void>;
}

/** The transcripts seen on this page, by thread, most recent last. */
const caches = new Map<string, Map<string, Transcript>>();

/** A backend's transcripts (a remote host keeps its own; .design/remote-hosts.md D13). */
function cacheFor(key: string): Map<string, Transcript> {
    let cache = caches.get(key);
    if (!cache) caches.set(key, (cache = new Map()));
    return cache;
}

function remember(cache: Map<string, Transcript>, threadId: string, t: Transcript) {
    cache.delete(threadId);
    cache.set(threadId, t);
    if (cache.size > CACHE_MAX) cache.delete(cache.keys().next().value!);
}

/** For tests. */
export const forgetTranscripts = () => caches.clear();

const time = (s: string) => new Date(s).getTime();

/**
 * The first loaded event of the conversation itself: what the window starts
 * at, and what the page before it is read from (usage events and subagent
 * steps are loaded apart from the window).
 */
const windowFirst = (list: ThreadEvent[]) => list.find((e) => !e.parent && e.kind !== 'usage');

/**
 * Adds or replaces events by id, in created order. An event older than the
 * loaded window (an old approval answered) is only replaced, never added: it
 * would sit at the top with a gap above it.
 */
export function mergeEvents(list: ThreadEvent[], incoming: ThreadEvent[]): ThreadEvent[] {
    if (incoming.length === 0) return list;
    const index = new Map(list.map((e, i) => [e.id, i]));
    const next = list.slice();
    const first = windowFirst(list);
    const start = first ? time(first.created_at) : -Infinity;
    let added = false;
    for (const e of incoming) {
        const i = index.get(e.id);
        // A clipped copy of an event read whole, unchanged since, keeps the whole one.
        if (i !== undefined && e.clipped && !next[i].clipped && e.updated_at === next[i].updated_at) continue;
        if (i !== undefined) next[i] = e;
        else if (time(e.created_at) >= start) {
            index.set(e.id, next.length);
            next.push(e);
            added = true;
        }
    }
    // Stable: events written in the same instant keep their order.
    return added ? next.sort((a, b) => time(a.created_at) - time(b.created_at)) : next;
}

/** The latest write among the events, as a `since` cursor. */
function cursor(events: ThreadEvent[]): string | undefined {
    let max = -Infinity;
    for (const e of events) max = Math.max(max, time(e.updated_at ?? e.created_at));
    // Millisecond precision rounds down; since is inclusive, so nothing is missed.
    return Number.isFinite(max) ? new Date(max).toISOString() : undefined;
}

/** Events read in pages that may overlap what is loaded: added once each, in created order. */
const prepend = (list: ThreadEvent[], older: ThreadEvent[]) => {
    const have = new Set(list.map((e) => e.id));
    return [...older.filter((e) => !have.has(e.id)), ...list].sort((a, b) => time(a.created_at) - time(b.created_at));
};

// Every read but a call's own is clipped: a tool call shows one line until it
// is opened, and opening it reads it whole (whole).
const eventsReader = (api: ProjectsApi['api']) => (id: string, query: { parent?: string; call?: string; limit?: number; before?: string; from?: string; since?: string }) =>
    unwrap(api.GET('/api/v1/projects/threads/{id}/events', { params: { path: { id }, query: query.call ? query : { ...query, clip: true } } }));

/**
 * One thread's transcript, read in pieces: the latest TAIL events on first
 * open, only what was added or changed since on a reconnect or a return to the
 * thread (kept per thread for the page's life), and older pages on request.
 * Live entries from the event stream go in with `apply`.
 */
export function useTranscript(threadId: string) {
    const client = useApi();
    const cache = cacheFor(client.key);
    const api = client.api;
    const fetchEvents = useMemo(() => eventsReader(client.api), [client]);
    const [state, setState] = useState<{ threadId: string; t: Transcript | null }>(() => ({ threadId, t: cache.get(threadId) ?? null }));
    // Switching threads shows the cached transcript (or none) at once.
    if (state.threadId !== threadId) setState({ threadId, t: cache.get(threadId) ?? null });
    const current = useRef(threadId);
    // Live entries that came before the first read landed, so it cannot miss them.
    const early = useRef<ThreadEvent[]>([]);
    useLayoutEffect(() => {
        current.current = threadId;
        early.current = [];
    }, [threadId]);

    // Reads in flight, by thread: the view shows a loading pill while any runs.
    const [reading, setReading] = useState<Record<string, number>>({});
    const track = useCallback(<T,>(id: string, read: () => Promise<T>): Promise<T> => {
        const bump = (d: number) => setReading((r) => {
            const n = (r[id] ?? 0) + d;
            const next = { ...r };
            if (n > 0) next[id] = n; else delete next[id];
            return next;
        });
        bump(1);
        return read().finally(() => bump(-1));
    }, []);

    const update = useCallback((id: string, fn: (t: Transcript | null) => Transcript | null) => {
        if (id !== current.current) return;
        setState((s) => {
            if (s.threadId !== id) return s;
            const t = fn(s.t);
            if (t) remember(cache, id, t);
            return { threadId: id, t };
        });
    }, []);

    /** Reads what was missed (everything recent when nothing is loaded yet). */
    const catchUp = useCallback(async () => {
        const id = current.current;
        if (!id) return;
        return track(id, async () => {
            const have = cache.get(id);
            const since = have && cursor(have.events);
            if (since) {
                const r = await fetchEvents(id, { since });
                update(id, (t) => t && { ...t, events: mergeEvents(t.events, r.events) });
            } else {
                const r = await fetchEvents(id, { limit: TAIL });
                if (id !== current.current) return;
                const pending = early.current.filter((e) => e.thread_id === id);
                early.current = [];
                update(id, (t) => ({ events: mergeEvents(mergeEvents(r.events, t?.events ?? []), pending), more: r.more, agents: t?.agents ?? {} }));
            }
        });
    }, [update, track]);

    /** Loads the page before the first loaded event. */
    const loadEarlier = useCallback(async () => {
        const id = current.current;
        const first = windowFirst(cache.get(id)?.events ?? []);
        if (!first) return;
        const r = await track(id, () => fetchEvents(id, { limit: PAGE, before: first.id }));
        update(id, (t) => t && { ...t, events: prepend(t.events, r.events), more: r.more });
    }, [update, track]);

    /** Reads a subagent's latest steps, or (earlier) the page before its first loaded one. */
    const loadAgent = useCallback(async (call: string, earlier = false) => {
        const id = current.current;
        const firstStep = cache.get(id)?.events.find((e) => e.parent === call);
        const r = await track(id, () => fetchEvents(id, { parent: call, limit: earlier ? PAGE : TAIL, ...(earlier && firstStep && { before: firstStep.id }) }));
        update(id, (t) => t && { ...t, events: prepend(t.events, r.events), agents: { ...t.agents, [call]: { more: r.more } } });
    }, [update, track]);

    const listAgents = useCallback(async () => (await unwrap(api.GET('/api/v1/projects/threads/{id}/subagents', { params: { path: { id: current.current } } }))).subagents, []);
    const ownEvents = useCallback(async (call: string) => (await fetchEvents(current.current, { call })).events, []);

    /** Reads a clipped call (its input and output) whole, in place. */
    const whole = useCallback(async (call: string) => {
        const id = current.current;
        const r = await track(id, () => fetchEvents(id, { call }));
        update(id, (t) => t && { ...t, events: mergeEvents(t.events, r.events) });
    }, [update, track]);

    /** Extends the loaded window back to a call (one read: the window stays contiguous). */
    const locate = useCallback(async (call: string, eventId?: string) => {
        const id = current.current;
        const isCall = (e: ThreadEvent) => !e.parent && e.kind === 'tool_use' && e.request_id === call;
        if ((cache.get(id)?.events ?? []).some(isCall)) return;
        return track(id, async () => {
            const from = eventId ?? (await fetchEvents(id, { call })).events.find(isCall)?.id;
            if (!from) return;
            const first = windowFirst(cache.get(id)?.events ?? []);
            const r = await fetchEvents(id, { from, ...(first && { before: first.id }) });
            update(id, (t) => t && { ...t, events: prepend(t.events, r.events), more: r.more });
        });
    }, [update, track]);

    /** A live entry from the event stream. */
    const apply = useCallback((e: ThreadEvent) => {
        if (e.thread_id === current.current && !cache.has(e.thread_id)) early.current.push(e);
        update(e.thread_id, (t) => t && { ...t, events: mergeEvents(t.events, [e]) });
    }, [update]);

    /** Changes loaded events in place (streamed text). */
    const edit = useCallback((fn: (events: ThreadEvent[]) => ThreadEvent[]) => {
        const id = current.current;
        update(id, (t) => t && { ...t, events: fn(t.events) });
    }, [update]);

    useEffect(() => {
        if (threadId) catchUp().catch(() => undefined);
    }, [threadId, catchUp]);

    const t = state.threadId === threadId ? state.t : null;
    const agents = t?.agents;
    const subagents = useMemo<TranscriptSubagents>(() => ({
        steps: (call) => {
            const a = agents?.[call];
            return a ? { loaded: true, more: a.more } : { loaded: false };
        },
        load: loadAgent,
        list: listAgents,
        own: ownEvents,
        locate,
        whole,
    }), [agents, loadAgent, listAgents, ownEvents, locate, whole]);
    // Reading from the server: the first read, a catch-up on return or
    // reconnect, an earlier page, a subagent's steps, a call read whole, a
    // jump back to a call.
    const loading = (reading[threadId] ?? 0) > 0;
    return { events: t?.events ?? null, more: t?.more ?? false, loading, catchUp, loadEarlier, apply, edit, subagents };
}
