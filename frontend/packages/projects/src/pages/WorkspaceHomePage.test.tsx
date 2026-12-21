import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom';
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { resetPermissionModes } from '../components/workdir/PermissionModeSelect';
import { ProjectsHostProvider, type ProjectsHost } from '../host/ProjectsHost';
import { armWorkspaceImHint } from '../utils/imHint';
import WorkspaceHomePage from './WorkspaceHomePage';
import { ThemeProvider } from '@mui/material/styles';
import Box from '@mui/material/Box';
import createAppTheme from '@tingly/ui/theme';

type Frame = { type: string; data: unknown };
const m = vi.hoisted(() => ({
    projects: null as unknown[] | null, folders: null as unknown[] | null, all: null as unknown[] | null, bindings: null as unknown[] | null,
    threads: [] as unknown[], get: vi.fn(), post: vi.fn(),
    listCb: null as null | ((ev: Frame) => void),
}));
vi.mock('react-i18next', () => ({
    useTranslation: () => ({ t: (key: string, o?: Record<string, unknown>) => (o ? `${key} ${JSON.stringify(o)}` : key), i18n: { language: 'en' } }),
}));
vi.mock('../client', async (actual) => ({ ...(await actual<typeof import('../client')>()), api: { GET: m.get, POST: m.post } }));
vi.mock('../hooks/useProjectList', () => ({
    useProjectList: (_on?: boolean, onEvent?: (ev: Frame) => void) => {
        if (onEvent) m.listCb = onEvent;
        return { projects: m.projects, folders: m.folders, all: m.all, waiting: 0, reload: vi.fn() };
    },
}));
vi.mock('../client/channelBindings', () => ({
    listChannelBindings: async () => m.bindings,
    bindChannel: vi.fn(),
    unbindChannel: vi.fn(),
}));

const counts = (o: Record<string, number> = {}) => ({ working: 0, waiting: 0, failed: 0, ready: 0, idle: 0, resolved: 0, ...o });
const project = (n: number, c = counts()) => ({
    id: `p${n}`, name: `Project ${n}`, type: 'project', goal: '', starred: false, paused: false, repos: [], threads: c, main_thread_id: `m${n}`,
    updated_at: `2026-11-0${n}T00:00:00Z`,
});
const folder = (n: number, c = counts()) => ({
    id: `f${n}`, name: `app${n}`, path: `/home/me/app${n}`, type: 'folder', starred: false, paused: false, repos: [], threads: c,
    updated_at: `2026-11-0${n}T00:00:00Z`,
});
const thread = (id: string, over: Record<string, unknown> = {}) => ({
    id, project_id: 'p1', title: `Thread ${id}`, status: 'working', updated_at: '2026-11-01T00:00:00Z', ...over,
});
const host: ProjectsHost = {
    paths: { list: '/projects', project: (id) => `/projects/${id}`, folder: (p) => (p ? `/projects/folder?path=${p}` : '/projects/folder') },
};
const hostWithIm: ProjectsHost = {
    ...host,
    paths: { ...host.paths, im: '/projects/im' },
    im: { listBots: async () => [], listChats: async () => [] },
};

const Where = () => {
    const l = useLocation();
    return <div data-testid="where">{l.pathname + l.search}</div>;
};
const show = (hostUsed: ProjectsHost = host) => render(
    <MemoryRouter initialEntries={['/workspace']}>
        <ProjectsHostProvider host={hostUsed}>
            <Routes><Route path="/workspace" element={<WorkspaceHomePage />} /><Route path="*" element={<Where />} /></Routes>
        </ProjectsHostProvider>
    </MemoryRouter>,
);
const settle = () => act(async () => {});
const tab = (name: string) => screen.getByRole('tab', { name: new RegExp(name) });
const recentRows = () => within(screen.getByRole('list', { name: 'workspaceHome.tabRecent' })).getAllByRole('listitem');

beforeAll(() => {
    // jsdom has no layout, so scrolling has nothing to do.
    Element.prototype.scrollIntoView = vi.fn();
});

beforeEach(() => {
    window.localStorage.clear();
    window.sessionStorage.clear();
    m.projects = [];
    m.folders = [];
    m.all = [];
    m.bindings = [];
    m.threads = [];
    m.get.mockImplementation(async (url: string) => ({
        data: url.endsWith('permission-modes') ? { modes: [] } : { threads: m.threads },
        response: new Response(),
    }));
});

afterEach(() => {
    resetPermissionModes();
    cleanup();
    vi.useRealTimers();
    m.get.mockReset();
    m.post.mockReset();
});

describe('WorkspaceHomePage', () => {
    it('shows only starred cards in shared list order, even on Learn, and opens the selected project', async () => {
        m.projects = [{ ...project(3), starred: true }, project(2), { ...project(1), starred: true, paused: true }];
        show();
        await settle();
        const cards = within(screen.getByRole('region', { name: 'workspaceHome.starredProjects' }));
        expect(cards.getAllByText(/^Project /).map((el) => el.textContent)).toEqual(['Project 3', 'Project 1']);
        fireEvent.click(cards.getByText('Project 1'));
        expect(screen.getByTestId('where')).toHaveTextContent('/projects/p1');
    });

    it('tracks shared stars without duplicating cards for recent threads or leaving an empty section', async () => {
        m.projects = [project(1)];
        m.all = m.projects;
        m.threads = [thread('a'), thread('b')];
        show();
        await settle();
        const section = () => screen.queryByRole('region', { name: 'workspaceHome.starredProjects' });
        expect(section()).toBeNull();
        // Trigger a render with each new shared-list snapshot.
        m.projects = [{ ...project(1), starred: true }];
        fireEvent.click(tab('workspaceHome.tabLearn'));
        fireEvent.click(tab('workspaceHome.tabRecent'));
        expect(screen.getAllByRole('button', { name: 'common.unstar' })).toHaveLength(1);
        expect(recentRows()).toHaveLength(2);
        m.projects = [project(1)];
        fireEvent.click(tab('workspaceHome.tabLearn'));
        expect(section()).toBeNull();
    });

    it('opens on the start box, with the tabs below it', async () => {
        show();
        await settle();
        const box = screen.getByPlaceholderText('session.promptPlaceholder');
        expect(box).toHaveFocus();
        const tabs = screen.getByRole('tablist');
        expect(box.compareDocumentPosition(tabs) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
        expect(tab('workspaceHome.tabRecent')).toBeInTheDocument();
        expect(tab('workspaceHome.tabLearn')).toBeInTheDocument();
    });

    it.each(['light', 'dark'] as const)('sits on the paper surface, like the conversation pages, not the page background, in %s', async (mode) => {
        render(
            <ThemeProvider theme={createAppTheme(mode)}>
                <Box data-testid="paper" sx={{ bgcolor: 'background.paper' }} />
                <Box data-testid="page" sx={{ bgcolor: 'background.default' }} />
                <MemoryRouter initialEntries={['/workspace']}>
                    <ProjectsHostProvider host={host}><WorkspaceHomePage /></ProjectsHostProvider>
                </MemoryRouter>
            </ThemeProvider>,
        );
        await settle();
        const paper = getComputedStyle(screen.getByTestId('paper')).backgroundColor;
        // The nearest painted ancestor of the page content is the page's own surface.
        let el: HTMLElement | null = screen.getByRole('tablist');
        while (el && getComputedStyle(el).backgroundColor === 'rgba(0, 0, 0, 0)') el = el.parentElement;
        expect(el && getComputedStyle(el).backgroundColor).toBe(paper);
        expect(paper).not.toBe(getComputedStyle(screen.getByTestId('page')).backgroundColor);
    });

    it('reads recent threads across every project in the statuses that are still open', async () => {
        show();
        await settle();
        expect(m.get).toHaveBeenCalledWith('/api/v1/projects/threads', { params: { query: { status: 'waiting,failed,working,ready', brief: true } } });
    });

    it('lands a user with no threads on Learn', async () => {
        show();
        await settle();
        expect(tab('workspaceHome.tabLearn')).toHaveAttribute('aria-selected', 'true');
        expect(screen.getByText('workspaceHome.step1')).toBeInTheDocument();
    });

    it('lands on Recent once there are threads, the ones waiting on the user first', async () => {
        m.all = [project(1), folder(1)];
        m.threads = [
            thread('old', { updated_at: '2026-11-01T00:00:00Z' }),
            thread('new', { updated_at: '2026-11-03T00:00:00Z' }),
            thread('ask', { status: 'waiting', wait_reason: 'Which backoff?', updated_at: '2026-11-02T00:00:00Z', project_id: 'f1' }),
            thread('boom', { status: 'failed', updated_at: '2026-10-01T00:00:00Z' }),
        ];
        show();
        await settle();
        expect(tab('workspaceHome.tabRecent')).toHaveAttribute('aria-selected', 'true');
        expect(recentRows().map((r) => r.textContent)).toEqual([
            expect.stringContaining('Thread ask'), expect.stringContaining('Thread boom'), expect.stringContaining('Thread new'), expect.stringContaining('Thread old'),
        ]);
        // Says where it lives and what it asks.
        expect(recentRows()[0]).toHaveTextContent('app1');
        expect(recentRows()[0]).toHaveTextContent('Which backoff?');
        expect(recentRows()[2]).toHaveTextContent('Project 1');
    });

    it('opens a folder session or a project thread', async () => {
        m.all = [project(1), folder(1)];
        m.threads = [thread('s1', { project_id: 'f1', updated_at: '2026-11-02T00:00:00Z' }), thread('t1')];
        show();
        await settle();
        fireEvent.click(within(recentRows()[0]).getByRole('button'));
        expect(screen.getByTestId('where').textContent).toBe('/projects/folder?path=/home/me/app1&group=f1&session=s1');
        cleanup();
        show();
        await settle();
        fireEvent.click(within(recentRows()[1]).getByRole('button'));
        expect(screen.getByTestId('where').textContent).toBe('/projects/p1?thread=t1');
    });

    it('counts what waits on the user and filters to it', async () => {
        m.all = [project(1)];
        m.threads = [thread('a', { status: 'waiting' }), thread('b', { status: 'failed' }), thread('c')];
        show();
        await settle();
        const chip = screen.getByRole('button', { name: /workspaceHome\.waiting.*"count":2/ });
        fireEvent.click(chip);
        expect(chip).toHaveAttribute('aria-pressed', 'true');
        expect(recentRows()).toHaveLength(2);
        fireEvent.click(chip);
        expect(recentRows()).toHaveLength(3);
    });

    it('has no waiting chip when nothing waits', async () => {
        m.all = [project(1)];
        m.threads = [thread('c')];
        show();
        await settle();
        expect(screen.queryByRole('button', { name: /workspaceHome\.waiting/ })).not.toBeInTheDocument();
    });

    it('shows six rows, then the rest on request', async () => {
        m.all = [project(1)];
        m.threads = Array.from({ length: 9 }, (_, i) => thread(`t${i}`));
        show();
        await settle();
        expect(recentRows()).toHaveLength(6);
        fireEvent.click(screen.getByRole('button', { name: /workspaceHome\.more.*"count":3/ }));
        expect(recentRows()).toHaveLength(9);
    });

    it('follows the stream: a new thread joins, a finished one leaves, a main thread never shows', async () => {
        m.all = [project(1)];
        m.threads = [thread('a')];
        show();
        await settle();
        act(() => m.listCb?.({ type: 'thread', data: thread('b', { updated_at: '2026-11-05T00:00:00Z' }) }));
        expect(recentRows()[0]).toHaveTextContent('Thread b');
        act(() => m.listCb?.({ type: 'thread', data: thread('a', { status: 'resolved' }) }));
        expect(recentRows()).toHaveLength(1);
        act(() => m.listCb?.({ type: 'thread', data: thread('m1', { status: 'working' }) }));
        expect(recentRows()).toHaveLength(1);
    });

    it('remembers a pick of Learn, and falls back to Learn when Recent is empty', async () => {
        m.all = [project(1)];
        m.threads = [thread('a')];
        show();
        await settle();
        fireEvent.click(tab('workspaceHome.tabLearn'));
        cleanup();
        show();
        await settle();
        expect(tab('workspaceHome.tabLearn')).toHaveAttribute('aria-selected', 'true');
        fireEvent.click(tab('workspaceHome.tabRecent'));
        cleanup();
        m.threads = [];
        show();
        await settle();
        expect(tab('workspaceHome.tabLearn')).toHaveAttribute('aria-selected', 'true');
    });

    it('carries the notifications bell at the end of the tab row, on both tabs', async () => {
        m.all = [project(1)];
        m.threads = [thread('a', { status: 'waiting' })];
        show();
        await settle();
        const bell = screen.getByRole('button', { name: /notifyControl\.tip_/ });
        const chip = screen.getByRole('button', { name: /workspaceHome\.waiting/ });
        // Same row, the bell last: after the chip and before the list.
        expect(chip.compareDocumentPosition(bell) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
        expect(bell.compareDocumentPosition(screen.getByRole('list', { name: 'workspaceHome.tabRecent' })) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
        fireEvent.click(tab('workspaceHome.tabLearn'));
        expect(screen.getByRole('button', { name: /notifyControl\.tip_/ })).toBeInTheDocument();
        expect(screen.queryByText('workspaceHome.notifyTitle')).not.toBeInTheDocument();
    });

    it('lets Recent be opened while it is empty, and says how it fills', async () => {
        show();
        await settle();
        fireEvent.click(tab('workspaceHome.tabRecent'));
        expect(screen.getByText('workspaceHome.recentEmpty')).toBeInTheDocument();
    });
});

describe('WorkspaceHomePage projects', () => {
    it('opens on a project, switches to a workdir and back, and sends the text to the coordinator', async () => {
        m.projects = [project(1)];
        m.folders = [folder(1)];
        m.all = [project(1), folder(1)];
        m.post.mockResolvedValue({ data: {}, response: new Response() });
        show();
        await settle();
        expect(screen.getByText('session.projectHeading')).toBeInTheDocument();
        expect(screen.getByRole('button', { name: /session\.modeProject/ })).toHaveAttribute('aria-pressed', 'true');
        // The picker lists one kind: projects, no workdir group.
        fireEvent.click(screen.getByRole('button', { name: /session\.project: Project 1/ }));
        expect(screen.getByRole('menuitem', { name: /Project 1/ })).toBeInTheDocument();
        expect(screen.queryByText('session.targetFolders')).not.toBeInTheDocument();
        expect(screen.queryByRole('menuitem', { name: /app1/ })).not.toBeInTheDocument();
        fireEvent.keyDown(screen.getByRole('menu'), { key: 'Escape' });
        fireEvent.click(screen.getByRole('button', { name: /session\.modeWorkdir/ }));
        expect(screen.getByText('session.heading')).toBeInTheDocument();
        expect(screen.getByRole('button', { name: /session\.folder: app1/ })).toBeInTheDocument();
        expect(screen.getByRole('button', { name: /effort/i })).toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', { name: /session\.modeProject/ }));
        expect(screen.getByRole('button', { name: /session\.project: Project 1/ })).toBeInTheDocument();
        const box = screen.getByPlaceholderText(/session\.projectPlaceholder.*Project 1/);
        // The coordinator runs on the project's own settings, and files are not taken here.
        expect(screen.queryByRole('button', { name: /effort/i })).not.toBeInTheDocument();
        expect(screen.getByRole('button', { name: 'composer.add' })).toBeDisabled();
        fireEvent.change(box, { target: { value: 'Ship 2.4' } });
        fireEvent.keyDown(box, { key: 'Enter' });
        await waitFor(() => expect(m.post).toHaveBeenCalledWith('/api/v1/projects/threads/{id}/messages', { params: { path: { id: 'm1' } }, body: { content: 'Ship 2.4' } }));
        await waitFor(() => expect(screen.getByTestId('where').textContent).toBe('/projects/p1'));
    });

    it('defaults to the first starred project, else the one with the newest thread, else the first', async () => {
        const picked = () => screen.getByRole('button', { name: /session\.project: / }).getAttribute('aria-label');
        m.projects = [project(1), project(2), project(3)];
        m.folders = [folder(1)];
        m.all = [...m.projects, folder(1)];
        show();
        await settle();
        expect(picked()).toMatch(/Project 1/);
        cleanup();
        m.threads = [thread('t1', { project_id: 'p2' })];
        show();
        await settle();
        expect(picked()).toMatch(/Project 2/);
        cleanup();
        m.projects = [project(1), { ...project(2), starred: true }, { ...project(3), starred: true }];
        m.all = [...m.projects, folder(1)];
        show();
        await settle();
        expect(picked()).toMatch(/Project 2/);
    });

    it('skips a paused project for the default, and opens on a workdir with no active project', async () => {
        m.projects = [{ ...project(1), paused: true }];
        m.folders = [folder(1)];
        m.all = [...m.projects, folder(1)];
        show();
        await settle();
        expect(screen.getByRole('button', { name: /session\.folder: app1/ })).toBeInTheDocument();
        expect(screen.getByRole('button', { name: /session\.modeWorkdir/ })).toHaveAttribute('aria-pressed', 'true');
    });

    it('opens the New project dialog from the Project side when there is no active project', async () => {
        m.folders = [folder(1)];
        m.all = [folder(1)];
        m.projects = [];
        show();
        await settle();
        fireEvent.click(screen.getByRole('button', { name: /session\.modeProject/ }));
        expect(screen.getByTestId('where').textContent).toBe('/projects?new=1');
    });

    it('ends the project list with New project, as the workdir list ends with New Workdir', async () => {
        m.projects = [project(1)];
        m.folders = [folder(1)];
        m.all = [project(1), folder(1)];
        show();
        await settle();
        fireEvent.click(screen.getByRole('button', { name: /session\.project: Project 1/ }));
        fireEvent.click(screen.getByRole('menuitem', { name: /session\.newProject/ }));
        expect(screen.getByTestId('where').textContent).toBe('/projects?new=1');
    });

    it('opens the picked project from an arrow on the strip, and has none on the Workdir side', async () => {
        m.projects = [project(1)];
        m.folders = [folder(1)];
        m.all = [project(1), folder(1)];
        show();
        await settle();
        fireEvent.click(screen.getByRole('button', { name: 'session.openProject' }));
        expect(screen.getByTestId('where').textContent).toBe('/projects/p1');
        cleanup();
        window.localStorage.setItem('tingly-project.workspace.lastTarget', '/home/me/app1');
        show();
        await settle();
        expect(screen.queryByRole('button', { name: 'session.openProject' })).not.toBeInTheDocument();
    });

    it('keeps a remembered workdir over the project default', async () => {
        m.projects = [{ ...project(1), starred: true }];
        m.folders = [folder(1)];
        m.all = [...m.projects, folder(1)];
        window.localStorage.setItem('tingly-project.workspace.lastTarget', '/home/me/app1');
        show();
        await settle();
        expect(screen.getByRole('button', { name: /session\.folder: app1/ })).toBeInTheDocument();
    });

    it('opens on the target used last', async () => {
        m.projects = [project(1)];
        m.folders = [folder(1)];
        m.all = [project(1), folder(1)];
        window.localStorage.setItem('tingly-project.workspace.lastTarget', 'project:p1');
        show();
        await settle();
        expect(screen.getByRole('button', { name: /session\.project: Project 1/ })).toBeInTheDocument();
    });

    it('shows a coordinator waiting on decisions as one row in Recent, counted as waiting', async () => {
        const p = { ...project(1), decisions: { open: 2, question: 'Ship 2.4?', at: '2026-11-04T00:00:00Z' } };
        m.projects = [p];
        m.all = [p, folder(1)];
        m.threads = [thread('s1', { project_id: 'f1' })];
        show();
        await settle();
        const rows = recentRows();
        expect(rows[0]).toHaveTextContent('workspaceHome.coordinator');
        expect(rows[0]).toHaveTextContent('Project 1');
        expect(rows[0]).toHaveTextContent('Ship 2.4?');
        expect(rows[0]).toHaveTextContent(/workspaceHome\.decisions.*"count":2/);
        expect(screen.getByRole('button', { name: /workspaceHome\.waiting.*"count":1/ })).toBeInTheDocument();
        // Each row says whether it lives in a project or a folder.
        expect(rows[0].querySelector('[data-place="project"]')).not.toBeNull();
        expect(rows[1].querySelector('[data-place="folder"]')).not.toBeNull();
        fireEvent.click(within(rows[0]).getByRole('button'));
        expect(screen.getByTestId('where').textContent).toBe('/projects/p1');
    });

    it('lands on Recent when only a coordinator waits', async () => {
        const p = { ...project(1), decisions: { open: 1, question: 'Merge?', at: '2026-11-04T00:00:00Z' } };
        m.projects = [p];
        m.all = [p];
        show();
        await settle();
        expect(tab('workspaceHome.tabRecent')).toHaveAttribute('aria-selected', 'true');
    });
});

describe('WorkspaceHomePage Learn tab', () => {
    const learn = async (hostUsed: ProjectsHost = host) => {
        show(hostUsed);
        await settle();
        fireEvent.click(tab('workspaceHome.tabLearn'));
    };

    it('offers adding a folder first when there is none', async () => {
        await learn();
        fireEvent.click(screen.getByRole('button', { name: 'workspaceHome.addFolder' }));
        expect(screen.getByRole('dialog', { name: 'workdir.add' })).toBeInTheDocument();
    });

    it('makes a folder added from the picker the start box target', async () => {
        m.post.mockResolvedValue({ data: { id: 'f9', type: 'folder', path: '/home/me/new-app', name: 'new-app' }, response: new Response() });
        show();
        await settle();
        fireEvent.click(screen.getByRole('button', { name: /session\.folder/ }));
        fireEvent.click(screen.getByRole('menuitem', { name: 'workdir.add' }));
        const dialog = screen.getByRole('dialog', { name: 'workdir.add' });
        fireEvent.change(within(dialog).getByRole('textbox'), { target: { value: '/home/me/new-app' } });
        fireEvent.click(within(dialog).getByRole('button', { name: 'workdir.add' }));
        await waitFor(() => expect(screen.queryByRole('dialog', { name: 'workdir.add' })).not.toBeInTheDocument());
        expect(screen.getByRole('button', { name: /session\.folder/ })).toHaveTextContent('new-app');
    });

    it('sends the user back to the start box once a folder exists', async () => {
        m.folders = [folder(1)];
        m.all = [folder(1)];
        await learn();
        fireEvent.click(screen.getByRole('button', { name: 'workspaceHome.writeTask' }));
        expect(screen.getByPlaceholderText('session.promptPlaceholder')).toHaveFocus();
    });

    it('ticks steps off from the data', async () => {
        m.folders = [folder(1, counts({ ready: 1 }))];
        m.projects = [project(1)];
        m.all = [...m.folders, ...m.projects];
        await learn();
        for (const n of [1, 2, 3]) expect(screen.getByRole('listitem', { name: `workspaceHome.step${n}` })).toHaveAttribute('data-done', 'true');
        expect(screen.queryByRole('listitem', { name: 'workspaceHome.step4' })).not.toBeInTheDocument();
    });

    it('asks to bind a chat when the host has IM, done once one is bound', async () => {
        m.bindings = [{ id: 'b1', platform: 'telegram', chat_id: 'c1', chat_title: 'Chat', project_id: 'p1', thread_id: 'm1', created_at: '', updated_at: '', verbose: false }];
        await learn(hostWithIm);
        await settle();
        expect(screen.getByRole('listitem', { name: 'workspaceHome.step4' })).toHaveAttribute('data-done', 'true');
    });

    it('fills the start box with a suggestion, without sending it', async () => {
        await learn();
        fireEvent.click(screen.getByRole('button', { name: 'workspaceHome.starter1' }));
        const box = screen.getByPlaceholderText('session.promptPlaceholder');
        await waitFor(() => expect(box).toHaveValue('workspaceHome.starter1'));
        expect(box).toHaveFocus();
        expect(m.post).not.toHaveBeenCalled();
    });



    it('opens the new-project dialog from the line under the start box', async () => {
        show();
        await settle();
        // The line under the box comes first; Learn's third step goes to the same place.
        fireEvent.click(screen.getAllByRole('button', { name: /workspaceHome\.newProject/ })[0]);
        expect(screen.getByTestId('where').textContent).toBe('/projects?new=1');
    });
});

describe('WorkspaceHomePage first-visit IM hint', () => {
    // The hint is armed by enabling the Workspace power-up (the host calls
    // armWorkspaceImHint); here the tests arm it the same way. The host
    // layout also renders the sidebar's sticky IM entry, which the hint
    // anchors to — the tests stub it on the document.
    let sidebarStub: HTMLElement | null = null;
    const stubSidebar = () => {
        sidebarStub = document.createElement('div');
        sidebarStub.id = 'projects-sidebar-im';
        document.body.appendChild(sidebarStub);
    };

    beforeEach(() => {
        armWorkspaceImHint();
    });

    afterEach(() => {
        sidebarStub?.remove();
        sidebarStub = null;
    });

    const openHint = (opts: { sidebar?: boolean } = {}) => {
        if (opts.sidebar !== false) stubSidebar();
        vi.useFakeTimers();
        show(hostWithIm);
        act(() => { vi.advanceTimersByTime(opts.sidebar === false ? 4200 : 600); });
    };

    it('stays quiet on visits that follow no fresh enablement', () => {
        window.localStorage.clear();
        vi.useFakeTimers();
        show(hostWithIm);
        act(() => { vi.advanceTimersByTime(600); });
        expect(screen.queryByText('workspace.imHintTitle')).not.toBeInTheDocument();
    });

    it('points at the layout IM entry once after enablement, and a dismissed hint stays away for good', () => {
        openHint();
        expect(screen.getByText('workspace.imHintTitle')).toBeInTheDocument();
        expect(screen.getByText('workspace.imHintBody')).toBeInTheDocument();
        // Shown: the arm is spent.
        expect(window.localStorage.getItem('tingly-project.workspace.imHintArmed')).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: 'workspace.imHintGotIt' }));
        expect(window.localStorage.getItem('tingly-project.workspace.imHintDone')).toBe('1');
        cleanup();

        // Enabling the power-up again does not bring it back.
        armWorkspaceImHint();
        vi.useFakeTimers();
        show(hostWithIm);
        act(() => { vi.advanceTimersByTime(600); });
        expect(screen.queryByText('workspace.imHintTitle')).not.toBeInTheDocument();
    });

    it('falls back to the Learn tab when the layout has no IM entry', () => {
        openHint({ sidebar: false });
        expect(screen.getByText('workspace.imHintTitle')).toBeInTheDocument();
    });

    it('leaves the rest of the visit quiet while it is not dismissed', () => {
        openHint();
        expect(screen.getByText('workspace.imHintTitle')).toBeInTheDocument();
        cleanup();

        // A refresh mid-visit: the session flag holds, nothing pops again.
        vi.useFakeTimers();
        show(hostWithIm);
        act(() => { vi.advanceTimersByTime(600); });
        expect(screen.queryByText('workspace.imHintTitle')).not.toBeInTheDocument();
    });

    it('never appears when the host has no IM', () => {
        vi.useFakeTimers();
        show();
        act(() => { vi.advanceTimersByTime(600); });
        expect(screen.queryByText('workspace.imHintTitle')).not.toBeInTheDocument();
    });
});
