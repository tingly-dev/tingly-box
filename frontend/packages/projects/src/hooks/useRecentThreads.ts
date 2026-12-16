// The Workspace home's recent list: every open thread across every project
// and folder (main threads left out), the ones that wait on the user first.
// Read once, then kept current by the all-projects stream's thread frames;
// read again when the stream reconnects.
import { useApi } from '../client/scope';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { unwrap, type ProjectSummary, type Thread } from '../client';
import { useProjectList } from './useProjectList';
import type { ProjectEvent } from './useProjectEvents';

/** Still open: something to answer, to watch or to review. Resolved and idle threads are history, not "recent". */
export const RECENT_STATUSES = ['waiting', 'failed', 'working', 'ready'];

/** Waits on the user: a question, an approval or a failed turn. */
export const needsUser = (t: Thread) => t.status === 'waiting' || t.status === 'failed';

/** Waiting on the user first, then the most recently updated. */
export const recentOrder = (a: Thread, b: Thread) => Number(needsUser(b)) - Number(needsUser(a)) || b.updated_at.localeCompare(a.updated_at);

/** A project whose coordinator waits on the user's decision cards: one row in Recent. */
export interface WaitingCoordinator {
    project: ProjectSummary;
    open: number;
    question: string;
    at: string;
}

export interface RecentThreads {
    /** Null until the first read. */
    threads: Thread[] | null;
    /** The projects and folders they belong to, by id. */
    places: Map<string, ProjectSummary>;
    /** Projects with decision cards still waiting, newest first (from the shared project list). */
    coordinators: WaitingCoordinator[];
}

export function useRecentThreads(): RecentThreads {
    const { api } = useApi();
    const [threads, setThreads] = useState<Thread[] | null>(null);
    const [epoch, setEpoch] = useState(0);
    const mains = useRef<Set<string>>(new Set());

    const onEvent = useCallback((ev: ProjectEvent) => {
        if (ev.type !== 'thread') return;
        const th = ev.data as Thread;
        // A project's main thread is its conversation, not a row of work.
        if (mains.current.has(th.id)) return;
        const wanted = RECENT_STATUSES.includes(th.status) && !th.archived_at;
        setThreads((list) => {
            if (list === null) return list;
            const rest = list.filter((x) => x.id !== th.id);
            return wanted ? [...rest, th] : rest.length === list.length ? list : rest;
        });
    }, []);
    const onOpen = useCallback(() => setEpoch((n) => n + 1), []);
    const { all } = useProjectList(true, onEvent, onOpen);

    const places = useMemo(() => new Map((all ?? []).map((p) => [p.id, p])), [all]);
    const mainIds = useMemo(() => new Set((all ?? []).map((p) => p.main_thread_id).filter((id): id is string => !!id)), [all]);
    useEffect(() => { mains.current = mainIds; }, [mainIds]);

    useEffect(() => {
        let alive = true;
        // Rows only: no task or last report (most of each thread's bytes). A
        // thread frame from the stream carries them; the rows do not read them.
        void unwrap(api.GET('/api/v1/projects/threads', { params: { query: { status: RECENT_STATUSES.join(','), brief: true } } })).then(
            (r) => { if (alive) setThreads(r.threads.filter((th) => !th.archived_at)); },
            // Unreachable: keep what was shown (an empty list on the first read).
            () => { if (alive) setThreads((list) => list ?? []); },
        );
        return () => { alive = false; };
    }, [epoch]);

    const sorted = useMemo(() => threads && threads.filter((th) => !mainIds.has(th.id)).sort(recentOrder), [threads, mainIds]);
    const coordinators = useMemo(() => (all ?? [])
        .filter((p) => (p.decisions?.open ?? 0) > 0)
        .map((p) => ({ project: p, open: p.decisions.open, question: p.decisions.question ?? '', at: p.decisions.at ?? p.updated_at }))
        .sort((a, b) => b.at.localeCompare(a.at)), [all]);
    return { threads: sorted, places, coordinators };
}
