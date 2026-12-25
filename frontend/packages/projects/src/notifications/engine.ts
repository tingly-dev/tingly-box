// One workspace stream and one target per event. A watched page uses the
// shared toast stack; only background delivery needs browser permission.
// The triggers ride the one all-projects event stream every mounted
// workspace surface already keeps alive (projectListStore): a thread whose
// status moved to `waiting` (a question, an approval, a report that needs
// input) or `failed`, a turn that ended with a new report, a coordinator turn
// that ended with a reply, and the coordinator's decision cards (the one
// transcript entry the stream forwards — see the Projects hub). A turn that
// ended with nothing new to read stays silent: "the turn finished" alone is
// not worth a ping.
//
// Every notification names its place (project · #N thread) in the title and
// says what is there in the body: the question, the failure, the first lines
// of the report or reply.
import type { notify } from '@tingly/ui/utils/notify';
import { api, isFolder, unwrap, type ProjectSummary, type Thread, type ThreadEvent } from '../client';
import { getProjectList as listRows, subscribeProjectList } from '../hooks/projectListStore';
import type { ProjectEvent } from '../hooks/useProjectEvents';
import { isOpenDecision, parsePayload, type DecisionPayload } from '../components/project/conversation/decision';
import { readLocal, writeLocal } from '../utils/storage';
import { paneLocation } from '../utils/splitView';
import { notificationPermission, showBrowserNotification, type BrowserNotification } from './browser';
import { backgroundHeaders, hostOf } from '../utils/hosts';

export const NOTIFICATIONS_SETTING = 'notifications';

/** What a thread's status change asks of the user. */
export type ThreadAttention = 'waiting' | 'failed' | 'finished';

/** The kinds a project can switch on its own settings page (the server's
 * db.NotificationKind). A project config that predates the section reads as
 * every kind on. */
export type NotificationKind = 'coordinator' | 'threads' | 'needs_you' | 'permissions' | 'failures';

/** Whether a project wants a kind on a channel. The project row comes from the
 * live list, so switching a channel off applies to the next event without a
 * reload; a project that is not in the list (removed) or carries no config (an
 * older server) is told everything. */
export function projectNotifies(projectId: string, kind: NotificationKind, channel: 'browser' | 'im'): boolean {
    const project = listRows()?.find((p) => p.id === projectId);
    return project?.config?.notifications?.[kind]?.[channel] !== false;
}

/** The notification kind a thread's status asks about: an approval is a
 * permission request, any other wait a question or a card that needs the user. */
export function attentionKind(attention: ThreadAttention, waitKind?: string): NotificationKind {
    if (attention === 'failed') return 'failures';
    if (attention === 'waiting') return waitKind === 'approval' ? 'permissions' : 'needs_you';
    return 'threads';
}

export interface NotificationUi {
    /** The workspace's strings, in the host's language. */
    t: (key: string, values?: Record<string, unknown>) => string;
    navigate: (to: string) => void;
    location?: string;
    toast?: Pick<typeof notify, 'show' | 'dismiss'>;
    /** Where the workspace pages live in the host's router. */
    paths: { project: (id: string) => string; folder: (path?: string, host?: string) => string };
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
    decisions: Map<string, BrowserNotification | null>;
    // Only live in-page targets, for withdrawal when opened or invalidated.
    active: Map<string, Target>;
}

const engine: Engine = { ui: null, stop: null, status: new Map(), reports: new Map(), replies: new Map(), decisions: new Map(), active: new Map() };

/** The user's choice for both channels. Browser permission is separate. */
export function notificationsPreferred(): boolean {
    return readLocal(NOTIFICATIONS_SETTING) !== '0';
}

/** Whether the browser channel is available. */
export function notificationsEnabled(): boolean {
    return notificationsPreferred() && notificationPermission() === 'granted';
}

/** Starts or stops the engine to match the preference and the permission now
 * (the permission may have changed in the browser's own settings). */
export function syncNotifications(): void {
    if (engine.ui && notificationsPreferred() && (engine.ui.toast || notificationsEnabled())) startEngine();
    else stopEngine();
}

/** Remembers the user's choice and starts or stops the engine to match. */
export function setNotificationsEnabled(on: boolean): void {
    writeLocal(NOTIFICATIONS_SETTING, on ? '1' : '0');
    syncNotifications();
}

/** The engine does not speak without the workspace's strings and routes; the
 * bridge every mounted surface renders provides them. */
export function setNotificationUi(ui: NotificationUi): void {
    engine.ui = ui;
    if (!engine.stop) syncNotifications();
    prune();
}

function startEngine(): void {
    if (engine.stop) return;
    engine.status = new Map();
    engine.reports = new Map();
    engine.replies = new Map();
    engine.stop = subscribeProjectList(prune, onProjectEvent);
    document.addEventListener('visibilitychange', prune);
    window.addEventListener('blur', clearActive);
}

function stopEngine(): void {
    if (!engine.stop) return;
    engine.stop();
    engine.stop = null;
    document.removeEventListener('visibilitychange', prune);
    window.removeEventListener('blur', clearActive);
    clearActive();
    for (const n of engine.decisions.values()) n?.close();
    engine.decisions.clear();
}

export function detachNotificationUi(): void {
    stopEngine();
    engine.ui = null;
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
    threadId?: string;
    threadSeq?: number;
    threadTitle?: string;
}

/** The pending decision in a decision card's payload, if it still is one: not
 * picked, not answered in the user's own words, not closed. */
export function parseDecision(ev: ThreadEvent): PendingDecision | null {
    const d = parsePayload<DecisionPayload>(ev.payload);
    if (!d || !isOpenDecision(d)) return null;
    return { question: d.question ?? '', threadId: d.thread_id, threadSeq: d.thread_seq, threadTitle: d.thread_title };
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
    if (!notificationsPreferred()) return;
    if (ev.type === 'thread') onThread(ev.data as Thread);
    else if (ev.type === 'thread_event') onThreadEvent(ev.data as ThreadEvent, ev.project_id);
};

function onThread(thread: Thread): void {
    if (!thread?.id || !thread.project_id) return;
    const tag = `tb-thread-${thread.id}`;
    if (thread.archived_at) {
        engine.status.delete(thread.id);
        engine.reports.delete(thread.id);
        withdraw(tag);
        return;
    }
    const prev = engine.status.get(thread.id);
    const prevReport = engine.reports.get(thread.id);
    engine.status.set(thread.id, thread.status);
    engine.reports.set(thread.id, thread.last_report ?? '');
    if (prev !== thread.status) withdraw(tag);
    const attention = classifyTransition(prev, thread.status);
    if (!attention) return;
    const target = { projectId: thread.project_id, threadId: thread.id };
    if (!eligible(target)) return;
    const t = engine.ui?.t ?? ((key: string) => key);
    const project = listRows()?.find((p) => p.id === thread.project_id);
    const main = project?.main_thread_id === thread.id;
    const title = noticeTitle(project?.name, main ? undefined : thread) || thread.title;
    if (attention === 'finished' && main) {
        // The coordinator's turn ended: its reply is the news, read from the conversation.
        void notifyReply(target, title, thread.status);
        return;
    }
    const notice = threadNotice(attention, thread, prevReport, t);
    if (notice) deliver(target, tag, title, notice.body, notice.kind, attentionKind(attention, thread.wait_kind));
}

/** Notifies the coordinator's reply that ended its turn, once; silent when the
 * turn ended without one or the conversation cannot be read. */
async function notifyReply(target: Target & { threadId: string }, title: string, status: string): Promise<void> {
    const { threadId } = target;
    if (!projectNotifies(target.projectId, 'coordinator', 'browser')) return;
    const watched = pageIsWatched();
    const replies = engine.replies;
    let events: ThreadEvent[];
    try {
        events = (await unwrap(api.GET('/api/v1/projects/threads/{id}/events', { headers: backgroundHeaders(threadId), params: { path: { id: threadId }, query: { limit: 20, clip: true } } }))).events ?? [];
    } catch {
        return;
    }
    if (!engine.stop || engine.replies !== replies || engine.status.get(threadId) !== status) return;
    const reply = latestReply(events);
    if (!reply || engine.replies.get(threadId) === reply.id) return;
    engine.replies.set(threadId, reply.id);
    // The user may have come back while the read was out.
    if (watched !== pageIsWatched() || !eligible(target)) return;
    const body = summarize(reply.content);
    if (body) deliver(target, `tb-thread-${threadId}`, title, body, 'reply', 'coordinator');
}

function onThreadEvent(event: ThreadEvent, projectId: string): void {
    if (event?.kind !== 'decision' || !event.id || !projectId) return;
    const tag = `tb-decision-${event.id}`;
    const decision = parseDecision(event);
    if (!decision) {
        // The user picked (or the card went away): its ping no longer matters.
        engine.decisions.get(event.id)?.close();
        engine.decisions.delete(event.id);
        withdraw(tag);
        return;
    }
    if (engine.decisions.has(event.id)) return;
    // Record even silent/closed-by-user pings: replay after focus change is not news.
    engine.decisions.set(event.id, null);
    const target: Target = { projectId, about: decision.threadId };
    if (!eligible(target)) return;
    const t = engine.ui?.t ?? ((key: string) => key);
    const project = listRows()?.find((p) => p.id === projectId);
    const about = decision.threadTitle ? { seq: decision.threadSeq, title: decision.threadTitle } : undefined;
    const title = noticeTitle(project?.name || t('nav.projects'), about);
    const body = decision.question || summarize(event.content) || t('notifications.decision');
    const n = deliver(target, tag, title, body, 'decision', 'needs_you');
    if (n) engine.decisions.set(event.id, n);
}

/** Whether the user is looking at this page: the tab is showing and its window
 * has focus. A visible tab in a window behind another app is not being watched. */
export function pageIsWatched(): boolean {
    return document.visibilityState === 'visible' && document.hasFocus();
}

interface Target {
    projectId: string;
    threadId?: string;
    /** A decision also appears inside the thread it concerns. */
    about?: string;
}

/** What `threadLocation` needs of a project: a list row or a project read. */
type Place = Pick<ProjectSummary, 'id' | 'type' | 'path' | 'main_thread_id'>;

/** A target's place, from the project list. `project` overrides the list's row. */
function destination({ projectId, threadId }: Target, project: Place | undefined = listRows()?.find(p => p.id === projectId)): string | undefined {
    const paths = engine.ui?.paths;
    if (!paths) return;
    if (!project && listRows()) return; // Not in the list: see resolveDestination.
    if (!threadId) return paths.project(projectId);
    if (!engine.status.has(threadId)) return; // Archived.
    return project ? threadLocation(paths, project, { id: threadId })
        : withParams(paths.project(projectId), { thread: threadId });
}

/**
 * A target's place when the project list does not have its project. The list
 * is not read again while the tab is hidden (projectListStore), which is when
 * a browser notification fires: a project made meanwhile — a new folder
 * session, a project an IM chat or the coordinator started, a host's newly
 * chosen project — is missing from it at the click. Ask the server for it; a
 * project it no longer has (removed) opens nothing. Before the list's first
 * read, an unreachable server falls back to taking it for a project.
 */
async function resolveDestination(target: Target): Promise<string | undefined> {
    try {
        const { project } = await unwrap(api.GET('/api/v1/projects/{id}', { params: { path: { id: target.projectId } } }));
        return project.archived_at ? undefined : destination(target, project);
    } catch {
        return listRows() ? undefined : destination(target);
    }
}

/** Takes the user to a target, unless they are there already. */
function openTarget(target: Target): void {
    const go = (to: string | undefined) => {
        if (to && !viewing(target, to)) engine.ui?.navigate(to);
    };
    if (listRows()?.some(p => p.id === target.projectId)) go(destination(target));
    else void resolveDestination(target).then(go);
}

function viewing(target: Target, to: string): boolean {
    const location = engine.ui?.location;
    if (!location || !engine.ui) return false;
    // With two projects shown, a target in the bottom pane is checked against that pane.
    const here = new URL(paneLocation(location, to, engine.ui.paths.project), window.location.origin);
    const there = new URL(to, window.location.origin);
    if (here.pathname !== there.pathname) return false;
    const selected = here.searchParams.get('thread');
    if (target.about && selected === target.about) return true;
    // Ignore unrelated parameters (focus, task, etc.), order and encoding.
    return ['thread', 'session', 'path'].every(key => here.searchParams.get(key) === there.searchParams.get(key));
}

function eligible(target: Target): boolean {
    if (!notificationsPreferred()) return false;
    if (!pageIsWatched()) return notificationPermission() === 'granted';
    return shouldShowToast(target);
}

function shouldShowToast(target: Target): boolean {
    const to = destination(target);
    return !!engine.ui?.toast && !!to && !viewing(target, to);
}

function withdraw(tag: string): void {
    if (engine.active.delete(tag)) engine.ui?.toast?.dismiss(tag);
}

function clearActive(): void {
    engine.active.forEach((_, tag) => withdraw(tag));
}

function prune(): void {
    if (!engine.active.size) return;
    if (!pageIsWatched() || !notificationsPreferred()) return clearActive();
    for (const [tag, target] of engine.active) {
        if (!shouldShowToast(target)) withdraw(tag);
    }
}

function deliver(target: Target, tag: string, title: string, body: string, kind: ThreadNotice['kind'] | 'reply' | 'decision', notice: NotificationKind): BrowserNotification | null {
    // The project's own switch, checked at delivery: a kind it turned off is
    // not shown, and one turned off a moment ago is already off here.
    if (!projectNotifies(target.projectId, notice, 'browser')) return null;
    const open = () => openTarget(target);
    const ui = engine.ui;
    if (pageIsWatched() && ui?.toast) {
        const reason = ui.t(`notifications.${kind}`);
        engine.active.set(tag, target);
        // Keep room for the conversation on small screens.
        if (engine.active.size > 3) withdraw(engine.active.keys().next().value!);
        ui.toast.show(kind === 'failed' || kind === 'waiting' || kind === 'decision' ? 'warning' : 'info',
            reason === body ? reason : `${reason} · ${clip(body)}`, {
                title: clip(title) || ui.t('nav.projects'), key: tag, duration: 9000,
                navigation: {
                    label: ui.t('notifications.open'), closeLabel: ui.t('common.close'),
                    onClick: open,
                    onDismiss: () => { if (engine.active.get(tag) === target) engine.active.delete(tag); },
                },
            });
        return null;
    }
    const n = showBrowserNotification(clip(title) || 'Tingly Box', { body: clip(body), tag, renotify: true });
    if (!n) return null;
    n.onclick = () => {
        open();
        window.focus();
        n.close();
    };
    return n;
}

/** The place of a thread in the host's router; the home's recent rows open threads the same way. */
export function threadLocation(paths: NotificationUi['paths'], project: Place, thread: Pick<Thread, 'id'>): string {
    if (isFolder(project)) return withParams(paths.folder(project.path, hostOf(project.id)), { group: project.id, session: thread.id });
    if (thread.id === project.main_thread_id) return paths.project(project.id);
    return withParams(paths.project(project.id), { thread: thread.id });
}

const withParams = (base: string, params: Record<string, string>) =>
    `${base}${base.includes('?') ? '&' : '?'}${Object.entries(params).map(([k, v]) => `${k}=${encodeURIComponent(v)}`).join('&')}`;

const clip = (s: string | undefined, max = 200): string => {
    const v = (s ?? '').trim();
    return v.length > max ? `${v.slice(0, max - 1).trimEnd()}…` : v;
};
