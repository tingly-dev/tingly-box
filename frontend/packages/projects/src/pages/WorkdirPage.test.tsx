import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { resetPermissionModes } from '../components/workdir/PermissionModeSelect';
import { ProjectsHostProvider, type ProjectsHost } from '../host/ProjectsHost';
import { forgetTranscripts } from '../hooks/useTranscript';
import WorkdirPage from './WorkdirPage';

type Frame = { type: string; data: unknown };
const m = vi.hoisted(() => ({
    get: vi.fn(), archive: vi.fn(), post: vi.fn(), put: vi.fn(), folders: [] as unknown[], reload: vi.fn(),
    // The two streams, split the way the real hub splits them.
    listCb: null as null | ((ev: Frame) => void),
    projectUrls: [] as string[],
    projectCb: null as null | ((ev: Frame) => void),
}));
vi.mock('react-i18next', () => ({
    useTranslation: () => ({ t: (key: string, o?: Record<string, unknown>) => (o ? `${key} ${JSON.stringify(o)}` : key), i18n: { language: 'en' } }),
}));
vi.mock('../client', async (actual) => ({ ...(await actual<typeof import('../client')>()), api: { GET: m.get, PATCH: m.archive, POST: m.post, PUT: m.put } }));
vi.mock('../hooks/useProjectList', () => ({
    useProjectList: (_on: boolean, onEvent: (ev: Frame) => void) => {
        m.listCb = onEvent;
        return { folders: m.folders, all: m.folders, projects: [], waiting: 0, reload: m.reload };
    },
}));
vi.mock('../hooks/useProjectEvents', () => ({
    useProjectEvents: (id: string, onEvent: (ev: Frame) => void) => {
        m.projectCb = id ? onEvent : null;
        if (id && !m.projectUrls.includes(id)) m.projectUrls.push(id);
    },
}));

const folder = (working: number, waiting: number) => ({
    id: 'f1', name: 'app', path: '/home/me/app', type: 'folder', starred: false,
    threads: { working, waiting, ready: 0, idle: 0, resolved: 0 },
});
const host: ProjectsHost = { paths: { list: '/p', project: (id) => `/p/${id}`, folder: () => '/f' } };

const show = (entry = '/?path=%2Fhome%2Fme%2Fapp') => render(
    <MemoryRouter initialEntries={[entry]}><ProjectsHostProvider host={host}><WorkdirPage /></ProjectsHostProvider></MemoryRouter>,
);

beforeEach(() => {
    m.get.mockImplementation(async (url: string) => ({
        data: url.endsWith('permission-modes') ? { modes: [] } : { threads: [] },
        response: new Response(),
    }));
    m.archive.mockResolvedValue({ data: {}, response: new Response() });
});
afterEach(() => {
    resetPermissionModes();
    cleanup();
    forgetTranscripts();
    for (const f of [m.get, m.archive, m.post, m.put, m.reload]) f.mockReset();
});

describe('WorkdirPage removing a folder', () => {
    it('asks first, counting the sessions it would stop', async () => {
        m.folders = [folder(1, 1)];
        show();
        fireEvent.click(await screen.findByRole('button', { name: 'workdir.actions' }));
        fireEvent.click(screen.getByRole('menuitem', { name: 'workdir.remove' }));
        expect(await screen.findByText(/workdir\.removeRunning.*"count":2/)).toBeInTheDocument();
        expect(m.archive).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', { name: 'workdir.removeConfirm' }));
        await waitFor(() => expect(m.archive).toHaveBeenCalledTimes(1));
        // Removing a folder archives it; a folder is never deleted.
        expect(m.archive.mock.calls[0][1]).toMatchObject({ body: { archived: true } });
    });

    it('removes at once when nothing is running', async () => {
        m.folders = [folder(0, 0)];
        show();
        fireEvent.click(await screen.findByRole('button', { name: 'workdir.actions' }));
        fireEvent.click(screen.getByRole('menuitem', { name: 'workdir.remove' }));
        await waitFor(() => expect(m.archive).toHaveBeenCalledTimes(1));
        expect(screen.queryByText(/workdir\.removeRunning/)).not.toBeInTheDocument();
    });

    it('keeps the + (attach) disabled in the new-session prompt until a folder is chosen', async () => {
        m.folders = [];
        show('/');
        expect(await screen.findByRole('button', { name: 'composer.add' })).toBeDisabled();
    });
});

describe('WorkdirPage groups of one folder', () => {
    const two = () => [
        { ...folder(0, 0), created_at: '2026-01-01T00:00:00Z' },
        { ...folder(0, 0), id: 'f2', name: 'app (2)', created_at: '2026-02-01T00:00:00Z' },
    ];

    it('shows the group the URL names and lists only its sessions', async () => {
        m.folders = two();
        show('/?path=%2Fhome%2Fme%2Fapp&group=f2');
        expect(await screen.findByRole('heading', { name: 'app (2)' })).toBeInTheDocument();
        await waitFor(() => expect(m.get).toHaveBeenCalledWith('/api/v1/projects/{id}/threads', { params: { path: { id: 'f2' } } }));
        expect(m.get).not.toHaveBeenCalledWith('/api/v1/projects/{id}/threads', { params: { path: { id: 'f1' } } });
    });

    it('does not expose a sibling while a newly created group is loading', async () => {
        m.folders = [two()[0]];
        show('/?path=%2Fhome%2Fme%2Fapp&group=f2&new=1');
        await act(async () => {});
        expect(m.get).not.toHaveBeenCalledWith('/api/v1/projects/{id}/threads', { params: { path: { id: 'f1' } } });
    });

    it('renames the open group', async () => {
        m.folders = two();
        show('/?path=%2Fhome%2Fme%2Fapp&group=f2');
        fireEvent.click(await screen.findByRole('button', { name: 'workdir.actions' }));
        fireEvent.click(screen.getByRole('menuitem', { name: 'common.rename' }));
        const box = await screen.findByRole('textbox', { name: 'workdir.groupName' });
        expect(box).toHaveValue('app (2)');
        fireEvent.keyDown(box, { key: 'Enter', isComposing: true });
        expect(m.archive).not.toHaveBeenCalled();
        fireEvent.change(box, { target: { value: 'review' } });
        fireEvent.click(screen.getByRole('button', { name: 'common.save' }));
        await waitFor(() => expect(m.archive).toHaveBeenCalledWith('/api/v1/projects/{id}', { params: { path: { id: 'f2' } }, body: { name: 'review' } }));
    });

    it('removes only the open group', async () => {
        m.folders = two();
        show('/?path=%2Fhome%2Fme%2Fapp&group=f2');
        fireEvent.click(await screen.findByRole('button', { name: 'workdir.actions' }));
        fireEvent.click(screen.getByRole('menuitem', { name: 'workdir.remove' }));
        await waitFor(() => expect(m.archive).toHaveBeenCalledTimes(1));
        expect(m.archive.mock.calls[0][1]).toMatchObject({ params: { path: { id: 'f2' } }, body: { archived: true } });
    });
});

describe('WorkdirPage live transcript', () => {
    const thread = { id: 't1', project_id: 'f1', title: 'fix it', status: 'working', updated_at: '2026-10-01T00:00:00Z' };
    const entry = (id: string, content: string) => ({ id, kind: 'user', content, thread_id: 't1', created_at: '2026-10-01T00:00:00Z' });

    beforeEach(() => {
        m.listCb = null;
        m.projectCb = null;
        m.projectUrls = [];
        m.folders = [folder(1, 0)];
        m.get.mockImplementation(async (url: string) => {
            const data = url.endsWith('permission-modes') ? { modes: [] }
                : url === '/api/v1/projects/threads/{id}' ? { thread, background_tasks: [], running: true }
                    : url === '/api/v1/projects/threads/{id}/events' ? { events: [] }
                        : { threads: [thread] };
            return { data, response: new Response() };
        });
    });

    it('starts a new session from the more menu', async () => {
        show('/?path=%2Fhome%2Fme%2Fapp&session=t1');
        expect(await screen.findByPlaceholderText('session.queuePlaceholder')).toBeInTheDocument();
        expect(screen.queryByRole('button', { name: 'session.new' })).not.toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', { name: 'workdir.actions' }));
        fireEvent.click(screen.getByRole('menuitem', { name: 'session.new' }));
        expect(await screen.findByPlaceholderText('session.promptPlaceholder')).toBeInTheDocument();
    });

    it('saves thread permissions before continuing and never sends while that save is pending', async () => {
        let finish!: (value: unknown) => void;
        m.put.mockReturnValue(new Promise((r) => { finish = r; }));
        m.post.mockResolvedValue({ data: thread, response: new Response() });
        const oldGet = m.get.getMockImplementation()!;
        m.get.mockImplementation((url: string, options: unknown) => url.endsWith('permission-modes')
            ? Promise.resolve({ data: { modes: ['plan', 'bypassPermissions'] }, response: new Response() }) : oldGet(url, options));
        show('/?path=%2Fhome%2Fme%2Fapp&session=t1');
        const permissions = await screen.findByRole('combobox', { name: 'threadSettings.permissions' });
        const input = screen.getByPlaceholderText('session.queuePlaceholder');
        fireEvent.change(input, { target: { value: 'continue' } });
        fireEvent.mouseDown(permissions);
        const never = await screen.findByRole('option', { name: /session.mode.bypassPermissions/ });
        // Plan stays the server's: a thread is offered ask, auto and never ask.
        expect(screen.queryByRole('option', { name: /session.mode.plan/ })).not.toBeInTheDocument();
        fireEvent.click(never);
        expect(m.put).toHaveBeenCalledWith('/api/v1/projects/threads/{id}/permission-mode', { params: { path: { id: 't1' } }, body: { permission_mode: 'bypassPermissions' } });
        fireEvent.keyDown(input, { key: 'Enter' });
        expect(m.post).not.toHaveBeenCalled();
        expect(input).toHaveValue('continue');
        await act(async () => finish({ data: { ...thread, permission_mode: 'bypassPermissions' }, response: new Response() }));
        fireEvent.keyDown(input, { key: 'Enter', altKey: true });
        await waitFor(() => expect(m.post).toHaveBeenCalledWith('/api/v1/projects/threads/{id}/messages', { params: { path: { id: 't1' } }, body: { content: 'continue', attachments: [], mode: 'next_turn' } }));
    });

    it('can force restart a session from its menu while a turn is running', async () => {
        m.post.mockResolvedValue({ data: { ...thread, status: 'idle' }, response: new Response() });
        show('/?path=%2Fhome%2Fme%2Fapp&session=t1');
        fireEvent.click(await screen.findByRole('button', { name: 'common.more' }));
        fireEvent.click(await screen.findByRole('menuitem', { name: 'session.restart' }));
        expect(m.post).not.toHaveBeenCalled();
        fireEvent.click(await screen.findByRole('button', { name: 'session.restart' }));
        await waitFor(() => expect(m.post).toHaveBeenCalledWith('/api/v1/projects/threads/{id}/restart', { params: { path: { id: 't1' } } }));
    });

    it('offers force restart when a tool approval reply fails', async () => {
        m.post.mockResolvedValue({ error: { error: 'no pending request with that id' }, response: new Response(null, { status: 409 }) });
        show('/?path=%2Fhome%2Fme%2Fapp&session=t1');
        await waitFor(() => expect(m.projectCb).not.toBeNull());
        act(() => m.projectCb?.({
            type: 'thread_event',
            data: { ...entry('approval', 'Approve tool'), kind: 'approval', payload: '{"request_id":"stuck","tool":"mcp__example__request_permission","state":"pending"}' },
        }));
        fireEvent.click(await screen.findByRole('button', { name: /^projects.transcript.approve / }));
        fireEvent.click(await screen.findByRole('button', { name: 'session.restart' }));
        expect(await screen.findByRole('dialog', { name: 'session.restartConfirm' })).toBeInTheDocument();
        expect(m.post).toHaveBeenCalledTimes(1);
    });

    // The real hub sends thread_event only on /projects/{id}/events; the
    // all-projects stream (useProjectList) carries thread / project frames.
    it('takes transcript entries from the open folder\'s own stream, not the all-projects one', async () => {
        show('/?path=%2Fhome%2Fme%2Fapp&session=t1');
        await waitFor(() => expect(m.projectCb).not.toBeNull());
        expect(m.projectUrls).toEqual(['f1']);

        // Not delivered by the all-projects stream (and if it were, it is not this page's source).
        act(() => m.listCb?.({ type: 'thread_event', data: entry('e0', 'from the list stream') }));
        expect(screen.queryByText('from the list stream')).not.toBeInTheDocument();

        act(() => m.projectCb?.({ type: 'thread_event', data: entry('e1', 'live hello') }));
        expect(await screen.findByText('live hello')).toBeInTheDocument();
    });
    it('takes the live background tasks from the session\'s frame, reading nothing', async () => {
        show('/?path=%2Fhome%2Fme%2Fapp&session=t1');
        await waitFor(() => expect(m.projectCb).not.toBeNull());
        const calls = (url: string) => m.get.mock.calls.filter(([u]) => u === url).length;
        await waitFor(() => expect(calls('/api/v1/projects/threads/{id}/events')).toBe(1));
        const thread0 = calls('/api/v1/projects/threads/{id}');

        act(() => m.projectCb?.({ type: 'thread_event', data: { ...entry('e2', ''), kind: 'task', payload: '{"event":"background_tasks_changed"}' } }));
        expect(calls('/api/v1/projects/threads/{id}')).toBe(thread0);
        expect(calls('/api/v1/projects/threads/{id}/events')).toBe(1);
    });
});

describe('folder session archive', () => {
    it('offers restore for an archived resolved session', async () => {
        m.folders = [folder(0, 0)];
        const archived = { id: 't1', project_id: 'f1', title: 'old session', status: 'resolved', archived_at: '2026-10-01T00:00:00Z', updated_at: '2026-10-01T00:00:00Z' };
        m.get.mockImplementation(async (url: string) => ({
            data: url.endsWith('permission-modes') ? { modes: [] }
                : url === '/api/v1/projects/threads/{id}' ? { thread: archived, background_tasks: [], running: false }
                    : url === '/api/v1/projects/threads/{id}/events' ? { events: [] } : { threads: [archived] },
            response: new Response(),
        }));
        m.post.mockResolvedValue({ data: { ...archived, archived_at: undefined }, response: new Response() });
        show('/?path=%2Fhome%2Fme%2Fapp&session=t1');
        expect(await screen.findByText('session.closed.archived')).toBeInTheDocument();
        expect(screen.queryByRole('textbox')).not.toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', { name: 'common.more' }));
        expect(screen.queryByRole('menuitem', { name: 'session.reopen' })).not.toBeInTheDocument();
        fireEvent.click(screen.getByRole('menuitem', { name: 'session.restore' }));
        await waitFor(() => expect(m.post).toHaveBeenCalledWith('/api/v1/projects/threads/{id}/restore', { params: { path: { id: 't1' } } }));
    });

    it('shows archived sessions separately without marking their failures as waiting', async () => {
        m.folders = [folder(0, 0)];
        const archived = { id: 'archived', project_id: 'f1', title: 'old session', status: 'failed', wait_reason: 'old error', archived_at: '2026-10-01T00:00:00Z', updated_at: '2026-10-01T00:00:00Z' };
        m.get.mockImplementation(async (url: string) => ({
            data: url.endsWith('permission-modes') ? { modes: [] } : { threads: [archived] }, response: new Response(),
        }));
        show();
        expect(await screen.findByRole('button', { name: /session.group.archived/ })).toHaveAttribute('aria-expanded', 'false');
        expect(screen.queryByText('session.group.failed')).not.toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', { name: /session.group.archived/ }));
        expect(await screen.findByText('old session')).toBeVisible();
        expect(screen.queryByText('old error')).not.toBeInTheDocument();
    });
});

describe('WorkdirPage for a remote host (?host=, D14)', () => {
    it('shows that host\'s folder by path and reads through its remote id', async () => {
        // The merged list holds this box's folder and a host's folder at the same path.
        m.folders = [folder(0, 0), { ...folder(0, 0), id: 'dev~f1', origin: { host_id: 'dev', host_name: 'dev-box', state: 'online' } }];
        show('/?path=%2Fhome%2Fme%2Fapp&host=dev');
        await waitFor(() => expect(m.get.mock.calls.some(([url, o]) => url === '/api/v1/projects/{id}/threads' && o?.params?.path?.id === 'dev~f1')).toBe(true));
        // Never this box's folder of the same path.
        expect(m.get.mock.calls.some(([url, o]) => url === '/api/v1/projects/{id}/threads' && o?.params?.path?.id === 'f1')).toBe(false);
        // Its permission modes are that host's (the call carries ?host=).
        const modes = m.get.mock.calls.find(([url]) => url === '/api/v1/projects/threads/permission-modes');
        expect(modes?.[1]?.fetch).toBeTypeOf('function');
        m.get.mockClear();
        await act(async () => { fireEvent(document, new Event('visibilitychange')); });
        expect(m.get).toHaveBeenCalledWith('/api/v1/projects/{id}/threads', { params: { path: { id: 'dev~f1' } } });
    });
});
