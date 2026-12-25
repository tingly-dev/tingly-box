import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Thread } from '../../../client';
import { ThreadsView } from './ThreadsView';

// Pins are saved on the backend now: the toggle POSTs, and the page shows the row at once.
const m = vi.hoisted(() => ({ post: vi.fn() }));
vi.mock('../../../client', async (actual) => ({
    ...(await actual<typeof import('../../../client')>()),
    api: { POST: m.post },
    unwrap: (r: unknown) => Promise.resolve(r),
}));

vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string, o?: { count?: number }) => (o?.count != null ? `${key}:${o.count}` : key), i18n: { language: 'en' } }) }));
afterEach(() => {
    cleanup();
    localStorage.clear();
    m.post.mockClear();
});

const th = (id: string, title: string, status: string, over: Partial<Thread> = {}) => ({ id, title, status, updated_at: '2026-10-22T00:00:00Z', ...over }) as Thread;
const sessions = [
    th('a', 'Dark mode', 'waiting', { wait_reason: 'Approve npm test' }),
    th('b', 'Fix links', 'working', { running_tasks: 2 }),
    th('c', 'README intro', 'ready'),
    th('d', 'Old rename', 'resolved', { archived_at: '2026-10-01T00:00:00Z' }),
];
// A working directory's groups: ready folds into idle, archived is its own.
const groups = [{ key: 'waiting', label: 'Waiting' }, { key: 'working', label: 'Working' }, { key: 'idle', label: 'Done' }, { key: 'archived', label: 'Archived', collapsed: true }];
const groupOf = (s: Thread) => (s.archived_at ? 'archived' : s.status === 'ready' ? 'idle' : s.status);
const view = (over: Partial<React.ComponentProps<typeof ThreadsView>> = {}) => (
    <ThreadsView scope="folder-1" threads={sessions} onOpen={vi.fn()} groups={groups} groupOf={groupOf} countLabel={(n) => `${n} sessions`} empty="none" {...over} />
);
/** Renders the view; `search` re-renders it with the page's search query, as the Overview's field passes it. */
const show = (over: Partial<React.ComponentProps<typeof ThreadsView>> = {}) => {
    const r = render(view(over));
    return { ...r, search: (query: string) => r.rerender(view({ ...over, query })) };
};

describe('ThreadsView with a working directory\'s groups', () => {
    it('has the toolbar a project has: the count, the tasks chip and List | Board', () => {
        show();
        expect(screen.getByText('4 sessions')).toBeInTheDocument();
        expect(screen.getByRole('button', { name: 'thread.tasksBadge:2' })).toBeInTheDocument();
        expect(screen.getByRole('button', { name: 'overview.view.list' })).toHaveAttribute('aria-pressed', 'true');
        expect(screen.getByRole('button', { name: 'overview.view.board' })).toBeInTheDocument();
    });

    it('lists by the groups it was given, folding the collapsed ones', () => {
        show();
        expect(screen.getByRole('region', { name: 'Waiting' })).toBeInTheDocument();
        expect(within(screen.getByRole('region', { name: 'Done' })).getByText('README intro')).toBeInTheDocument();
        // The archived group is folded until opened.
        expect(screen.getByRole('region', { name: 'Archived' })).toBeInTheDocument();
    });

    it('switches to a board of the same groups, with pins, as a project does', () => {
        show();
        fireEvent.click(screen.getByRole('button', { name: 'overview.view.board' }));
        expect(screen.getByRole('group', { name: 'Waiting' })).toBeInTheDocument();
        expect(screen.getByRole('group', { name: 'Done' })).toBeInTheDocument();
        fireEvent.click(within(screen.getByRole('group', { name: 'Waiting' })).getByRole('button', { name: 'overview.pin' }));
        expect(m.post).toHaveBeenCalledWith('/api/v1/projects/threads/{id}/pin', { params: { path: { id: 'a' } } });
        expect(screen.getByRole('group', { name: 'overview.pinned' })).toBeInTheDocument();
    });

    it('pins from the list too: a star on each row, pinned rows in one section on top, shared with the board', () => {
        // The star is a keyboard-reachable button of the row; it must not open the thread.
        const onOpen = vi.fn();
        show({ onOpen });
        const star = within(screen.getByRole('region', { name: 'Done' })).getByRole('button', { name: 'overview.pin' });
        fireEvent.click(star);
        expect(onOpen).not.toHaveBeenCalled();
        expect(m.post).toHaveBeenCalledWith('/api/v1/projects/threads/{id}/pin', { params: { path: { id: 'c' } } });
        // The pinned row leaves its group for the section above every group, and keeps a lit star that unpins.
        const pinned = screen.getByRole('region', { name: 'overview.pinned' });
        expect(within(pinned).getByText('README intro')).toBeInTheDocument();
        expect(screen.queryByRole('region', { name: 'Done' })).not.toBeInTheDocument();
        const regions = screen.getAllByRole('region').map((r) => r.getAttribute('aria-label'));
        expect(regions[0]).toBe('overview.pinned');
        // The board shows the same pin.
        fireEvent.click(screen.getByRole('button', { name: 'overview.view.board' }));
        expect(within(screen.getByRole('group', { name: 'overview.pinned' })).getByText('README intro')).toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', { name: 'overview.view.list' }));
        fireEvent.click(within(screen.getByRole('region', { name: 'overview.pinned' })).getByRole('button', { name: 'overview.unpin' }));
        expect(m.post).toHaveBeenLastCalledWith('/api/v1/projects/threads/{id}/unpin', { params: { path: { id: 'c' } } });
        expect(screen.queryByRole('region', { name: 'overview.pinned' })).not.toBeInTheDocument();
        expect(within(screen.getByRole('region', { name: 'Done' })).getByText('README intro')).toBeInTheDocument();
    });

    it('reads its pins from the server, newest first, without saving anything', () => {
        const pinned = sessions.map((s) => (s.id === 'c' ? { ...s, pinned_at: '2026-10-01T00:00:00Z' } : s.id === 'a' ? { ...s, pinned_at: '2026-10-02T00:00:00Z' } : s));
        render(<ThreadsView scope="folder-2" threads={pinned} onOpen={vi.fn()} groups={groups} groupOf={groupOf} countLabel={(n) => `${n} sessions`} empty="none" />);
        const section = screen.getByRole('region', { name: 'overview.pinned' });
        expect(within(section).getAllByText(/README intro|Dark mode/).map((e) => e.textContent)).toEqual([expect.stringContaining('Dark mode'), expect.stringContaining('README intro')]);
        expect(m.post).not.toHaveBeenCalled();
    });

    it('sends a browser\'s old pins once, then drops the old key', async () => {
        localStorage.setItem('tingly-project.overview.pinned.legacy-1', JSON.stringify(['c']));
        render(<ThreadsView scope="legacy-1" threads={sessions} onOpen={vi.fn()} groups={groups} groupOf={groupOf} countLabel={(n) => `${n} sessions`} empty="none" />);
        await waitFor(() => expect(m.post).toHaveBeenCalledWith('/api/v1/projects/threads/{id}/pin', { params: { path: { id: 'c' } } }));
        await waitFor(() => expect(localStorage.getItem('tingly-project.overview.pinned.legacy-1')).toBeNull());
    });

    it('puts a row back and says why when the save fails', async () => {
        m.post.mockRejectedValueOnce(new Error('offline'));
        show();
        fireEvent.click(within(screen.getByRole('region', { name: 'Done' })).getByRole('button', { name: 'overview.pin' }));
        await waitFor(() => expect(screen.queryByRole('region', { name: 'overview.pinned' })).not.toBeInTheDocument());
        expect(within(screen.getByRole('region', { name: 'Done' })).getByText('README intro')).toBeInTheDocument();
    });

    it('shows the checkbox, not the star, on a row in the select mode', () => {
        show({ bulk: { resolve: vi.fn(), archive: vi.fn() } });
        fireEvent.click(screen.getByRole('button', { name: 'overview.select' }));
        expect(screen.queryByRole('button', { name: 'overview.pin' })).not.toBeInTheDocument();
    });

    it('takes the line under a title from the page', () => {
        show({ subtitle: (s) => (s.wait_reason ? `reason: ${s.wait_reason}` : undefined) });
        expect(screen.getByText('reason: Approve npm test')).toBeInTheDocument();
    });

    it('opens a session from its row and marks the open one', () => {
        const onOpen = vi.fn();
        show({ onOpen, selectedId: 'b' });
        fireEvent.click(screen.getByText('Fix links'));
        expect(onOpen).toHaveBeenCalledWith('b');
    });

    it('says so when there is nothing, in the list and on the board', () => {
        show({ threads: [] });
        expect(screen.getByText('none')).toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', { name: 'overview.view.board' }));
        expect(screen.getByText('none')).toBeInTheDocument();
    });
});

describe('ThreadsView with the default project groups', () => {
    it('files an archived thread under its own collapsed group', () => {
        render(
            <ThreadsView scope="p1" threads={sessions} onOpen={vi.fn()} countLabel={(n) => `${n} threads`} empty="none" />,
        );
        // The archived group holds the thread, folded until opened.
        expect(screen.getByRole('region', { name: 'overview.group.archived' })).toBeInTheDocument();
        expect(screen.getByText('Old rename')).not.toBeVisible();
    });

    it('gives the board an archived section, apart from the statuses', () => {
        render(
            <ThreadsView scope="p1" threads={sessions} onOpen={vi.fn()} countLabel={(n) => `${n} threads`} empty="none" />,
        );
        fireEvent.click(screen.getByRole('button', { name: 'overview.view.board' }));
        const archived = screen.getByRole('group', { name: 'overview.group.archived' });
        expect(within(archived).getByText('Old rename')).toBeInTheDocument();
        expect(within(screen.getByRole('group', { name: 'overview.group.waiting' })).queryByText('Old rename')).not.toBeInTheDocument();
    });
});

describe('ThreadsView with the select mode', () => {
    it('never archives a thread outside the supplied groups on Select All', () => {
        const bulk = { resolve: vi.fn(), archive: vi.fn() };
        show({ bulk, groups: groups.slice(0, 1) });
        fireEvent.click(screen.getByRole('button', { name: 'overview.select' }));
        fireEvent.click(screen.getByRole('button', { name: 'overview.selectAll' }));
        fireEvent.click(screen.getByRole('button', { name: 'overview.bulkArchive' }));
        expect(bulk.archive).toHaveBeenCalledWith(['a']);
    });

    it.each(['list', 'board'])('toggles just the matching group and preserves other picks on the %s', (view) => {
        const bulk = { resolve: vi.fn(), archive: vi.fn() };
        const { search } = show({ bulk, threads: [
            th('a', 'API 缓存', 'waiting'), th('b', 'api 文档', 'waiting'), th('c', 'UI', 'waiting'),
            th('d', 'API 客户端', 'working'), th('e', 'API 历史', 'ready'), th('f', 'API 存档', 'ready', { archived_at: '2026-10-01' }),
        ], groups: groups.filter((g) => g.key !== 'idle') });
        fireEvent.click(screen.getByRole('button', { name: `overview.view.${view}` }));
        search('  Pi ');
        expect(screen.queryByText('UI')).not.toBeInTheDocument();
        expect(screen.queryByText('API 历史')).not.toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', { name: 'overview.select' }));
        fireEvent.click(screen.getByText('API 客户端'));
        fireEvent.click(screen.getByText('API 缓存'));
        const group = within(screen.getByRole(view === 'list' ? 'region' : 'group', { name: 'Waiting' }));
        const check = group.getByRole('checkbox', { name: 'overview.selectGroup' });
        expect(check).toHaveAttribute('aria-checked', 'mixed');
        fireEvent.click(check);
        expect(check).toBeChecked();
        expect(screen.getByText('overview.selectedCount:3')).toBeInTheDocument();
        fireEvent.click(check);
        expect(check).not.toBeChecked();
        expect(screen.getByText('overview.selectedCount:1')).toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', { name: 'overview.bulkResolve' }));
        expect(bulk.resolve).toHaveBeenCalledWith(['d']);
    });

    it('clears hidden picks, handles no matches and cancels without acting', () => {
        const bulk = { resolve: vi.fn(), archive: vi.fn() };
        const { search } = show({ bulk });
        fireEvent.click(screen.getByRole('button', { name: 'overview.select' }));
        fireEvent.click(screen.getByRole('button', { name: 'overview.selectAll' }));
        search('Approve npm test');
        expect(screen.getByText('overview.noMatches')).toBeInTheDocument();
        expect(screen.getByRole('button', { name: 'overview.bulkArchive' })).toBeDisabled();
        search('');
        expect(screen.getByText('overview.selectedCount:0')).toBeInTheDocument();
        fireEvent.click(screen.getByText('Dark mode'));
        fireEvent.click(screen.getByRole('button', { name: 'common.cancel' }));
        expect(screen.queryByRole('checkbox')).not.toBeInTheDocument();
        expect(bulk.archive).not.toHaveBeenCalled();
    });

    it('offers selecting only when the page can bulk-act, and picks rows by click', () => {
        const bulk = { resolve: vi.fn(), archive: vi.fn() };
        const threads = [th('a', 'Dark mode', 'waiting'), th('b', 'Fix links', 'working'), th('c', 'Old', 'resolved', { archived_at: '2026-10-01T00:00:00Z' })];
        render(<ThreadsView scope="p1" threads={threads} onOpen={vi.fn()} countLabel={(n) => `${n} threads`} empty="none" bulk={bulk} />);
        // The select mode is off: no checkboxes, opens work as before.
        expect(screen.queryByRole('checkbox')).not.toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', { name: 'overview.select' }));
        // Archived threads are not pickable.
        expect(screen.getAllByRole('checkbox', { name: '' })).toHaveLength(2);
        fireEvent.click(screen.getByText('Dark mode'));
        fireEvent.click(screen.getByText('Fix links'));
        expect(screen.getByText('overview.selectedCount:2')).toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', { name: 'overview.bulkArchive' }));
        expect(bulk.archive).toHaveBeenCalledWith(['a', 'b']);
        expect(bulk.resolve).not.toHaveBeenCalled();
        // The action leaves the select mode.
        expect(screen.queryByRole('checkbox')).not.toBeInTheDocument();
    });

    it('shift-click picks the range in screen order, across groups, skipping a folded one', () => {
        const bulk = { resolve: vi.fn(), archive: vi.fn() };
        const lanes = [{ key: 'waiting', label: 'Waiting' }, { key: 'resolved', label: 'Resolved', collapsed: true }, { key: 'working', label: 'Working' }];
        const threads = [th('a', 'Alpha', 'waiting'), th('b', 'Bravo', 'waiting'), th('h', 'Hidden', 'resolved'), th('c', 'Charlie', 'working'), th('d', 'Delta', 'working')];
        render(<ThreadsView scope="p1" threads={threads} onOpen={vi.fn()} groups={lanes} countLabel={(n) => `${n} threads`} empty="none" bulk={bulk} />);
        fireEvent.click(screen.getByRole('button', { name: 'overview.select' }));
        fireEvent.click(screen.getByText('Bravo'));
        fireEvent.click(screen.getByText('Delta'), { shiftKey: true });
        expect(screen.getByText('overview.selectedCount:3')).toBeInTheDocument();
        // Backward from the new anchor, the range takes the anchor's state: Charlie..Delta picked, so Alpha joins.
        fireEvent.click(screen.getByText('Alpha'), { shiftKey: true });
        expect(screen.getByText('overview.selectedCount:4')).toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', { name: 'overview.bulkArchive' }));
        expect([...bulk.archive.mock.calls[0][0]].sort()).toEqual(['a', 'b', 'c', 'd']);
    });

    it('resolves the picked threads and never counts the archived ones', () => {
        const bulk = { resolve: vi.fn(), archive: vi.fn() };
        const threads = [th('a', 'Dark mode', 'waiting'), th('c', 'Old', 'resolved', { archived_at: '2026-10-01T00:00:00Z' })];
        render(<ThreadsView scope="p1" threads={threads} onOpen={vi.fn()} countLabel={(n) => `${n} threads`} empty="none" bulk={bulk} />);
        fireEvent.click(screen.getByRole('button', { name: 'overview.select' }));
        fireEvent.click(screen.getByRole('button', { name: 'overview.selectAll' }));
        expect(screen.getByText('overview.selectedCount:1')).toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', { name: 'overview.bulkResolve' }));
        expect(bulk.resolve).toHaveBeenCalledWith(['a']);
    });

    it('shows a running pinned thread\'s spinner in its star\'s slot, in the list and on the board', () => {
        // The pinned section hides the status group, so the star's slot says the thread is running.
        const queued = th('q', 'Queued one', 'working', { queued: true });
        const pinned = (list: Thread[]) => list.map((s) => (['b', 'c', 'q'].includes(s.id) ? { ...s, pinned_at: '2026-10-01T00:00:00Z' } : s));
        show({ threads: pinned([...sessions, queued]) });
        const check = (scope: HTMLElement) => {
            const running = within(scope).getByRole('button', { name: 'overview.pinnedWorking' });
            // The spinner shows at rest; the star stays in the button for hover and focus, which reveal it to toggle.
            expect(running.querySelector('.pin-spin')).not.toBeNull();
            expect(running.querySelector('.pin-icon')).not.toBeNull();
            fireEvent.click(running);
            expect(m.post).toHaveBeenLastCalledWith('/api/v1/projects/threads/{id}/unpin', { params: { path: { id: 'b' } } });
            // A pinned thread at rest, or queued and not started, keeps the plain star.
            expect(within(scope).getAllByRole('button', { name: 'overview.unpin' })).toHaveLength(2);
            for (const b of within(scope).getAllByRole('button', { name: 'overview.unpin' })) expect(b.querySelector('.pin-spin')).toBeNull();
        };
        check(screen.getByRole('region', { name: 'overview.pinned' }));
        cleanup();
        // A fresh mount, as a reload: the server's pins are back.
        show({ threads: pinned([...sessions, queued]) });
        fireEvent.click(screen.getByRole('button', { name: 'overview.view.board' }));
        check(screen.getByRole('group', { name: 'overview.pinned' }));
    });

    it('keeps the toolbar without the select mode when the page cannot bulk-act', () => {
        render(<ThreadsView scope="p1" threads={[th('a', 'Dark mode', 'waiting')]} onOpen={vi.fn()} countLabel={(n) => `${n} threads`} empty="none" />);
        expect(screen.queryByRole('button', { name: 'overview.select' })).not.toBeInTheDocument();
    });
});

describe('ThreadsView folding its groups', () => {
    const FOLDS = 'tingly-project.overview.folds.v1.p1';
    const threads = [
        th('a', 'Dark mode', 'waiting'), th('b', 'Fix links', 'working'), th('e', 'Tidy docs', 'idle'),
        th('d', 'Shipped', 'resolved'), th('f', 'Old rename', 'resolved', { archived_at: '2026-10-01T00:00:00Z' }),
    ];
    const view = (over: Partial<React.ComponentProps<typeof ThreadsView>> = {}) => (
        <ThreadsView scope="p1" threads={threads} onOpen={vi.fn()} countLabel={(n) => `${n} threads`} empty="none" {...over} />
    );
    const header = (name: string) => screen.getByRole('button', { name });
    const board = () => fireEvent.click(screen.getByRole('button', { name: 'overview.view.board' }));

    it('starts with Resolved and Archived folded and the other groups open, in the list and on the board', () => {
        render(view());
        expect(header('overview.group.waiting 1')).toHaveAttribute('aria-expanded', 'true');
        expect(header('overview.group.resolved 1')).toHaveAttribute('aria-expanded', 'false');
        expect(header('overview.group.archived 1')).toHaveAttribute('aria-expanded', 'false');
        expect(screen.getByText('Shipped')).not.toBeVisible();
        expect(screen.getByText('Dark mode')).toBeVisible();
        board();
        expect(header('overview.group.resolved 1')).toHaveAttribute('aria-expanded', 'false');
        expect(header('overview.group.working 1')).toHaveAttribute('aria-expanded', 'true');
        expect(screen.getByText('Shipped')).not.toBeVisible();
    });

    it('toggles from the whole header row by click, Enter and Space, with aria-controls on the cards', async () => {
        render(view());
        board();
        const resolved = header('overview.group.resolved 1');
        const cards = document.getElementById(resolved.getAttribute('aria-controls') ?? '');
        expect(cards).toContainElement(screen.getByText('Shipped'));
        fireEvent.click(resolved);
        expect(resolved).toHaveAttribute('aria-expanded', 'true');
        expect(screen.getByText('Shipped')).toBeVisible();
        fireEvent.keyDown(resolved, { key: 'Enter' });
        expect(resolved).toHaveAttribute('aria-expanded', 'false');
        fireEvent.keyDown(resolved, { key: ' ' });
        expect(resolved).toHaveAttribute('aria-expanded', 'true');
        // Any group folds, not only the finished ones, and the count stays on the folded header.
        fireEvent.click(header('overview.group.working 1'));
        expect(header('overview.group.working 1')).toHaveAttribute('aria-expanded', 'false');
        // The fold is a short transition; the cards leave the page when it ends.
        await waitFor(() => expect(screen.getByText('Fix links')).not.toBeVisible());
    });

    it('remembers the choice across a reload, shared by the list and the board, and per scope', () => {
        const first = render(view());
        fireEvent.click(header('overview.group.resolved 1'));
        fireEvent.click(header('overview.group.idle 1'));
        expect(JSON.parse(localStorage.getItem(FOLDS) ?? '{}')).toEqual({ resolved: false, idle: true });
        first.unmount();
        render(view());
        expect(header('overview.group.resolved 1')).toHaveAttribute('aria-expanded', 'true');
        expect(header('overview.group.idle 1')).toHaveAttribute('aria-expanded', 'false');
        board();
        expect(header('overview.group.idle 1')).toHaveAttribute('aria-expanded', 'false');
        cleanup();
        render(view({ scope: 'p2' }));
        expect(header('overview.group.idle 1')).toHaveAttribute('aria-expanded', 'true');
    });

    it('lives with a broken stored value', () => {
        localStorage.setItem(FOLDS, '[1,"x"]');
        render(view());
        expect(header('overview.group.resolved 1')).toHaveAttribute('aria-expanded', 'false');
        localStorage.setItem(FOLDS, '{"resolved":"yes","idle":true}');
        cleanup();
        render(view());
        expect(header('overview.group.resolved 1')).toHaveAttribute('aria-expanded', 'false');
        expect(header('overview.group.idle 1')).toHaveAttribute('aria-expanded', 'false');
    });

    it('keeps a folded group folded while threads arrive, and its count follows', () => {
        const { rerender } = render(view());
        board();
        expect(header('overview.group.resolved 1')).toHaveAttribute('aria-expanded', 'false');
        rerender(view({ threads: [...threads, th('g', 'Another shipped', 'resolved'), th('h', 'More work', 'working')] }));
        expect(header('overview.group.resolved 2')).toHaveAttribute('aria-expanded', 'false');
        expect(screen.getByText('Another shipped')).not.toBeVisible();
        expect(header('overview.group.working 2')).toHaveAttribute('aria-expanded', 'true');
        // A group the user folded stays folded too.
        fireEvent.click(header('overview.group.working 2'));
        rerender(view({ threads: [...threads, th('i', 'Third', 'working')] }));
        expect(header('overview.group.working 2')).toHaveAttribute('aria-expanded', 'false');
    });

    it('shows a folded group\'s waiting threads on its heading, in the list and on the board', () => {
        const pinned = [th('a', 'Dark mode', 'waiting', { pinned_at: '2026-10-02T00:00:00Z' }), th('b', 'Needs a look', 'failed', { pinned_at: '2026-10-01T00:00:00Z' }), th('c', 'Fix links', 'working')];
        localStorage.setItem(FOLDS, JSON.stringify({ pinned: true }));
        render(view({ threads: pinned }));
        board();
        const heading = header('overview.pinned 2 · overview.needsYouIn:2');
        expect(heading).toHaveAttribute('aria-expanded', 'false');
        expect(within(heading).getByTitle('overview.needsYouIn:2')).toBeInTheDocument();
        // Open, the cards say it themselves.
        fireEvent.click(heading);
        expect(header('overview.pinned 2')).toBeInTheDocument();
    });

    it('holds a folded-by-default group open for the thread that is open in it, unless the user folded it', () => {
        render(view({ selectedId: 'd' }));
        expect(header('overview.group.resolved 1')).toHaveAttribute('aria-expanded', 'true');
        fireEvent.click(header('overview.group.resolved 1'));
        expect(header('overview.group.resolved 1')).toHaveAttribute('aria-expanded', 'false');
    });

    it('folds and unfolds every group from the toolbar', () => {
        render(view());
        fireEvent.click(screen.getByRole('button', { name: 'overview.collapseAll' }));
        for (const k of ['waiting', 'working', 'idle', 'resolved', 'archived']) {
            expect(header(`overview.group.${k} 1`)).toHaveAttribute('aria-expanded', 'false');
        }
        fireEvent.click(screen.getByRole('button', { name: 'overview.expandAll' }));
        for (const k of ['waiting', 'working', 'idle', 'resolved', 'archived']) {
            expect(header(`overview.group.${k} 1`)).toHaveAttribute('aria-expanded', 'true');
        }
        expect(screen.getByRole('button', { name: 'overview.collapseAll' })).toBeInTheDocument();
    });
});

describe('ThreadsView ordering inside a group', () => {
    // Loaded oldest first, as threads that turned active after the page loaded
    // (or arrived over the event stream) stand in the list.
    const list = [
        th('old', 'Old work', 'working', { updated_at: '2026-10-20T00:00:00Z' }),
        th('new', 'New work', 'working', { updated_at: '2026-10-22T09:00:00Z' }),
        th('mid', 'Mid work', 'working', { updated_at: '2026-10-21T00:00:00Z' }),
        // A later instant written with an offset still sorts by the instant, not the text.
        th('tz', 'Zoned work', 'working', { updated_at: '2026-10-22T12:00:00+08:00' }),
        th('r', 'Ready one', 'ready', { updated_at: '2026-10-19T00:00:00Z' }),
    ];
    const titles = (el: HTMLElement) => within(el).getAllByText(/ work$/).map((n) => n.textContent);
    const view = (threads = list) => render(<ThreadsView scope="order" threads={threads} onOpen={vi.fn()} countLabel={(n) => `${n}`} empty="none" />);

    it('puts the most recently updated thread first, in the list and on the board', () => {
        view();
        expect(titles(screen.getByRole('region', { name: 'overview.group.working' }))).toEqual(['New work', 'Zoned work', 'Mid work', 'Old work']);
        fireEvent.click(screen.getByRole('button', { name: 'overview.view.board' }));
        expect(titles(screen.getByRole('group', { name: 'overview.group.working' }))).toEqual(['New work', 'Zoned work', 'Mid work', 'Old work']);
    });

    it('moves a thread up only when its update time changes, and keeps ties in place', () => {
        const tie = [th('x', 'X work', 'working'), th('y', 'Y work', 'working'), th('z', 'Z work', 'working')];
        const { rerender } = view(tie);
        const region = () => screen.getByRole('region', { name: 'overview.group.working' });
        expect(titles(region())).toEqual(['X work', 'Y work', 'Z work']);
        // Streaming a turn re-sends the thread with the same time: nothing moves.
        rerender(<ThreadsView scope="order" threads={[tie[0], { ...tie[1], title: 'Y work' }, tie[2]]} onOpen={vi.fn()} countLabel={(n) => `${n}`} empty="none" />);
        expect(titles(region())).toEqual(['X work', 'Y work', 'Z work']);
        rerender(<ThreadsView scope="order" threads={[tie[0], tie[1], { ...tie[2], updated_at: '2026-10-23T00:00:00Z' }]} onOpen={vi.fn()} countLabel={(n) => `${n}`} empty="none" />);
        expect(titles(region())).toEqual(['Z work', 'X work', 'Y work']);
    });

    it('keeps pinned threads on top in pin order, whatever their update time', () => {
        // Pins live on the thread (pinned_at); the latest pin comes first.
        view(list.map((x) => x.id === 'old' ? { ...x, pinned_at: '2026-10-02T00:00:00Z' } : x.id === 'mid' ? { ...x, pinned_at: '2026-10-01T00:00:00Z' } : x));
        expect(titles(screen.getByRole('region', { name: 'overview.pinned' }))).toEqual(['Old work', 'Mid work']);
        expect(titles(screen.getByRole('region', { name: 'overview.group.working' }))).toEqual(['New work', 'Zoned work']);
    });
});
