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
    /** Why the card closed unanswered; unset while it waits or once answered. */
    closed?: DecisionClosed;
    /** The reason in words: the coordinator's when it withdrew the card. */
    closed_note?: string;
    closed_at?: string;
    /** The newer card that replaced this one. */
    superseded_by?: string;
    /** The PR event that resolved the card: pr_merged, pr_closed or pr_conflicts_gone. */
    resolved_by?: string;
    /** The card's PR had merge conflicts when it was asked. */
    pr_conflicts?: boolean;
}

/**
 * Why a card closed without an answer: the system (resolved, superseded,
 * expired), the coordinator (withdrawn) or the user (handled, dismissed).
 */
export type DecisionClosed = 'resolved' | 'superseded' | 'expired' | 'withdrawn' | 'handled' | 'dismissed';

/** How the user closes a card without answering it. */
export type DismissReason = Extract<DecisionClosed, 'handled' | 'dismissed'>;

/** A closed card's state in words, for the card itself. */
export function decisionClosedText(d: DecisionPayload, t: TFunction): string | undefined {
    if (!d.closed) return undefined;
    switch (d.closed) {
        case 'resolved':
            if (d.resolved_by === 'pr_merged') return t('conversation.decisionClosed.merged', { number: d.number });
            if (d.resolved_by === 'pr_closed') return t('conversation.decisionClosed.prClosed', { number: d.number });
            if (d.resolved_by === 'pr_conflicts_gone') return t('conversation.decisionClosed.conflictsGone', { number: d.number });
            return t('conversation.decisionClosed.resolved');
        case 'withdrawn':
            return d.closed_note ? t('conversation.decisionClosed.withdrawnWhy', { reason: d.closed_note }) : t('conversation.decisionClosed.withdrawn');
        case 'superseded':
        case 'expired':
        case 'handled':
        case 'dismissed':
            return t(`conversation.decisionClosed.${d.closed}`);
        default:
            return t('conversation.decisionClosed.resolved');
    }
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

/** A decision card's event, as the conversation and the status bar both render it. */
export interface DecisionMessage {
    id?: string;
    payload?: unknown;
}

/** The card still waits for the user: neither answered nor closed. */
export function isOpenDecision(d: DecisionPayload): boolean {
    return (d.chosen === undefined || d.chosen === null) && !d.custom && !d.closed;
}

/** Reads a payload that may arrive parsed (transcript adapter) or as a string. */
export function parsePayload<T>(payload: unknown): T | null {
    if (!payload) return null;
    if (typeof payload === 'object') return payload as T;
    try {
        return JSON.parse(String(payload)) as T;
    } catch {
        return null;
    }
}

/** The conversation's decision cards, whatever their state, in transcript order. */
export function decisionMessages(events: ThreadEvent[] | null | undefined): ThreadEvent[] {
    if (!events) return [];
    return events.filter((e) => {
        if (e.kind !== 'decision') return false;
        const d = parsePayload<DecisionPayload>(e.payload);
        return !!d && typeof d.question === 'string';
    });
}

/**
 * The conversation's decision cards that still wait for an answer, in
 * transcript order. Cards already picked, custom answered, auto-answered or
 * closed are left out. The events themselves go to the same
 * DecisionCard the conversation renders, so both views answer through one
 * handler.
 */
export function pendingDecisionMessages(events: ThreadEvent[] | null | undefined): ThreadEvent[] {
    if (!events) return [];
    return events.filter((e) => {
        if (e.kind !== 'decision') return false;
        const d = parsePayload<DecisionPayload>(e.payload);
        return !!d && typeof d.question === 'string' && isOpenDecision(d);
    });
}

/**
 * The cards the status bar lists: the server's pending list, which sees cards
 * older than the loaded transcript, plus the transcript's own, keyed by id so a
 * card both know is listed once (the transcript's copy wins, it is the one the
 * conversation renders and the first to hear a card closed). Only cards still
 * waiting, newest first: the one most likely to be acted on leads.
 */
export function mergeDecisions(server: ThreadEvent[], fromTranscript: ThreadEvent[]): ThreadEvent[] {
    const byId = new Map<string, ThreadEvent>();
    for (const e of server) if (e.id) byId.set(e.id, e);
    for (const e of fromTranscript) if (e.id) byId.set(e.id, e);
    return [...byId.values()]
        .filter((e) => {
            const d = parsePayload<DecisionPayload>(e.payload);
            return !!d && isOpenDecision(d);
        })
        .sort((a, b) => {
            const at = a.created_at ?? '';
            const bt = b.created_at ?? '';
            return at === bt ? (b.id ?? '').localeCompare(a.id ?? '') : bt.localeCompare(at);
        });
}
