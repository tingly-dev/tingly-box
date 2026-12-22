import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter, useLocation } from 'react-router-dom';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ProjectsHostProvider, type ProjectsHost } from '../host/ProjectsHost';
import { ProjectsSidebar, type ProjectsSidebarSection } from './ProjectsSidebar';
import { Pause } from './icons';

const { list, patch } = vi.hoisted(() => ({ list: vi.fn(), patch: vi.fn() }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key, i18n: { language: 'en' } }) }));
vi.mock('../client', async (actual) => ({
    ...(await actual<typeof import('../client')>()),
    api: { GET: list, PATCH: patch },
}));
afterEach(() => {
    cleanup();
    list.mockReset();
    patch.mockReset();
    localStorage.clear();
});

const summary = (id: string, name: string, waiting: number, starred = false, paused = false) => ({
    id, name, starred, paused, type: 'project', threads: { waiting, ready: 0, working: 0, failed: 0 },
});

// A folder is a project of type folder, in the same list.
const folder = (id: string, path: string, waiting: number, working = 0) => ({
    id, name: path.split('/').pop(), path, starred: false, type: 'folder', threads: { waiting, ready: 0, working, failed: 0 },
});

const folders = [folder('f-app', '/home/me/app', 2), folder('f-notes', '/home/me/notes', 0, 1)];

const host = (projects: unknown[]): ProjectsHost => {
    list.mockImplementation(() => Promise.resolve({ data: { projects }, response: new Response() }));
    return { paths: { list: '/p', project: (id) => `/p/${id}`, folder: (path) => (path ? `/f?path=${encodeURIComponent(path)}` : '/f') } };
};

/** Where the router is: the sidebar's buttons navigate. */
function Where() {
    const l = useLocation();
    return <output data-testid="where">{l.pathname + l.search}</output>;
}

const show = (h: ProjectsHost, path: string, props: Parameters<typeof ProjectsSidebar>[0] = {}) => render(
    <MemoryRouter initialEntries={[path]}>
        <ProjectsHostProvider host={h}><ProjectsSidebar {...props} /></ProjectsHostProvider>
        <Where />
    </MemoryRouter>,
);

/** The project rows of a region, in the order they are read (the title link is not one). */
const projectNames = (region: HTMLElement) => within(region).getAllByRole('link')
    .filter((link) => /^\/p\//.test(link.getAttribute('href') ?? ''))
    .map((link) => link.textContent);

/** The star control beside a row's link. */
const pinOf = (row: HTMLElement) => row.parentElement!.querySelector<HTMLElement>('.row-pin')!;

describe('ProjectsSidebar', () => {
    it('opens bookmarks from the Projects heading, scoped to the current project, then switches to all', async () => {
        const projects = [summary('a', 'Alpha', 0), summary('b', 'Beta', 0)];
        const h = host(projects);
        list.mockImplementation((url: string) => Promise.resolve({ data: url.endsWith('/bookmarks') ? { bookmarks: [] } : { projects }, response: new Response() }));
        show(h, '/p/b');
        await screen.findByText('Beta');
        expect(screen.queryByRole('link', { name: 'bookmarks.title' })).toBeNull();
        const group = screen.getByRole('region', { name: 'nav.projects' });
        fireEvent.click(within(group).getByRole('button', { name: 'bookmarks.title' }));
        const dialog = await screen.findByRole('dialog');
        const filter = within(dialog).getByRole('combobox');
        expect(filter).toHaveTextContent('Beta');
        const reads = () => list.mock.calls.filter(([url]) => url.endsWith('/bookmarks')).map(([, options]) => options.params.query.project);
        await waitFor(() => expect(reads()).toEqual(['b']));
        fireEvent.mouseDown(filter);
        fireEvent.click(await screen.findByRole('option', { name: 'bookmarks.all' }));
        await waitFor(() => expect(reads()).toEqual(['b', undefined]));
    });

    it('opens Workdir bookmarks on the active folder without offering other kinds', async () => {
        const projects = [summary('a', 'Alpha', 0), ...folders];
        const h = host(projects);
        list.mockImplementation((url: string) => Promise.resolve({ data: url.endsWith('/bookmarks') ? { bookmarks: [] } : { projects }, response: new Response() }));
        show(h, '/f?path=/home/me/notes', { showWorkdirs: true });
        await screen.findByText('Alpha');
        const group = screen.getByRole('region', { name: 'workdir.title' });
        fireEvent.click(within(group).getByRole('button', { name: 'bookmarks.title' }));
        const filter = await screen.findByRole('combobox');
        expect(filter).toHaveTextContent('notes');
        fireEvent.mouseDown(filter);
        expect(screen.getAllByRole('option')).toHaveLength(3);
        expect(screen.queryByRole('option', { name: 'Alpha' })).toBeNull();
    });

    it('keeps host status first and folding last, with a host-only bookmark picker even when folded', async () => {
        const projects = [summary('a', 'Alpha', 0), ...folders, { ...summary('dev~p', 'Remote project', 0), origin: { host_id: 'dev', host_name: 'Dev' } }];
        const h = host(projects);
        list.mockImplementation((url: string) => Promise.resolve({ data: url.endsWith('/bookmarks') ? { bookmarks: [] } : { projects }, response: new Response() }));
        show(h, '/p/a', { sections: [{ key: 'remote', title: 'Remote', rows: [], groups: [{
            key: 'dev', title: 'Dev', to: '/hosts/dev', rows: [], hostId: 'dev', start: <span data-testid="state" />,
            action: { label: 'add', onClick: vi.fn() }, startFolded: true,
        }] }] });
        await screen.findByText('Alpha');
        const group = within(screen.getByRole('region', { name: 'Remote' }));
        const title = group.getByRole('link', { name: 'Dev' });
        expect(group.getByTestId('state').compareDocumentPosition(title) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
        expect(group.getAllByRole('button').map(b => b.getAttribute('aria-label'))).toEqual(['bookmarks.title', 'add', 'sidebar.unfold']);
        fireEvent.click(group.getByRole('button', { name: 'bookmarks.title' }));
        fireEvent.mouseDown(await screen.findByRole('combobox'));
        expect(screen.getAllByRole('option')).toHaveLength(2);
        expect(screen.getByRole('option', { name: /Remote project/ })).toBeVisible();
        expect(list.mock.calls.find(([url]) => url.endsWith('/bookmarks'))?.[1].fetch).toBeTypeOf('function');
    });

    it('lists projects in server order, marks the open one and dots what waits', async () => {
        show(host([summary('a', 'Alpha', 0), summary('b', 'Beta', 2), ...folders]), '/p/a');
        const projects = await screen.findByRole('region', { name: 'nav.projects' });
        await waitFor(() => expect(within(projects).getAllByRole('link').map((l) => l.textContent)).toEqual(['nav.projects', 'Alpha', 'Beta']));
        expect(within(projects).getByRole('link', { name: 'Alpha' })).toHaveAttribute('aria-current', 'page');
        expect(within(projects).getByRole('link', { name: /Beta/ })).toHaveAttribute('href', '/p/b');
        // What waits in a project dots its row; nothing waiting, no dot.
        expect(within(projects).getByRole('link', { name: /Beta/ }).querySelector('.row-status-dot')).toHaveAttribute('data-state', 'attention');
        expect(within(projects).getByRole('link', { name: 'Alpha' }).querySelector('.row-status-dot')).toHaveAttribute('data-state', 'idle');
        // The mark has its own slot before the icon and cannot be squeezed by
        // the selected look (the open row is Alpha). The slot is centred with
        // the icon, and the same width whether or not the mark is shown.
        const dot = within(projects).getByRole('link', { name: 'Alpha' }).querySelector('.row-status-dot')!;
        const slot = dot.parentElement!;
        expect(slot).toHaveClass('MuiListItemIcon-root');
        expect(getComputedStyle(slot).alignItems).toBe('center');
        expect(dot.compareDocumentPosition(slot.querySelector('svg')!) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
        expect(getComputedStyle(dot).flexShrink).toBe('0');
        const waitingDot = within(projects).getByRole('link', { name: /Beta/ }).querySelector('.row-status-dot')!;
        // Two 6px dots and their gap, shown or not.
        expect(getComputedStyle(dot).width).toBe('14px');
        expect(getComputedStyle(waitingDot).width).toBe('14px');
    });

    it('shows the running dot beside the waiting one, each in its own column, and says so', async () => {
        const sections: ProjectsSidebarSection[] = [{
            key: 'host', title: 'Host',
            rows: [
                { key: 'run', label: 'Run', to: '/host/run', running: true },
                { key: 'wait', label: 'Wait', to: '/host/wait', attention: true },
                { key: 'both', label: 'Both', to: '/host/both', running: true, attention: true },
                { key: 'none', label: 'None', to: '/host/none' },
            ],
        }];
        show(host([]), '/p', { showProjects: false, sections });
        const region = await screen.findByRole('region', { name: 'Host' });
        const row = (name: string) => within(region).getByRole('link', { name });
        const shown = (name: string) => {
            const slot = row(name).querySelector('.row-status-dot')!;
            return {
                state: slot.getAttribute('data-state'),
                running: getComputedStyle(slot.querySelector('.status-dot-running')!).opacity,
                attention: getComputedStyle(slot.querySelector('.status-dot-attention')!).opacity,
                width: getComputedStyle(slot).width,
            };
        };
        expect(shown('Run')).toEqual({ state: 'running', running: '1', attention: '0', width: '14px' });
        expect(shown('Wait')).toEqual({ state: 'attention', running: '0', attention: '1', width: '14px' });
        expect(shown('Both')).toEqual({ state: 'both', running: '1', attention: '1', width: '14px' });
        expect(shown('None')).toEqual({ state: 'idle', running: '0', attention: '0', width: '14px' });
        // Running is the outer column, waiting the inner one next to the icon.
        const both = row('Both').querySelector('.row-status-dot')!;
        expect(both.firstElementChild).toHaveClass('status-dot-running');
        expect(both.lastElementChild).toHaveClass('status-dot-attention');
        // The dots in words: the link keeps its name and gets a description.
        expect(row('Both')).toHaveAccessibleDescription('sidebar.statusRunning · sidebar.statusAttention');
        expect(row('Run')).toHaveAccessibleDescription('sidebar.statusRunning');
        expect(row('Wait')).toHaveAccessibleDescription('sidebar.statusAttention');
        expect(row('None')).not.toHaveAttribute('aria-describedby');
        expect(both).toHaveAttribute('title', 'sidebar.statusRunning · sidebar.statusAttention');
        // The icon slot is the same in every row, so icon and name never move.
        const icons = ['Run', 'Wait', 'Both', 'None'].map((n) => getComputedStyle(row(n).querySelector('.MuiListItemIcon-root')!).minWidth);
        expect(new Set(icons).size).toBe(1);
    });

    it('dots a project that runs and one that both runs and waits', async () => {
        const p = (id: string, name: string, threads: Partial<{ waiting: number; working: number; failed: number }>) => ({
            id, name, starred: false, paused: false, type: 'project', threads: { waiting: 0, ready: 0, working: 0, failed: 0, ...threads },
        });
        show(host([p('a', 'Alpha', { working: 1 }), p('b', 'Beta', { working: 2, waiting: 1 }), p('c', 'Gamma', { failed: 1 }), p('d', 'Delta', {})]), '/p');
        const projects = await screen.findByRole('region', { name: 'nav.projects' });
        await waitFor(() => expect(within(projects).getAllByRole('link')).toHaveLength(5));
        const state = (name: string) => within(projects).getByRole('link', { name }).querySelector('.row-status-dot')!.getAttribute('data-state');
        expect(state('Alpha')).toBe('running');
        expect(state('Beta')).toBe('both');
        expect(state('Gamma')).toBe('attention');
        expect(state('Delta')).toBe('idle');
    });

    it('centres the status mark with the icon in short rows and rows with a subtitle', async () => {
        const toggle = vi.fn();
        const sections: ProjectsSidebarSection[] = [{
            key: 'host', title: 'Host',
            rows: [
                { key: 'a', label: 'Alpha', subtitle: 'with a second line', to: '/host/a', selected: true, attention: true, pin: { pinned: true, label: 'sidebar.unpin', onToggle: toggle } },
                { key: 'b', label: 'Beta', to: '/host/b', running: true, pin: { pinned: false, label: 'sidebar.pin', onToggle: toggle } },
            ],
        }];
        show(host([summary('a', 'Alpha', 0)]), '/p', { showProjects: false, sections });
        const region = await screen.findByRole('region', { name: 'Host' });
        for (const name of [/Alpha/, /Beta/]) {
            const dot = within(region).getByRole('link', { name }).querySelector('.row-status-dot')!;
            expect(getComputedStyle(dot.parentElement!).alignItems).toBe('center');
            expect(getComputedStyle(dot).width).toBe('14px');
            // The pin sits in the same full-height, row-box-relative slot on a
            // sub-titled row as on a short one.
            const pin = pinOf(within(region).getByRole('link', { name }));
            const slot = pin.parentElement!;
            expect(slot).toHaveClass('row-pin-slot');
            expect(getComputedStyle(slot).position).toBe('absolute');
            expect(getComputedStyle(slot).top).toBe('0px');
            expect(getComputedStyle(slot).bottom).toBe('0px');
            expect(getComputedStyle(slot).alignItems).toBe('center');
            expect(getComputedStyle(pin.parentElement!.parentElement!).marginLeft).toBe('8px');
        }
        // The button stays in the row whether pinned or not: only its opacity changes.
        expect(within(region).getAllByRole('button', { name: /sidebar\.(pin|unpin)/ })).toHaveLength(2);
    });

    it('stars a project from its row with the project star, and starred rows lead', async () => {
        show(host([summary('a', 'Alpha', 0), summary('b', 'Beta', 0), summary('c', 'Gamma', 0)]), '/p');
        const projects = await screen.findByRole('region', { name: 'nav.projects' });
        await waitFor(() => expect(projectNames(projects)).toEqual(['Alpha', 'Beta', 'Gamma']));
        const star = pinOf(within(projects).getByRole('link', { name: 'Gamma' }));
        expect(star).toHaveAttribute('aria-pressed', 'false');

        patch.mockResolvedValueOnce({ data: {}, response: new Response() });
        fireEvent.click(star);
        // The row moves at once; the save is the project's `starred`, the project page's star.
        await waitFor(() => expect(projectNames(projects)).toEqual(['Gamma', 'Alpha', 'Beta']));
        expect(patch).toHaveBeenCalledWith('/api/v1/projects/{id}', { params: { path: { id: 'c' } }, body: { starred: true } });
        const unstar = screen.getByRole('button', { name: 'common.unstar' });
        expect(unstar).toHaveAttribute('aria-pressed', 'true');

        // A failed save puts the row back.
        patch.mockRejectedValueOnce(new Error('offline'));
        fireEvent.click(unstar);
        await waitFor(() => expect(patch).toHaveBeenCalledTimes(2));
        await waitFor(() => expect(projectNames(projects)).toEqual(['Gamma', 'Alpha', 'Beta']));
    });

    it('lists starred projects first and paused ones last', async () => {
        show(host([
            summary('a', 'Alpha', 0, false, true),
            summary('b', 'Beta', 0),
            summary('c', 'Gamma', 0, true, true),
            summary('d', 'Delta', 0, true),
            summary('e', 'Echo', 0),
        ]), '/p');
        const projects = await screen.findByRole('region', { name: 'nav.projects' });
        await waitFor(() => expect(projectNames(projects)).toEqual(['Delta', 'Beta', 'Echo', 'Gamma', 'Alpha']));
    });

    it('keeps the pin beside the row, hidden until hover or focus but always on touch', async () => {
        show(host([summary('a', 'Alpha', 0)]), '/p');
        const projects = await screen.findByRole('region', { name: 'nav.projects' });
        const alpha = within(projects).getByRole('link', { name: 'Alpha' });
        const pin = pinOf(alpha);
        // A button cannot sit inside the row's link: it is the row's sibling.
        expect(alpha.contains(pin)).toBe(false);
        expect(pin).toHaveStyle({ opacity: '0' });
        // The slot fills the row's height and centres the button; its right
        // inset is measured from the row box (the margin moved to the wrapper).
        const slot = pin.parentElement!;
        expect(slot).toHaveClass('row-pin-slot');
        expect(getComputedStyle(slot).display).toBe('flex');
        expect(getComputedStyle(slot).alignItems).toBe('center');
        expect(getComputedStyle(slot).top).toBe('0px');
        expect(getComputedStyle(slot).bottom).toBe('0px');
        expect(getComputedStyle(slot).right).toBe('4px');
        expect(getComputedStyle(alpha.parentElement!).marginLeft).toBe('8px');
        // Hidden is not disabled: it stays reachable by keyboard.
        expect(pin).not.toHaveAttribute('tabindex', '-1');
        const css = document.head.textContent ?? '';
        expect(css).toContain(':hover .row-pin');
        expect(css).toContain(':focus-within .row-pin');
        expect(css).toContain('@media (hover: none)');
    });

    it('renders host sections after projects and can leave projects out', async () => {
        const h = host([summary('a', 'Alpha', 0)]);
        const folders: ProjectsSidebarSection = {
            key: 'folders', title: 'Working folders', to: '/folders',
            rows: [{ key: '/src/app', label: 'app', title: '/src/app', to: '/folders?folder=app', selected: true }],
        };
        show(h, '/folders', { showProjects: false, sections: [folders] });
        const section = screen.getByRole('region', { name: 'Working folders' });
        expect(within(section).getByRole('link', { name: 'app' })).toHaveAttribute('aria-current', 'page');
        expect(screen.queryByRole('region', { name: 'nav.projects' })).not.toBeInTheDocument();
        expect(list).not.toHaveBeenCalled();
    });

    // Two workdir groups on one folder (.design/workdir-groups.md) are two
    // rows, told apart by their names; the URL's group is the open one.
    it('lists two groups of one folder by name and opens the one the URL names', async () => {
        const a = { ...folder('f-a', '/home/me/app', 0), created_at: '2026-01-01T00:00:00Z' };
        const b = { ...folder('f-b', '/home/me/app', 0), name: 'app (2)', created_at: '2026-02-01T00:00:00Z' };
        show(host([a, b]), '/f?path=%2Fhome%2Fme%2Fapp&group=f-b', { showWorkdirs: true });
        const region = await screen.findByRole('region', { name: 'workdir.title' });
        const first = await within(region).findByRole('link', { name: 'app' });
        const second = within(region).getByRole('link', { name: 'app (2)' });
        expect(first).toHaveAttribute('href', '/f?path=%2Fhome%2Fme%2Fapp&group=f-a');
        expect(second).toHaveAttribute('href', '/f?path=%2Fhome%2Fme%2Fapp&group=f-b');
        expect(second).toHaveAttribute('title', 'app (2) · /home/me/app');
        expect(second).toHaveAttribute('aria-current', 'page');
        expect(first).not.toHaveAttribute('aria-current', 'page');
    });

    // A link with only the path (from before groups) opens the folder's first group.
    it('opens the first group of a folder for a link with only its path', async () => {
        const a = { ...folder('f-a', '/home/me/app', 0), created_at: '2026-01-01T00:00:00Z' };
        const b = { ...folder('f-b', '/home/me/app', 0), name: 'app (2)', created_at: '2026-02-01T00:00:00Z' };
        show(host([b, a]), '/f?path=%2Fhome%2Fme%2Fapp', { showWorkdirs: true });
        const region = await screen.findByRole('region', { name: 'workdir.title' });
        expect(await within(region).findByRole('link', { name: 'app' })).toHaveAttribute('aria-current', 'page');
        expect(within(region).getByRole('link', { name: 'app (2)' })).not.toHaveAttribute('aria-current', 'page');
    });

    it('keeps projects flat and expands folders to show sessions', async () => {
        const h = host([summary('a', 'Alpha', 0), folder('f-app', '/home/me/app', 1, 0), folder('f-notes', '/home/me/notes', 0, 1)]);
        list.mockImplementation((path: string) => Promise.resolve({
            data: path.endsWith('/threads')
                ? { threads: [
                    { id: 't-run', title: 'Running one', status: 'working', updated_at: '2026-10-22T00:00:00Z' },
                    { id: 't-wait', title: 'Waiting one', status: 'waiting', updated_at: '2026-10-21T00:00:00Z' },
                ] }
                : { projects: [summary('a', 'Alpha', 0), folder('f-app', '/home/me/app', 1, 0), folder('f-notes', '/home/me/notes', 0, 1)] },
            response: new Response(),
        }));
        show(h, '/f?path=%2Fhome%2Fme%2Fapp&session=t-run', { showWorkdirs: true });
        const region = await screen.findByRole('region', { name: 'workdir.title' });
        const session = await within(region).findByRole('link', { name: /Running one/ });
        expect(session).toHaveAttribute('href', '/f?path=%2Fhome%2Fme%2Fapp&group=f-app&session=t-run');
        expect(session).toHaveAttribute('aria-current', 'page');
        expect(within(region).getAllByRole('link').map((link) => link.textContent)).toEqual(expect.arrayContaining([expect.stringContaining('Waiting one'), expect.stringContaining('Running one')]));
        expect(within(region).getByText('Waiting one').closest('a')!.compareDocumentPosition(session) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
        fireEvent.click(within(region).getByRole('button', { name: 'sidebar.fold' }));
        expect(localStorage.getItem('tingly-project.nav.folder.f-app')).toBe('folded');
        expect(within(region).queryByText('Running one')).not.toBeInTheDocument();
        fireEvent.click(within(region).getAllByRole('button', { name: 'sidebar.unfold' })[0]);
        expect(await within(region).findByText('Running one')).toBeInTheDocument();
        const projects = screen.getByRole('region', { name: 'nav.projects' });
        expect(within(projects).queryByRole('button', { name: /sidebar\.(fold|unfold)/ })).not.toBeInTheDocument();
    });
    it('draws a working folder like a project row: its dots and icon on the left, the same slot', async () => {
        const folders = [folder('f-both', '/home/me/both', 1, 2), folder('f-run', '/home/me/run', 0, 1), folder('f-idle', '/home/me/idle', 0, 0)];
        show(host([summary('a', 'Alpha', 1), ...folders]), '/p', { showWorkdirs: true });
        const region = await screen.findByRole('region', { name: 'workdir.title' });
        const link = async (name: string) => within(region).findByRole('link', { name });
        const both = await link('both');
        expect(both.querySelector('.row-status-dot')).toHaveAttribute('data-state', 'both');
        expect((await link('run')).querySelector('.row-status-dot')).toHaveAttribute('data-state', 'running');
        expect((await link('idle')).querySelector('.row-status-dot')).toHaveAttribute('data-state', 'idle');
        expect(both).toHaveAccessibleDescription('sidebar.statusRunning · sidebar.statusAttention');
        expect(await link('idle')).not.toHaveAttribute('aria-describedby');
        // The dots come before the folder icon, in a slot as wide as a project row's,
        // and no dot is left at the row's end.
        const slot = both.querySelector('.row-status-dot')!.parentElement!;
        expect(slot.querySelector('svg')).not.toBeNull();
        const projectSlot = screen.getByRole('region', { name: 'nav.projects' }).querySelector('a[href="/p/a"] .MuiListItemIcon-root')!;
        expect(getComputedStyle(slot).minWidth).toBe(getComputedStyle(projectSlot).minWidth);
        expect(region.querySelector('[data-testid="rollup"]')).toBeNull();
    });

    it('limits older sessions while keeping urgent and selected sessions visible', async () => {
        const h = host([folder('f-app', '/home/me/app', 1)]);
        const threads = Array.from({ length: 7 }, (_, i) => ({ id: `t-${i}`, title: `Session ${i}`, status: i === 6 ? 'waiting' : 'idle', updated_at: `2026-10-${String(20 - i).padStart(2, '0')}T00:00:00Z` }));
        list.mockImplementation((path: string) => Promise.resolve({ data: path.endsWith('/threads') ? { threads } : { projects: [folder('f-app', '/home/me/app', 1)] }, response: new Response() }));
        show(h, '/f?path=%2Fhome%2Fme%2Fapp&session=t-5', { showWorkdirs: true });
        expect(await screen.findByText('Session 6')).toBeInTheDocument();
        expect(screen.getByText('Session 5')).toBeInTheDocument();
        const older = screen.getByRole('button', { name: /sidebar.showOlder/ });
        fireEvent.click(older);
        expect(screen.getByText('Session 4')).toBeInTheDocument();
    });
    it('puts one IM row first, with the bot count, when the host has IM, and leaves it out otherwise', async () => {
        const h = host([summary('a', 'Alpha', 0)]);
        const withIm: ProjectsHost = {
            ...h,
            paths: { ...h.paths, im: '/im' },
            im: { listBots: async () => [{ uuid: 'b1', name: 'A', platform: 'telegram', online: true }, { uuid: 'b2', name: 'B', platform: 'feishu', online: false }], listChats: async () => [] },
        };
        show(withIm, '/im');
        const row = await screen.findByRole('link', { name: /im\.title/ });
        expect(row).toHaveAttribute('href', '/im');
        expect(row).toHaveAttribute('aria-current', 'page');
        await waitFor(() => expect(row.textContent).toContain('im.bots'));
        // The IM row leads the sidebar, above Projects.
        const projects = screen.getByRole('region', { name: 'nav.projects' });
        expect(row.compareDocumentPosition(projects) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
        cleanup();
        show(h, '/p');
        await screen.findByRole('region', { name: 'nav.projects' });
        expect(screen.queryByRole('link', { name: /im\.title/ })).not.toBeInTheDocument();
    });
    it('lets the host name the IM row', async () => {
        const h = host([summary('a', 'Alpha', 0)]);
        const withIm: ProjectsHost = {
            ...h,
            paths: { ...h.paths, im: '/bots/overview' },
            im: { listBots: async () => [], listChats: async () => [] },
        };
        show(withIm, '/bots/overview', { imRow: { label: 'IM Bots' } });
        const row = await screen.findByRole('link', { name: /IM Bots/ });
        expect(row).toHaveAttribute('href', '/bots/overview');
        expect(row).toHaveAttribute('aria-current', 'page');
        // One entry: no separate Bind row.
        expect(screen.queryByRole('link', { name: /im\.title/ })).not.toBeInTheDocument();
    });
    it('dims a paused project, swaps its row icon for a pause mark and hides its dots', async () => {
        // A paused project still reports waiting threads (an interrupted turn
        // lands there), but nothing can run or be answered until it resumes.
        show(host([summary('a', 'Alpha', 2), { ...summary('g', 'Gamma', 3), paused: true }]), '/p');
        const projects = await screen.findByRole('region', { name: 'nav.projects' });
        const alpha = within(projects).getByRole('link', { name: /Alpha/ });
        const gamma = within(projects).getByRole('link', { name: /Gamma/ });
        // The paused row reads quieter; the active row does not.
        expect(gamma).toHaveStyle({ opacity: '0.45' });
        expect(alpha).not.toHaveStyle({ opacity: '0.45' });
        // Paused wins over the dots: Gamma waits too, yet shows nothing,
        // while the active Alpha keeps its waiting dot.
        expect(gamma.querySelector('.row-status-dot')).toHaveAttribute('data-state', 'idle');
        expect(alpha.querySelector('.row-status-dot')).toHaveAttribute('data-state', 'attention');
        // The row icon itself becomes the pause mark — uncolored, like every row icon.
        const pauseSvg = render(<Pause />).container.querySelector('svg')!;
        expect(gamma.querySelector('.MuiListItemIcon-root svg')!.innerHTML).toBe(pauseSvg.innerHTML);
        expect(gamma.querySelector('svg.MuiSvgIcon-colorWarning')).toBeNull();
        expect(alpha.querySelector('.MuiListItemIcon-root svg')!.innerHTML).not.toBe(pauseSvg.innerHTML);
        // Hovering the mark explains the pause.
        fireEvent.mouseOver(gamma.querySelector('.MuiListItemIcon-root > span:last-child')!);
        expect(await screen.findByText('sidebar.pausedTip')).toBeInTheDocument();
    });
    it('keeps the Workdirs section a plain tree: no view switch, no kanban', async () => {
        const h = host([folder('f-app', '/home/me/app', 1, 0)]);
        list.mockImplementation((path: string) => Promise.resolve({
            data: path.endsWith('/threads') ? { threads: [{ id: 't1', title: 'One', status: 'waiting', updated_at: '2026-10-22T00:00:00Z' }] } : { projects: [folder('f-app', '/home/me/app', 1, 0)] },
            response: new Response(),
        }));
        show(h, '/f?path=%2Fhome%2Fme%2Fapp', { showWorkdirs: true });
        const region = await screen.findByRole('region', { name: 'workdir.title' });
        expect(await within(region).findByRole('link', { name: /One/ })).toBeInTheDocument();
        expect(within(region).queryByRole('group')).not.toBeInTheDocument();
        expect(within(region).queryByRole('button', { name: /kanban|view/i })).not.toBeInTheDocument();
    });

    it('puts a project defaults gear before the "+" in the Projects header, and none in Workdirs', async () => {
        show(host([summary('a', 'Alpha', 0), ...folders]), '/p/a', { showWorkdirs: true });
        const projects = await screen.findByRole('region', { name: 'nav.projects' });
        const buttons = within(projects).getAllByRole('button').filter((b) => !b.classList.contains('row-pin'));
        expect(buttons.map((b) => b.getAttribute('aria-label'))).toEqual(['bookmarks.title', 'projectDefaults.open', 'projects.new']);
        fireEvent.click(buttons[1]);
        expect(screen.getByTestId('where')).toHaveTextContent('/p?defaults=1');
        const workdirs = screen.getByRole('region', { name: 'workdir.title' });
        expect(within(workdirs).queryByRole('button', { name: 'projectDefaults.open' })).toBeNull();
    });

    it('expands a section group to its rows, remembers the fold and links its header', async () => {
        const add = vi.fn();
        const sections: ProjectsSidebarSection[] = [{
            key: 'remote', title: 'remoteHosts.section',
            rows: [],
            groups: [{
                key: 'dev-box', title: 'Remote · dev-box', hint: 'alice@dev-box.lan:22', to: '/remote-hosts/dev-box',
                foldKey: 'dev-box',
                end: <span>2 remoteHosts.projectsCount</span>,
                action: { label: 'remoteHosts.chooseProjects', onClick: add },
                rows: [
                    { key: 'p1', label: 'payments-api', to: '/projects/dev-box~p1' },
                    { key: 'p2', label: 'docs', to: '/projects/dev-box~p2' },
                ],
            }],
        }];
        show(host([summary('a', 'Alpha', 0)]), '/remote-hosts/dev-box', { showProjects: false, sections });
        const region = screen.getByRole('region', { name: 'remoteHosts.section' });
        // The header is the same line as the Projects header, with its count
        // and its own "+" beside it.
        const header = within(region).getByRole('link', { name: 'Remote · dev-box' });
        expect(header).toHaveAttribute('href', '/remote-hosts/dev-box');
        expect(within(region).getByText('2 remoteHosts.projectsCount')).toBeInTheDocument();
        fireEvent.click(within(region).getByRole('button', { name: 'remoteHosts.chooseProjects' }));
        expect(add).toHaveBeenCalledTimes(1);
        // Open by default (the host is the open page); folding remembers it.
        expect(within(region).getByRole('link', { name: 'payments-api' })).toHaveAttribute('href', '/projects/dev-box~p1');
        fireEvent.click(within(region).getByRole('button', { name: /sidebar\.fold/ }));
        expect(localStorage.getItem('tingly-project.nav.group.dev-box')).toBe('folded');
        expect(within(region).queryByText('payments-api')).not.toBeInTheDocument();
        fireEvent.click(within(region).getByRole('button', { name: /sidebar\.unfold/ }));
        expect(await within(region).findByText('payments-api')).toBeInTheDocument();
    });

    it('keeps a remote host\'s projects out of Projects and lists them, live, under its group', async () => {
        // The server's merged list (D14): this box's project, and a remote
        // host's project and folder as `<host>~<id>` with their origin.
        const origin = { host_id: 'dev', host_name: 'dev-box', state: 'online' };
        const remote = { ...summary('dev~p1', 'payments-api', 1), origin };
        const remoteFolder = { ...folder('dev~f1', '/srv/app', 0, 1), origin };
        const sections: ProjectsSidebarSection[] = [{
            key: 'remote', title: 'remoteHosts.section', rows: [],
            groups: [{
                key: 'dev', title: 'dev-box', foldKey: 'dev',
                rows: [{ key: 'dev~p1', label: 'payments-api', to: '/p/dev~p1' }],
                live: {
                    chosen: [{ id: 'dev~p1', name: 'payments-api', type: 'project' }, { id: 'dev~f1', name: 'app', type: 'folder', path: '/srv/app' }],
                    projectTo: (id) => `/p/${id}`,
                    folderTo: (path) => `/f?path=${encodeURIComponent(path)}&host=dev`,
                    selectedProject: 'dev~p1',
                },
            }],
        }];
        show(host([summary('a', 'Alpha', 0), remote, remoteFolder]), '/p/dev~p1', { showWorkdirs: true, sections });
        const projects = await screen.findByRole('region', { name: 'nav.projects' });
        await waitFor(() => expect(projectNames(projects)).toEqual(['Alpha']));
        const region = screen.getByRole('region', { name: 'remoteHosts.section' });
        const row = await within(region).findByRole('link', { name: /payments-api/ });
        // The ordinary project page, by the remote id; its dots from the list.
        expect(row).toHaveAttribute('href', '/p/dev~p1');
        expect(row).toHaveAttribute('aria-current', 'page');
        expect(row.querySelector('.row-status-dot')).toHaveAttribute('data-state', 'attention');
        // A remote folder is a working-folder node on that host's folder page.
        expect(within(region).getByRole('link', { name: /app/ })).toHaveAttribute('href', '/f?path=%2Fsrv%2Fapp&host=dev');
        // Workdirs are this box's only.
        expect(within(screen.getByRole('region', { name: 'workdir.title' })).queryByText('app')).not.toBeInTheDocument();
    });

    it('offers a row to add projects when a group has none', async () => {
        const choose = vi.fn();
        const sections: ProjectsSidebarSection[] = [{
            key: 'remote', title: 'remoteHosts.section', rows: [],
            groups: [{
                key: 'gpu', title: 'Remote · gpu-rig', foldKey: 'gpu',
                emptyAction: { label: 'remoteHosts.addProjects', onClick: choose },
                rows: [],
            }],
        }];
        show(host([summary('a', 'Alpha', 0)]), '/p', { showProjects: false, sections });
        const region = screen.getByRole('region', { name: 'remoteHosts.section' });
        const addRow = within(region).getByRole('button', { name: 'remoteHosts.addProjects' });
        fireEvent.click(addRow);
        expect(choose).toHaveBeenCalledTimes(1);
        expect(within(region).queryByRole('link', { name: /projects\// })).not.toBeInTheDocument();
    });
});
