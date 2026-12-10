// Desktop notifications for the workspace: while the tab is hidden, the
// moments that need the user surface as system notifications, and clicking
// one brings them to the right place.
//
// The triggers ride the one all-projects event stream every mounted
// workspace surface already keeps alive (projectListStore): a thread whose
// status moved to `waiting` (a question, an approval, a report that needs
// input) or `failed`, a turn that ended with a new report, a coordinator turn
// that ended with a reply, and the coordinator's decision cards (the one
// transcript entry the stream forwards — see the Projects hub). A turn that
// ended with nothing new to read stays silent: "the turn finished" alone is
// not worth a ping. Nothing fires while the tab is watched: the page itself
// is the notification then.
//
// Every notification names its place (project · #N thread) in the title and
// says what is there in the body: the question, the failure, the first lines
// of the report or reply.
import { api, isFolder, unwrap, type ProjectSummary, type Thread, type ThreadEvent } from '../client';
import { getProjectList as listRows, subscribeProjectList } from '../hooks/projectListStore';
import type { ProjectEvent } from '../hooks/useProjectEvents';
import { readLocal, writeLocal } from '../utils/storage';
import { notificationPermission, showBrowserNotification, type BrowserNotification } from './browser';

export const NOTIFICATIONS_SETTING = 'notifications';

/** What a thread's status change asks of the user. */
export type ThreadAttention = 'waiting' | 'failed' | 'finished';

export interface NotificationUi {
    /** The workspace's strings, in the host's language. */
    t: (key: string, values?: Record<string, unknown>) => string;
    navigate: (to: string) => void;
    /** Where the workspace pages live in the host's router. */
    paths: { project: (id: string) => string; folder: (path?: string) => string };
}

interface Engine {
    ui: NotificationUi | null;
    /** Leaves the project stream; null while the engine is not watching. */
    stop: (() => void) | null;
    /** The last status seen per thread; the first sight of a thread baselines it. */
    status: Map<string, string>;
    /** The last report seen per thread: a turn notifies only when it changed. */
    reports: Map<string, string>;
    /** The last coordinator reply notified per main thread, so one is never told twice. */
    replies: Map<string, string>;
    /** Open decision notifications, so an answered card closes its ping. */
    decisions: Map<string, BrowserNotification>;
}

const engine: Engine = { ui: null, stop: null, status: new Map(), reports: new Map(), replies: new Map(), decisions: new Map() };

/** The user's choice. On unless they turned it off: the browser's permission
 * is what still has to be asked for (a click does that, never the page load). */
export function notificationsPreferred(): boolean {
    return readLocal(NOTIFICATIONS_SETTING) !== '0';
}

/** Preferred and permitted: a browser that revoked the permission silently
 * turns the feature off again. */
export function notificationsEnabled(): boolean {
    return notificationsPreferred() && notificationPermission() === 'granted';
}

/** Starts or stops the engine to match the preference and the permission now
 * (the permission may have changed in the browser's own settings). */
export function syncNotifications(): void {
    if (notificationsEnabled()) startEngine();
    else stopEngine();
}

/** Remembers the user's choice and starts or stops the engine to match. */
export function setNotificationsEnabled(on: boolean): void {
    writeLocal(NOTIFICATIONS_SETTING, on ? '1' : '0');
    resetBaseline();
    stopEngine();
    syncNotifications();
}

/** The engine does not speak without the workspace's strings and routes; the
 * bridge every mounted surface renders provides them. */
export function setNotificationUi(ui: NotificationUi): void {
    engine.ui = ui;
}

function startEngine(): void {
    if (engine.stop) return;
    engine.status = new Map();
    engine.reports = new Map();
    engine.replies = new Map();
    engine.stop = subscribeProjectList(() => undefined, onProjectEvent);
}

function stopEngine(): void {
    if (!engine.stop) return;
    engine.stop();
    engine.stop = null;
    for (const n of engine.decisions.values()) n.close();
    engine.decisions.clear();
}

function resetBaseline(): void {
    engine.status = new Map();
    engine.reports = new Map();
    engine.replies = new Map();
}

/**
 * The status change a thread event asks of the user, or null. The first
 * status seen for a thread only baselines it: what was already on screen
 * when the engine started is the app's news, not a notification's.
 */
export function classifyTransition(prev: string | undefined, next: string): ThreadAttention | null {
    if (!prev) return null;
    if (next === 'waiting') return prev === 'waiting' ? null : 'waiting';
    if (next === 'failed') return prev === 'failed' ? null : 'failed';
    if ((next === 'ready' || next === 'idle') && (prev === 'working' || prev === 'waiting')) return 'finished';
    return null;
}

/** A pending decision card: its question and the thread it is about. */
export interface PendingDecision {
    question: string;
    threadSeq?: number;
    threadTitle?: string;
}

/** The pending decision in a decision card's payload, if it still is one: not
 * picked, not answered in the user's own words, not closed. */
export function parseDecision(ev: ThreadEvent): PendingDecision | null {
    try {
        const d = JSON.parse(ev.payload ?? '') as {
            question?: string;
            chosen?: number | null;
            custom?: string;
            closed?: string;
            thread_seq?: number;
            thread_title?: string;
        };
        if (d.chosen != null || d.custom || d.closed) return null;
        return { question: d.question ?? '', threadSeq: d.thread_seq, threadTitle: d.thread_title };
    } catch {
        return null;
    }
}

/** A notification's title: the project, then the thread as the rail shows it
 * (`#N title`). The main thread is the project's conversation, so the project
 * alone names it. */
export function noticeTitle(projectName: string | undefined, thread?: { seq?: number; title?: string }): string {
    const ref = thread?.title ? (thread.seq && thread.seq > 0 ? `#${thread.seq} ${thread.title}` : thread.title) : '';
    return [projectName, ref].filter(Boolean).join(' · ');
}

/** A notification's body from a report or reply in Markdown: its first lines
 * as plain text (no heading marks, bullets, emphasis, code fences or table
 * rules), clipped with an ellipsis. Empty when the text says nothing. */
export function summarize(text: string | undefined, max = 180): string {
    const lines: string[] = [];
    for (const raw of (text ?? '').split('\n')) {
        const line = raw
            .trim()
            .replace(/^```.*$/, '')
            .replace(/^\|?[\s:|-]+\|?$/, '')
            .replace(/^(#{1,6}|>|[-*+]|\d+[.)])\s+/, '')
            .replace(/\[([^\]]*)\]\([^)]*\)/g, '$1')
            .replace(/(\*\*|__|`)/g, '')
            .trim();
        if (line) lines.push(line);
        if (lines.length === 3) break;
    }
    const out = lines.join('\n');
    return out.length > max ? `${out.slice(0, max - 1).trimEnd()}…` : out;
}

/** What one thread change asks the user, or null for nothing worth a ping. */
export interface ThreadNotice {
    kind: 'waiting' | 'failed' | 'report';
    body: string;
}

/**
 * The notice a thread's change carries. Waiting and failed always speak (the
 * thread's own reason, else the generic line). A finished turn speaks only
 * when it left a new report, and with that report; a turn that ended with
 * the same report as before (or none) is silent.
 */
export function threadNotice(attention: ThreadAttention, thread: Pick<Thread, 'wait_reason' | 'last_report'>, prevReport: string | undefined, t: NotificationUi['t']): ThreadNotice | null {
    if (attention === 'waiting' || attention === 'failed') {
        return { kind: attention, body: thread.wait_reason?.trim() || t(`notifications.${attention}`) };
    }
    const report = thread.last_report ?? '';
    if (!report.trim() || report === prevReport) return null;
    const body = summarize(report);
    return body ? { kind: 'report', body } : null;
}

/** Transcript entries that are not part of the conversation's last word:
 * bookkeeping, tool traffic and cards (a decision speaks for itself). */
const QUIET_KINDS = new Set(['usage', 'tool_use', 'tool_result', 'task', 'system', 'thread_started', 'suggestions', 'decision', 'file', 'command']);

/** The coordinator's reply that ended its turn: the newest conversation entry,
 * when it is the coordinator's text. Null when the turn ended on an input (a
 * user message, a thread's report) without a word back. Events are oldest first. */
export function latestReply(events: ThreadEvent[]): ThreadEvent | null {
    for (let i = events.length - 1; i >= 0; i--) {
        const e = events[i];
        if (QUIET_KINDS.has(e.kind)) continue;
        return e.kind === 'assistant' && e.content?.trim() ? e : null;
    }
    return null;
}

const onProjectEvent = (ev: ProjectEvent): void => {
    if (!notificationsEnabled()) return;
    if (ev.type === 'thread') onThread(ev.data as Thread);
    else if (ev.type === 'thread_event') onThreadEvent(ev.data as ThreadEvent, ev.project_id);
};

function onThread(thread: Thread): void {
    if (thread.archived_at) return;
    const prev = engine.status.get(thread.id);
    const prevReport = engine.reports.get(thread.id);
    engine.status.set(thread.id, thread.status);
    engine.reports.set(thread.id, thread.last_report ?? '');
    const attention = classifyTransition(prev, thread.status);
    if (!attention) return;
    // The gate the feature lives by: a page the user is looking at already shows this.
    if (pageIsWatched()) return;
    const t = engine.ui?.t ?? ((key: string) => key);
    const project = listRows()?.find((p) => p.id === thread.project_id);
    const main = project?.main_thread_id === thread.id;
    const title = noticeTitle(project?.name, main ? undefined : thread) || thread.title;
    if (attention === 'finished' && main) {
        // The coordinator's turn ended: its reply is the news, read from the conversation.
        void notifyReply(thread, title);
        return;
    }
    const notice = threadNotice(attention, thread, prevReport, t);
    if (notice) notify(title, notice.body, `tb-thread-${thread.id}`, () => threadUrl(thread));
}

/** Notifies the coordinator's reply that ended its turn, once; silent when the
 * turn ended without one or the conversation cannot be read. */
async function notifyReply(thread: Thread, title: string): Promise<void> {
    let events: ThreadEvent[];
    try {
        events = (await unwrap(api.GET('/api/v1/threads/{id}/events', { params: { path: { id: thread.id }, query: { limit: 20, clip: true } } }))).events ?? [];
    } catch {
        return;
    }
    const reply = latestReply(events);
    if (!reply || engine.replies.get(thread.id) === reply.id) return;
    engine.replies.set(thread.id, reply.id);
    // The user may have come back while the read was out.
    if (!engine.stop || pageIsWatched()) return;
    const body = summarize(reply.content);
    if (body) notify(title, body, `tb-thread-${thread.id}`, () => threadUrl(thread));
}

function onThreadEvent(event: ThreadEvent, projectId: string): void {
    if (event.kind !== 'decision') return;
    const decision = parseDecision(event);
    if (!decision) {
        // The user picked (or the card went away): its ping no longer matters.
        engine.decisions.get(event.id)?.close();
        engine.decisions.delete(event.id);
        return;
    }
    if (pageIsWatched()) return;
    const t = engine.ui?.t ?? ((key: string) => key);
    const project = listRows()?.find((p) => p.id === projectId);
    const about = decision.threadTitle ? { seq: decision.threadSeq, title: decision.threadTitle } : undefined;
    const title = noticeTitle(project?.name || t('nav.projects'), about);
    const body = decision.question || summarize(event.content) || t('notifications.decision');
    const n = notify(title, body, `tb-decision-${event.id}`, () => projectUrl(projectId));
    if (n) engine.decisions.set(event.id, n);
}

/** Whether the user is looking at this page: the tab is showing and its window
 * has focus. A visible tab in a window behind another app is not being watched. */
export function pageIsWatched(): boolean {
    return document.visibilityState === 'visible' && document.hasFocus();
}

/** One notification: the title names the place, the body says what it wants,
 * and a click lands on the place that answers it. */
function notify(title: string, body: string, tag: string, url: () => string | undefined): BrowserNotification | null {
    const n = showBrowserNotification(clip(title) || 'Tingly Box', {
        body: clip(body),
        // One ping per thread or card: a newer replaces an older, never piles up.
        tag,
        renotify: true,
    });
    if (!n) return null;
    n.onclick = () => {
        const to = url();
        if (to) engine.ui?.navigate(to);
        window.focus();
        n.close();
    };
    return n;
}

/** Where a thread's ping leads: the folder session or the project page with
 * the thread open (its approvals and questions are answered there); the
 * conversation itself is the project page. A project the list has not loaded
 * yet is taken for a project, not a folder, so the click still lands somewhere. */
export function threadUrl(thread: Thread): string | undefined {
    const ui = engine.ui;
    if (!ui) return undefined;
    const project = listRows()?.find((p) => p.id === thread.project_id);
    if (project) return threadLocation(ui.paths, project, thread);
    return withParams(ui.paths.project(thread.project_id), { thread: thread.id });
}

/** The place of a thread in the host's router (see threadUrl); the home's "needs you" rows open threads the same way. */
export function threadLocation(paths: NotificationUi['paths'], project: ProjectSummary, thread: Thread): string {
    if (isFolder(project)) return withParams(paths.folder(project.path), { session: thread.id });
    if (thread.id === project.main_thread_id) return paths.project(project.id);
    return withParams(paths.project(project.id), { thread: thread.id });
}

function projectUrl(projectId: string): string | undefined {
    return engine.ui && listRows()?.some((p) => p.id === projectId) ? engine.ui.paths.project(projectId) : undefined;
}

const withParams = (base: string, params: Record<string, string>) =>
    `${base}${base.includes('?') ? '&' : '?'}${Object.entries(params).map(([k, v]) => `${k}=${encodeURIComponent(v)}`).join('&')}`;

const clip = (s: string | undefined, max = 200): string => {
    const v = (s ?? '').trim();
    return v.length > max ? `${v.slice(0, max - 1).trimEnd()}…` : v;
};

// Arming at import: unless the user turned the feature off, any mounted
// workspace surface starts watching once the browser has granted the
// permission (the store starts its stream for the first subscriber). A
// browser without the API, or one that has not granted or revoked the
// permission, simply never starts it.
if (notificationsEnabled()) startEngine();
