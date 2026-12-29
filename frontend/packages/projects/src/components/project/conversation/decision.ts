import type { TFunction } from 'i18next';
import type { Thread, ThreadEvent } from '../../../client';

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
    /** The repository the number is in, owner/name. */
    repo?: string;
    /** How the card names its PR or issue when "#N" alone could mean another ("owner/name#13"); unset when "#N" is enough. */
    ref?: string;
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
            if (d.resolved_by === 'pr_merged') return t('conversation.decisionClosed.merged', { ref: d.ref || `#${d.number}` });
            if (d.resolved_by === 'pr_closed') return t('conversation.decisionClosed.prClosed', { ref: d.ref || `#${d.number}` });
            if (d.resolved_by === 'pr_conflicts_gone') return t('conversation.decisionClosed.conflictsGone', { ref: d.ref || `#${d.number}` });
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
export type DecisionSourceFields = Pick<DecisionPayload, 'thread_id' | 'thread_seq' | 'thread_title' | 'number' | 'ref' | 'link_kind'>;

/** A card's thread, named "#12 Fix login" as chats name it (current number and title, the card's copy as fallback), and its PR or issue. */
export function decisionSource(d: DecisionSourceFields, threads: Map<string, Thread>, t: TFunction) {
    const th = d.thread_id ? threads.get(d.thread_id) : undefined;
    const title = d.thread_id ? th?.title ?? d.thread_title : undefined;
    const seq = th?.seq || d.thread_seq;
    const thread = title ? (seq ? `#${seq} ${title}` : title) : undefined;
    const item = d.number
        ? t(d.link_kind === 'pr' ? 'conversation.decisionPR' : d.link_kind === 'issue' ? 'conversation.decisionIssue' : 'conversation.decisionNumber', { ref: d.ref || `#${d.number}` })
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
    /** When the card was asked (an event's created_at, a transcript entry's timestamp): an auto-answer counts from it. */
    created_at?: string;
    timestamp?: string;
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

const byTime = (a: ThreadEvent, b: ThreadEvent) => {
    const at = a.created_at ?? '';
    const bt = b.created_at ?? '';
    return at === bt ? 0 : at < bt ? -1 : 1;
};

/**
 * A thread's events with the coordinator's cards about it put in at the time
 * each was asked, so the thread's transcript reads them in place. With older
 * events still unloaded (more), a card older than the page waits for Load
 * earlier rather than sitting at the top out of order.
 */
export function withDecisions(events: ThreadEvent[], cards: ThreadEvent[], more: boolean): ThreadEvent[] {
    if (cards.length === 0) return events;
    const from = more ? events[0]?.created_at ?? '' : '';
    const fit = cards.filter((c) => (c.created_at ?? '') >= from).sort(byTime);
    if (fit.length === 0) return events;
    const out: ThreadEvent[] = [];
    let i = 0;
    for (const e of events) {
        while (i < fit.length && byTime(fit[i], e) < 0) out.push(fit[i++]);
        out.push(e);
    }
    while (i < fit.length) out.push(fit[i++]);
    return out;
}

/** The thread a card is about, from its payload. */
export function decisionThreadId(e: ThreadEvent): string | undefined {
    if (e.kind !== 'decision') return undefined;
    return parsePayload<DecisionPayload>(e.payload)?.thread_id || undefined;
}

/**
 * The cards about a thread (newest first) after the coordinator's stream
 * brought event: a card about the thread is added or replaced (answered,
 * closed); anything else leaves the list as it is.
 */
export function upsertDecisionAbout(list: ThreadEvent[], event: ThreadEvent, threadId: string): ThreadEvent[] {
    if (!event.id || decisionThreadId(event) !== threadId) return list;
    const i = list.findIndex((e) => e.id === event.id);
    if (i >= 0) {
        const next = list.slice();
        next[i] = event;
        return next;
    }
    return [...list, event].sort((a, b) => byTime(b, a));
}

/**
 * The server's list of waiting cards after the stream brought a card: a card
 * still waiting is added or replaced, one answered or closed leaves the list.
 * The stream carries every change to a card (asked, chosen, closed), so the
 * list stays current without being read again.
 */
export function upsertOpenDecision(list: ThreadEvent[], event: ThreadEvent): ThreadEvent[] {
    if (event.kind !== 'decision' || !event.id) return list;
    const d = parsePayload<DecisionPayload>(event.payload);
    const open = !!d && typeof d.question === 'string' && isOpenDecision(d);
    const rest = list.filter((e) => e.id !== event.id);
    if (!open) return rest.length === list.length ? list : rest;
    return [...rest, event];
}

/** The project's coordinator auto-answer setting, which alone answers decision cards by itself. */
export interface DecisionAuto {
    setting: string;
    /** When the setting was last turned on: cards asked before it wait for the user. */
    since?: string;
}

/** The server's delay for "delay" (AutoAnswerAfter) and the cap of "delay:<minutes>". */
const AUTO_DELAY_MINUTES = 5;
const AUTO_MAX_MINUTES = 60;

/**
 * When the coordinator's auto-answer picks a card's recommended option, as the
 * server times it (autoAnswerDeadline): null when it never will (off, an
 * unknown setting, or a card asked before the setting was turned on).
 */
export function decisionAutoAt(createdAt: string | undefined, auto: DecisionAuto): Date | null {
    let minutes: number;
    if (auto.setting === 'now') minutes = 0;
    else if (auto.setting === 'delay') minutes = AUTO_DELAY_MINUTES;
    else {
        const m = /^delay:([1-9]\d*)$/.exec(auto.setting);
        if (!m) return null;
        minutes = Number(m[1]);
        if (minutes > AUTO_MAX_MINUTES) return null;
    }
    if (!createdAt) return null;
    const asked = new Date(createdAt);
    if (Number.isNaN(asked.getTime())) return null;
    if (auto.since && asked < new Date(auto.since)) return null;
    return new Date(asked.getTime() + minutes * 60_000);
}
