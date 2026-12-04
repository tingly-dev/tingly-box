import type { TFunction } from 'i18next';
import type { Thread, ThreadEvent } from '../../client';

/** A decision card's payload, as the coordinator's request_decision wrote it. */
export interface DecisionPayload {
    question: string;
    context?: string;
    options: { label: string; consequence?: string }[];
    recommended: number;
    reason?: string;
    chosen?: number;
    /** The user's own answer when none of the options fit. */
    custom?: string;
    /** What the card is about, as the system resolved it from the coordinator's ask. */
    thread_id?: string;
    /** The thread's number in its project, as chats name it ("#12"). */
    thread_seq?: number;
    thread_title?: string;
    number?: number;
    link_kind?: 'pr' | 'issue';
    /** The recommended option was applied by the coordinator's auto-answer. */
    auto?: boolean;
}

/** What a decision card is about, as the system resolved it (the card's payload, or an answer's copy of it). */
export type DecisionSourceFields = Pick<DecisionPayload, 'thread_id' | 'thread_seq' | 'thread_title' | 'number' | 'link_kind'>;

/** A card's thread, named "#12 Fix login" as chats name it (current number and title, the card's copy as fallback), and its PR or issue. */
export function decisionSource(d: DecisionSourceFields, threads: Map<string, Thread>, t: TFunction) {
    const th = d.thread_id ? threads.get(d.thread_id) : undefined;
    const title = d.thread_id ? th?.title ?? d.thread_title : undefined;
    const seq = th?.seq || d.thread_seq;
    const thread = title ? (seq ? `#${seq} ${title}` : title) : undefined;
    const item = d.number
        ? t(d.link_kind === 'pr' ? 'conversation.decisionPR' : d.link_kind === 'issue' ? 'conversation.decisionIssue' : 'conversation.decisionNumber', { number: d.number })
        : undefined;
    return { thread, item };
}

/** The source in one line: the thread and its PR or issue, joined by " · ". */
export function decisionAbout(d: DecisionSourceFields, threads: Map<string, Thread>, t: TFunction): string {
    const { thread, item } = decisionSource(d, threads, t);
    return [thread, item].filter(Boolean).join(' · ');
}

/** A decision card still waiting for the user, as the status bar lists it. */
export interface PendingDecision {
    id: string;
    question: string;
    /** "#12 Fix login · PR #2728", empty for a project-wide question. */
    about: string;
    context?: string;
    /** The recommended option, so the status card can say it without the whole card. */
    recommended?: string;
}

export function isOpenDecision(d: DecisionPayload): boolean {
    return (d.chosen === undefined || d.chosen === null) && !d.custom;
}

/** Reads a payload that may arrive parsed (transcript adapter) or as a string. */
function readPayload<T>(payload: unknown): T | null {
    if (!payload) return null;
    if (typeof payload === 'object') return payload as T;
    try {
        return JSON.parse(String(payload)) as T;
    } catch {
        return null;
    }
}

/**
 * The conversation's decision cards that still wait for an answer, newest
 * last, for the coordinator status bar's inbox. Cards already picked, custom
 * answered or auto-answered are left out.
 */
export function pendingDecisions(events: ThreadEvent[] | null | undefined, threads: Map<string, Thread>, t: TFunction): PendingDecision[] {
    if (!events) return [];
    const out: PendingDecision[] = [];
    for (const e of events) {
        if (e.kind !== 'decision') continue;
        const d = readPayload<DecisionPayload>(e.payload);
        if (!d || typeof d.question !== 'string' || !isOpenDecision(d)) continue;
        out.push({
            id: e.id,
            question: d.question,
            about: decisionAbout(d, threads, t),
            context: d.context,
            recommended: d.options?.[d.recommended]?.label,
        });
    }
    return out;
}
