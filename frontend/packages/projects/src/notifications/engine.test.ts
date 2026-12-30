import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ProjectSummary, Thread, ThreadEvent } from '../client';

// The store, faked: the engine joins it like a page would, and reads the
// project list to name projects and build links.
const subscribers = new Set<(ev: unknown) => void>();
let rows: ProjectSummary[] = [];
vi.mock('../hooks/projectListStore', () => ({
    subscribeProjectList: (_onChange: unknown, onEvent: (ev: unknown) => void) => {
        subscribers.add(onEvent);
        return () => {
            subscribers.delete(onEvent);
        };
    },
    getProjectList: () => rows,
}));

// jsdom has no Notification API; this fake records what the engine would post.
class FakeNotification {
    static permission: NotificationPermission = 'default';
    static instances: FakeNotification[] = [];
    title: string;
    options: NotificationOptions;
    closed = false;
    onclick: (() => void) | null = null;
    constructor(title: string, options?: NotificationOptions) {
        this.title = title;
        this.options = options ?? {};
        FakeNotification.instances.push(this);
    }
    close() {
        this.closed = true;
    }
}
vi.stubGlobal('Notification', FakeNotification);

// The conversation read a coordinator reply notification makes.
let mainEvents: Partial<ThreadEvent>[] = [];
const getEvents = vi.fn(async () => ({ data: { events: mainEvents, more: false }, response: { ok: true } as Response }));
// The project read a click makes for a project the list does not have yet.
let served: Record<string, Partial<ProjectSummary>> = {};
const getProject = vi.fn(async (id: string) => served[id]
    ? { data: { project: served[id], threads: [] }, response: { ok: true } as Response }
    : { error: { error: 'not found' }, response: { ok: false, status: 404 } as Response });
vi.mock('../client', async (orig) => ({
    ...(await orig<typeof import('../client')>()),
    api: { GET: (path: string, opts: { params: { path: { id: string } } }) => (path === '/api/v1/projects/{id}' ? getProject(opts.params.path.id) : getEvents()) },
}));

const navigate = vi.fn();
const visible = (v: 'visible' | 'hidden') => Object.defineProperty(document, 'visibilityState', { value: v, configurable: true });
// jsdom has no window.focus; keep its "not implemented" noise out.
window.focus = () => undefined;
// jsdom's document is never focused; tests say when the window has it.
let focused = true;
document.hasFocus = () => focused;

import {
    classifyTransition,
    latestReply,
    noticeTitle,
    parseDecision,
    notificationsEnabled,
    notificationsPreferred,
    setNotificationUi,
    setNotificationsEnabled,
    summarize,
    syncNotifications,
    threadLocation,
    threadNotice,
} from './engine';

const project = (id: string, main: string): ProjectSummary =>
    ({ id, type: 'project', name: `Proj ${id}`, main_thread_id: main }) as unknown as ProjectSummary;
const folder = (id: string, path: string): ProjectSummary =>
    ({ id, type: 'folder', name: id, path }) as unknown as ProjectSummary;
const thread = (over: Partial<Thread>): Thread =>
    ({ id: 't1', project_id: 'p1', seq: 3, status: 'working', title: 'A thread', archived_at: undefined, ...over }) as unknown as Thread;
const event = (over: Partial<ThreadEvent>): ThreadEvent =>
    ({ id: 'e1', kind: 'decision', content: '', payload: '', thread_id: 'm1', ...over }) as unknown as ThreadEvent;

const emit = (ev: unknown) => subscribers.forEach((s) => s(ev));

beforeEach(() => {
    FakeNotification.permission = 'granted';
    FakeNotification.instances.length = 0;
    rows = [project('p1', 'm1'), folder('f1', '/tmp/w')];
    setNotificationUi({
        t: (key) => key,
        navigate,
        paths: { project: (id) => `/p/${id}`, folder: (p, host) => `/f?path=${p}${host ? `&host=${host}` : ''}` },
    });
    visible('visible');
    focused = true;
    setNotificationsEnabled(true);
});

afterEach(() => {
    setNotificationsEnabled(false);
    navigate.mockClear();
    getEvents.mockClear();
    getProject.mockClear();
    served = {};
    mainEvents = [];
});

const flush = () => new Promise((r) => setTimeout(r, 0));

describe('classifyTransition', () => {
    it('asks on arrival at waiting or failed, and on a turn that ends', () => {
        expect(classifyTransition('working', 'waiting')).toBe('waiting');
        expect(classifyTransition('failed', 'waiting')).toBe('waiting');
        expect(classifyTransition('working', 'failed')).toBe('failed');
        expect(classifyTransition('working', 'ready')).toBe('finished');
        expect(classifyTransition('waiting', 'idle')).toBe('finished');
    });

    it('stays quiet within a state, for leaves, and without a baseline', () => {
        expect(classifyTransition('waiting', 'waiting')).toBeNull();
        expect(classifyTransition('failed', 'failed')).toBeNull();
        expect(classifyTransition('ready', 'idle')).toBeNull();
        expect(classifyTransition('working', 'working')).toBeNull();
        expect(classifyTransition(undefined, 'waiting')).toBeNull();
    });
});

describe('parseDecision', () => {
    it('keeps a card until it is answered and survives a broken payload', () => {
        expect(parseDecision(event({ payload: '{"question":"Which DB?"}' }))).toEqual({ question: 'Which DB?' });
        expect(parseDecision(event({ payload: '{"question":"Which DB?","chosen":1}' }))).toBeNull();
        expect(parseDecision(event({ payload: '{"question":"Which DB?","custom":"neither"}' }))).toBeNull();
        expect(parseDecision(event({ payload: '{"question":"Which DB?","closed":"superseded"}' }))).toBeNull();
        expect(parseDecision(event({ payload: 'not json' }))).toBeNull();
        expect(parseDecision(event({ payload: undefined }))).toBeNull();
    });
});

describe('what a notification says', () => {
    const t = (key: string) => key;

    it('titles the project and the thread as #N title', () => {
        expect(noticeTitle('Proj', { seq: 4, title: 'Fix login' })).toBe('Proj · #4 Fix login');
        expect(noticeTitle('Proj', { seq: 0, title: 'A session' })).toBe('Proj · A session');
        expect(noticeTitle('Proj')).toBe('Proj');
        expect(noticeTitle(undefined, { seq: 2, title: 'Orphan' })).toBe('#2 Orphan');
    });

    it('summarizes Markdown to its first plain lines, clipped', () => {
        expect(summarize('## Done\n\n- **PR** opened: [#12](https://x/12)\n- tests `green`\n- more')).toBe('Done\nPR opened: #12\ntests green');
        expect(summarize('```go\n|---|---|\n')).toBe('');
        const long = summarize('x'.repeat(500));
        expect(long).toHaveLength(180);
        expect(long.endsWith('…')).toBe(true);
    });

    it('a finished turn speaks only with a new report, never as a bare "turn finished"', () => {
        expect(threadNotice('finished', { last_report: '' }, '', t)).toBeNull();
        expect(threadNotice('finished', { last_report: undefined }, undefined, t)).toBeNull();
        expect(threadNotice('finished', { last_report: 'Same' }, 'Same', t)).toBeNull();
        expect(threadNotice('finished', { last_report: 'PR #12 opened\ndetails' }, 'old', t)).toEqual({ kind: 'report', body: 'PR #12 opened\ndetails' });
    });

    it('waiting and failed carry their reason, the generic line only without one', () => {
        expect(threadNotice('waiting', { wait_reason: 'Which port?' }, '', t)).toEqual({ kind: 'waiting', body: 'Which port?' });
        expect(threadNotice('waiting', {}, '', t)).toEqual({ kind: 'waiting', body: 'notifications.waiting' });
        expect(threadNotice('failed', { wait_reason: 'Failed: exit 1' }, '', t)).toEqual({ kind: 'failed', body: 'Failed: exit 1' });
    });

    it('a coordinator reply is the conversation’s last word, not an older one', () => {
        const ev = (id: string, kind: string, content = 'x') => ({ id, kind, content }) as unknown as ThreadEvent;
        expect(latestReply([ev('1', 'user'), ev('2', 'assistant', 'Hi'), ev('3', 'tool_use'), ev('4', 'usage')])?.id).toBe('2');
        expect(latestReply([ev('1', 'assistant', 'old'), ev('2', 'thread_update')])).toBeNull();
        expect(latestReply([ev('1', 'assistant', '  ')])).toBeNull();
        expect(latestReply([])).toBeNull();
    });
});

describe('thread notifications', () => {
    it('baselines the first sight of a thread without notifying', () => {
        emit({ type: 'thread', project_id: 'p1', data: thread({ status: 'waiting', wait_reason: 'which port?' }) });
        expect(FakeNotification.instances).toHaveLength(0);
    });

    it('notifies waiting with the reason when the tab is hidden, and routes the click', () => {
        emit({ type: 'thread', project_id: 'p1', data: thread({}) });
        visible('hidden');
        emit({ type: 'thread', project_id: 'p1', data: thread({ status: 'waiting', wait_reason: 'Approve: rm -rf' }) });
        expect(FakeNotification.instances).toHaveLength(1);
        const n = FakeNotification.instances[0];
        expect(n.title).toBe('Proj p1 · #3 A thread');
        expect(n.options.body).toBe('Approve: rm -rf');
        expect(n.options.tag).toBe('tb-thread-t1');
        n.onclick?.();
        expect(navigate).toHaveBeenCalledWith('/p/p1?thread=t1');
    });

    it('a failed thread opens as a page', () => {
        emit({ type: 'thread', project_id: 'p1', data: thread({}) });
        visible('hidden');
        emit({ type: 'thread', project_id: 'p1', data: thread({ status: 'failed', wait_reason: 'Failed: no' }) });
        FakeNotification.instances[0].onclick?.();
        expect(navigate).toHaveBeenCalledWith('/p/p1?thread=t1');
    });

    it('a folder thread routes to the folder page with the session open', () => {
        emit({ type: 'thread', project_id: 'f1', data: thread({ id: 's1', project_id: 'f1' }) });
        visible('hidden');
        emit({ type: 'thread', project_id: 'f1', data: thread({ id: 's1', project_id: 'f1', status: 'waiting' }) });
        FakeNotification.instances[0].onclick?.();
        expect(navigate).toHaveBeenCalledWith('/f?path=/tmp/w&group=f1&session=s1');
    });

    it('the main thread routes to the project page itself', () => {
        emit({ type: 'thread', project_id: 'p1', data: thread({ id: 'm1' }) });
        visible('hidden');
        emit({ type: 'thread', project_id: 'p1', data: thread({ id: 'm1', status: 'waiting', wait_reason: 'why' }) });
        FakeNotification.instances[0].onclick?.();
        expect(navigate).toHaveBeenCalledWith('/p/p1');
    });

    it('a remote host\'s thread and session open on that host', () => {
        rows = [...rows, project('dev~p1', 'dev~m1'), folder('dev~f1', '/srv/w')];
        emit({ type: 'thread', project_id: 'dev~p1', data: thread({ id: 'dev~t1', project_id: 'dev~p1' }) });
        emit({ type: 'thread', project_id: 'dev~f1', data: thread({ id: 'dev~s1', project_id: 'dev~f1' }) });
        visible('hidden');
        emit({ type: 'thread', project_id: 'dev~p1', data: thread({ id: 'dev~t1', project_id: 'dev~p1', status: 'waiting' }) });
        emit({ type: 'thread', project_id: 'dev~f1', data: thread({ id: 'dev~s1', project_id: 'dev~f1', status: 'failed' }) });
        FakeNotification.instances[0].onclick?.();
        expect(navigate).toHaveBeenLastCalledWith('/p/dev~p1?thread=dev~t1');
        FakeNotification.instances[1].onclick?.();
        expect(navigate).toHaveBeenLastCalledWith('/f?path=/srv/w&host=dev&group=dev~f1&session=dev~s1');
    });

    // The list is not read again while the tab is hidden, so a project made
    // meanwhile (a new folder session, a project an IM chat or the coordinator
    // started, a host's newly chosen project) is missing from it at the click.
    it('a project the list does not have yet is read, and the click still opens its thread', async () => {
        served = { p2: project('p2', 'm2'), f2: folder('f2', '/tmp/new') };
        emit({ type: 'thread', project_id: 'p2', data: thread({ id: 't7', project_id: 'p2' }) });
        emit({ type: 'thread', project_id: 'f2', data: thread({ id: 's7', project_id: 'f2' }) });
        visible('hidden');
        emit({ type: 'thread', project_id: 'p2', data: thread({ id: 't7', project_id: 'p2', status: 'waiting' }) });
        emit({ type: 'thread', project_id: 'f2', data: thread({ id: 's7', project_id: 'f2', status: 'waiting' }) });
        expect(FakeNotification.instances).toHaveLength(2);
        FakeNotification.instances[0].onclick?.();
        await flush();
        expect(navigate).toHaveBeenLastCalledWith('/p/p2?thread=t7');
        FakeNotification.instances[1].onclick?.();
        await flush();
        expect(navigate).toHaveBeenLastCalledWith('/f?path=/tmp/new&group=f2&session=s7');
    });

    it('a project gone from the server opens nothing', async () => {
        emit({ type: 'thread', project_id: 'p9', data: thread({ id: 't9', project_id: 'p9' }) });
        visible('hidden');
        emit({ type: 'thread', project_id: 'p9', data: thread({ id: 't9', project_id: 'p9', status: 'failed' }) });
        FakeNotification.instances[0].onclick?.();
        await flush();
        expect(getProject).toHaveBeenCalledWith('p9');
        expect(navigate).not.toHaveBeenCalled();
    });

    it('a visible tab stays quiet but keeps baselining', () => {
        emit({ type: 'thread', project_id: 'p1', data: thread({}) });
        emit({ type: 'thread', project_id: 'p1', data: thread({ status: 'waiting', wait_reason: 'seen on screen' }) });
        expect(FakeNotification.instances).toHaveLength(0);
        // The same wait again changes nothing, so still quiet.
        emit({ type: 'thread', project_id: 'p1', data: thread({ status: 'waiting', wait_reason: 'seen on screen' }) });
        expect(FakeNotification.instances).toHaveLength(0);
        visible('hidden');
        emit({ type: 'thread', project_id: 'p1', data: thread({ status: 'failed', wait_reason: 'Failed: no' }) });
        expect(FakeNotification.instances).toHaveLength(1);
        expect(FakeNotification.instances[0].options.body).toBe('Failed: no');
    });

    it('a visible tab whose window lost focus still notifies', () => {
        emit({ type: 'thread', project_id: 'p1', data: thread({}) });
        focused = false;
        emit({ type: 'thread', project_id: 'p1', data: thread({ status: 'waiting', wait_reason: 'behind another window' }) });
        expect(FakeNotification.instances).toHaveLength(1);
    });

    it('a finished turn notifies its new report, and stays silent without one', () => {
        emit({ type: 'thread', project_id: 'p1', data: thread({ last_report: 'old report' }) });
        visible('hidden');
        // Ended with the same report as before: nothing new to read.
        emit({ type: 'thread', project_id: 'p1', data: thread({ status: 'idle', last_report: 'old report' }) });
        expect(FakeNotification.instances).toHaveLength(0);
        emit({ type: 'thread', project_id: 'p1', data: thread({ status: 'working', last_report: 'old report' }) });
        emit({ type: 'thread', project_id: 'p1', data: thread({ status: 'ready', last_report: '## Done\nPR #12 opened' }) });
        expect(FakeNotification.instances).toHaveLength(1);
        const n = FakeNotification.instances[0];
        expect(n.title).toBe('Proj p1 · #3 A thread');
        expect(n.options.body).toBe('Done\nPR #12 opened');
        n.onclick?.();
        expect(navigate).toHaveBeenCalledWith('/p/p1?thread=t1');
        // A thread that never reported ends silently too.
        emit({ type: 'thread', project_id: 'p1', data: thread({ id: 't2' }) });
        emit({ type: 'thread', project_id: 'p1', data: thread({ id: 't2', status: 'idle' }) });
        expect(FakeNotification.instances).toHaveLength(1);
    });

    it('a coordinator turn notifies its reply once, and nothing when it ended without one', async () => {
        emit({ type: 'thread', project_id: 'p1', data: thread({ id: 'm1', title: 'Main' }) });
        visible('hidden');
        mainEvents = [{ id: 'u1', kind: 'user', content: 'go' }, { id: 'a1', kind: 'assistant', content: 'Started #4 to fix the login.' }, { id: 'x', kind: 'usage' }];
        emit({ type: 'thread', project_id: 'p1', data: thread({ id: 'm1', title: 'Main', status: 'idle' }) });
        await flush();
        expect(FakeNotification.instances).toHaveLength(1);
        const n = FakeNotification.instances[0];
        expect(n.title).toBe('Proj p1');
        expect(n.options.body).toBe('Started #4 to fix the login.');
        n.onclick?.();
        expect(navigate).toHaveBeenCalledWith('/p/p1');
        // The next turn added no reply: the same one is not told again.
        emit({ type: 'thread', project_id: 'p1', data: thread({ id: 'm1', title: 'Main', status: 'working' }) });
        emit({ type: 'thread', project_id: 'p1', data: thread({ id: 'm1', title: 'Main', status: 'idle' }) });
        await flush();
        expect(FakeNotification.instances).toHaveLength(1);
        // A turn that ended on a thread's update without a word back is silent.
        mainEvents = [...mainEvents, { id: 'r1', kind: 'thread_update', content: '#4 finished' }];
        emit({ type: 'thread', project_id: 'p1', data: thread({ id: 'm1', title: 'Main', status: 'working' }) });
        emit({ type: 'thread', project_id: 'p1', data: thread({ id: 'm1', title: 'Main', status: 'idle' }) });
        await flush();
        expect(FakeNotification.instances).toHaveLength(1);
    });

    it('a coordinator reply read after the user came back stays silent', async () => {
        emit({ type: 'thread', project_id: 'p1', data: thread({ id: 'm1' }) });
        visible('hidden');
        mainEvents = [{ id: 'a1', kind: 'assistant', content: 'Done.' }];
        emit({ type: 'thread', project_id: 'p1', data: thread({ id: 'm1', status: 'idle' }) });
        visible('visible');
        await flush();
        expect(FakeNotification.instances).toHaveLength(0);
    });

    it('archived threads never notify', () => {
        emit({ type: 'thread', project_id: 'p1', data: thread({}) });
        visible('hidden');
        emit({ type: 'thread', project_id: 'p1', data: thread({ status: 'failed', archived_at: '2026-01-01T00:00:00Z' }) });
        expect(FakeNotification.instances).toHaveLength(0);
    });
});

describe('decision notifications', () => {
    it('names the project, asks the question, and closes when answered', () => {
        visible('hidden');
        emit({ type: 'thread_event', project_id: 'p1', data: event({ id: 'd1', payload: '{"question":"Which DB?"}' }) });
        expect(FakeNotification.instances).toHaveLength(1);
        const n = FakeNotification.instances[0];
        expect(n.title).toBe('Proj p1');
        expect(n.options.body).toBe('Which DB?');
        expect(n.options.tag).toBe('tb-decision-d1');
        emit({ type: 'thread_event', project_id: 'p1', data: event({ id: 'd1', payload: '{"question":"Which DB?","chosen":0}' }) });
        expect(n.closed).toBe(true);
    });

    it('names the thread a card is about', () => {
        visible('hidden');
        emit({ type: 'thread_event', project_id: 'p1', data: event({ id: 'd2', payload: '{"question":"Merge PR #12?","thread_seq":4,"thread_title":"Fix login"}' }) });
        expect(FakeNotification.instances[0].title).toBe('Proj p1 · #4 Fix login');
        expect(FakeNotification.instances[0].options.body).toBe('Merge PR #12?');
    });

    it('an already-answered card never notifies', () => {
        visible('hidden');
        emit({ type: 'thread_event', project_id: 'p1', data: event({ payload: '{"question":"Which DB?","chosen":2}' }) });
        expect(FakeNotification.instances).toHaveLength(0);
    });

    it('ignores every other transcript entry', () => {
        visible('hidden');
        emit({ type: 'thread_event', project_id: 'p1', data: event({ kind: 'approval', payload: '{"state":"pending"}' }) });
        emit({ type: 'thread_event', project_id: 'p1', data: event({ kind: 'tool_result' }) });
        expect(FakeNotification.instances).toHaveLength(0);
    });
});

describe('the project’s own switches', () => {
    const KINDS = ['coordinator', 'threads', 'needs_you', 'permissions', 'failures'] as const;
    type Kind = (typeof KINDS)[number];
    // The project row the engine reads: every kind on, except what off names.
    const configured = (off: Partial<Record<Kind, { browser?: boolean; im?: boolean }>> = {}) => {
        const notifications = Object.fromEntries(KINDS.map((kind) => [kind, { browser: true, im: true, ...off[kind] }]));
        rows = [{ ...project('p1', 'm1'), config: { notifications } } as unknown as ProjectSummary];
    };
    const arrive = (id: string, status: string, extra: Partial<Thread> = {}) =>
        emit({ type: 'thread', project_id: 'p1', data: thread({ id, status, ...extra }) });

    it('a kind off on the browser is not delivered; the same kind on IM only leaves the browser alone', () => {
        visible('hidden');
        configured({ failures: { browser: false } });
        arrive('t1', 'working'); arrive('t1', 'failed', { wait_reason: 'Failed: no' });
        expect(FakeNotification.instances).toHaveLength(0);

        configured({ failures: { im: false } });
        arrive('t2', 'working'); arrive('t2', 'failed', { wait_reason: 'Failed: no' });
        expect(FakeNotification.instances).toHaveLength(1);
    });

    it('a permission request is the permissions kind and a question needs_you', () => {
        visible('hidden');
        configured({ permissions: { browser: false } });
        arrive('t1', 'working'); arrive('t1', 'waiting', { wait_kind: 'approval', wait_reason: 'Approve: rm -rf' });
        expect(FakeNotification.instances).toHaveLength(0);

        configured({ needs_you: { browser: false } });
        arrive('t2', 'working'); arrive('t2', 'waiting', { wait_kind: 'ask', wait_reason: 'Which port?' });
        expect(FakeNotification.instances).toHaveLength(0);
        arrive('t3', 'working'); arrive('t3', 'waiting', { wait_kind: 'approval', wait_reason: 'Approve: rm -rf' });
        // permissions is still on.
        expect(FakeNotification.instances).toHaveLength(1);
    });

    it('a decision card is needs_you', () => {
        visible('hidden');
        configured({ needs_you: { browser: false } });
        emit({ type: 'thread_event', project_id: 'p1', data: event({ id: 'd1', payload: '{"question":"Which DB?"}' }) });
        expect(FakeNotification.instances).toHaveLength(0);
        configured({ permissions: { browser: false } });
        emit({ type: 'thread_event', project_id: 'p1', data: event({ id: 'd2', payload: '{"question":"Which DB?"}' }) });
        expect(FakeNotification.instances).toHaveLength(1);
    });

    it('turning the coordinator off skips the reply read entirely', async () => {
        visible('hidden');
        configured({ coordinator: { browser: false } });
        mainEvents = [{ id: 'a1', kind: 'assistant', content: 'Done.' }];
        arrive('m1', 'working'); arrive('m1', 'idle');
        await flush();
        expect(FakeNotification.instances).toHaveLength(0);
        expect(getEvents).not.toHaveBeenCalled();

        configured();
        arrive('m1', 'working'); arrive('m1', 'idle');
        await flush();
        expect(FakeNotification.instances).toHaveLength(1);
    });

    it('a change to the project’s switches applies to the next event, without a reload', () => {
        visible('hidden');
        arrive('t1', 'working'); arrive('t1', 'failed', { wait_reason: 'Failed: no' });
        expect(FakeNotification.instances).toHaveLength(1);
        configured({ failures: { browser: false } });
        arrive('t2', 'working'); arrive('t2', 'failed', { wait_reason: 'Failed: no' });
        expect(FakeNotification.instances).toHaveLength(1);
    });
});

describe('the switch', () => {
    it('off, nothing notifies even hidden', () => {
        visible('hidden');
        setNotificationsEnabled(false);
        FakeNotification.permission = 'granted';
        emit({ type: 'thread', project_id: 'p1', data: thread({ status: 'waiting', wait_reason: 'no' }) });
        expect(FakeNotification.instances).toHaveLength(0);
    });

    it('revoked permission turns it off silently', () => {
        FakeNotification.permission = 'denied';
        setNotificationsEnabled(true);
        visible('hidden');
        emit({ type: 'thread', project_id: 'p1', data: thread({ status: 'waiting', wait_reason: 'no' }) });
        expect(FakeNotification.instances).toHaveLength(0);
    });
});

describe('the default', () => {
    const paths = { project: (id: string) => `/p/${id}`, folder: (p?: string) => `/f?path=${p}` };

    it('is on until the user turns it off, and the browser permission is still asked for', () => {
        window.localStorage.removeItem('tingly-project.notifications');
        FakeNotification.permission = 'default';
        expect(notificationsPreferred()).toBe(true);
        expect(notificationsEnabled()).toBe(false);
        FakeNotification.permission = 'granted';
        expect(notificationsEnabled()).toBe(true);
        setNotificationsEnabled(false);
        expect(notificationsPreferred()).toBe(false);
        expect(notificationsEnabled()).toBe(false);
    });

    it('starts watching when the permission arrives from the browser settings', () => {
        FakeNotification.permission = 'default';
        setNotificationsEnabled(true);
        visible('hidden');
        expect(subscribers.size).toBe(0);
        FakeNotification.permission = 'granted';
        syncNotifications();
        expect(subscribers.size).toBe(1);
        emit({ type: 'thread', project_id: 'p1', data: thread({ status: 'working' }) });
        emit({ type: 'thread', project_id: 'p1', data: thread({ status: 'waiting', wait_reason: 'Approve?' }) });
        expect(FakeNotification.instances).toHaveLength(1);
        FakeNotification.permission = 'denied';
        syncNotifications();
        expect(subscribers.size).toBe(0);
    });

    it('does not start watching while the browser has not granted', () => {
        FakeNotification.permission = 'default';
        setNotificationsEnabled(true);
        expect(subscribers.size).toBe(0);
    });

    it('places a thread where its notification would open it', () => {
        expect(threadLocation(paths, project('p1', 'm1'), thread({ id: 't9' }))).toBe('/p/p1?thread=t9');
        expect(threadLocation(paths, project('p1', 'm1'), thread({ id: 'm1' }))).toBe('/p/p1');
        expect(threadLocation(paths, folder('f1', '/tmp/w'), thread({ id: 's1' }))).toBe('/f?path=/tmp/w&group=f1&session=s1');
    });
});


describe('in-page delivery', () => {
    const show = vi.fn<typeof import('@tingly/ui/utils/notify').notify.show>();
    const dismiss = vi.fn();
    const attach = (location = '/p/other') => setNotificationUi({
        t: (key) => key, navigate, location, toast: { show, dismiss },
        paths: { project: (id) => `/p/${id}`, folder: (p) => `/f?path=${p}` },
    });
    const send = (status: string, over: Partial<Thread> = {}) => {
        const data = thread({ status, ...over });
        emit({ type: 'thread', project_id: data.project_id, data });
    };
    const decision = (payload: string) => emit({ type: 'thread_event', project_id: 'p1', data: event({ payload }) });
    beforeEach(() => {
        show.mockClear();
        dismiss.mockClear();
        FakeNotification.permission = 'denied';
        attach();
        syncNotifications();
    });

    it('works without permission, baselines once and opens the other project’s thread', () => {
        send('working');
        send('waiting', { wait_reason: 'Which port?' });
        send('waiting');
        expect(show).toHaveBeenCalledTimes(1);
        const [, body, options] = show.mock.calls[0];
        expect(body).toContain('Which port?');
        expect(options?.title).toContain('Proj p1 · #3 A thread');
        options?.navigation?.onClick();
        expect(navigate).toHaveBeenCalledWith('/p/p1?thread=t1');
        expect(FakeNotification.instances).toHaveLength(0);
    });

    it('matches selected targets, not just the project or the raw URL', () => {
        attach('/p/p1?focus=files&thread=t1');
        send('working'); send('failed');
        expect(show).not.toHaveBeenCalled();
        send('working', { id: 't2' }); send('ready', { id: 't2', last_report: '## Shipped' });
        expect(show).toHaveBeenCalledTimes(1);
        expect(show.mock.calls[0][1]).toContain('Shipped');
        attach('/p/p1?thread=t2');
        expect(dismiss).toHaveBeenCalledWith('tb-thread-t2');
        attach('/f?session=s&path=%2Ftmp%2Fw');
        const folderThread = { project_id: 'f1', id: 's' };
        send('working', folderThread); send('failed', folderThread);
        expect(show).toHaveBeenCalledTimes(1);
    });

    it('withdraws an answered decision and does not replay across focus changes', () => {
        const payload = '{"question":"Merge?"}';
        decision(payload); decision(payload);
        expect(show).toHaveBeenCalledTimes(1);
        show.mock.calls[0][2]?.navigation?.onClick();
        expect(navigate).toHaveBeenCalledWith('/p/p1');
        FakeNotification.permission = 'granted';
        visible('hidden'); decision(payload);
        expect(FakeNotification.instances).toHaveLength(0);
        decision('{"chosen":0}');
        expect(dismiss).toHaveBeenCalledWith('tb-decision-e1');
    });

    it('keeps a decision silent in its related thread and closes a toast on blur', () => {
        attach('/p/p1?thread=t1');
        decision('{"thread_id":"t1","question":"Merge?"}');
        expect(show).not.toHaveBeenCalled();
        send('working', { id: 't2' }); send('failed', { id: 't2' });
        window.dispatchEvent(new Event('blur'));
        expect(dismiss).toHaveBeenCalledWith('tb-thread-t2');
    });

    it('keeps the three newest workspace notifications across different threads', () => {
        for (const id of ['a', 'b', 'c', 'd']) {
            send('working', { id }); send('waiting', { id });
        }
        expect(dismiss.mock.calls).toEqual([['tb-thread-a']]);
    });

    it('does not navigate after archive or project removal', async () => {
        send('working'); send('waiting');
        send('waiting', { archived_at: '2026-01-01' });
        show.mock.calls[0][2]?.navigation?.onClick();
        decision('{"question":"Merge?"}');
        rows = [];
        show.mock.calls[1][2]?.navigation?.onClick();
        await flush();
        expect(navigate).not.toHaveBeenCalled();
    });

    it('respects opt-out and never mirrors a background ping', () => {
        FakeNotification.permission = 'granted';
        send('working'); visible('hidden'); send('failed');
        visible('visible'); send('failed');
        expect(FakeNotification.instances).toHaveLength(1);
        setNotificationsEnabled(false);
        send('working'); send('waiting');
        expect(show).not.toHaveBeenCalled();
    });

    it('drops stale coordinator reads and delivers a new reply only once', async () => {
        const finish = () => { send('working', { id: 'm1' }); send('idle', { id: 'm1' }); };
        mainEvents = [{ id: 'a1', kind: 'assistant', content: 'Done.' }];
        finish(); visible('hidden'); await flush();
        expect(show).not.toHaveBeenCalled();
        visible('visible');
        mainEvents = [{ id: 'a2', kind: 'assistant', content: 'Next.' }];
        finish(); await flush(); finish(); await flush();
        expect(show).toHaveBeenCalledTimes(1);
        expect(show.mock.calls[0][1]).toContain('Next.');
    });
});
