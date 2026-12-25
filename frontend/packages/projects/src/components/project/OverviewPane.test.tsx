import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Thread, ThreadEvent } from '../../client';
import { OverviewPane } from './OverviewPane';

const m = vi.hoisted(() => ({ ops: vi.fn(), finish: vi.fn(), archiveSession: vi.fn(), post: vi.fn() }));
vi.mock('./threadOps', () => ({ threadOps: (id: string) => { m.ops(id); return { finish: m.finish, archiveSession: m.archiveSession }; } }));
// Pins are the thread's, saved on the backend; the toggle POSTs.
vi.mock('../../client', async (actual) => ({
    ...(await actual<typeof import('../../client')>()),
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
const threads = [
    th('w1', 'Pick a backoff', 'waiting', { wait_reason: 'Which one?' }),
    th('w2', 'Approve the plan', 'waiting'),
    th('f1', 'Broken build', 'failed'),
    th('r1', 'Cache keys', 'ready'),
    th('k1', 'SDK retries', 'working'),
    th('d1', 'Old tracing', 'resolved'),
];

const show = (onOpen = vi.fn(), selectedId?: string, list: Thread[] = threads) => render(<OverviewPane projectId="p" threads={list} onOpen={onOpen} libraryKey={0} selectedId={selectedId} />);
const lane = (status: string) => screen.getByRole('group', { name: `overview.group.${status}` });
// The card's own button carries no aria-label; the pin star on it does. Folded lanes (Resolved) still hold their cards.
const cards = (status: string) => within(lane(status)).getAllByRole('button', { hidden: true }).filter((b) => b.getAttribute('aria-label') == null);

describe('OverviewPane view', () => {
    it('starts as the status list and switches to a board with a lane per status', () => {
        show();
        expect(screen.getByRole('button', { name: 'overview.view.list' })).toHaveAttribute('aria-pressed', 'true');
        expect(screen.getByRole('region', { name: 'overview.group.waiting' })).toBeInTheDocument();
        expect(screen.queryByRole('group', { name: 'overview.group.waiting' })).not.toBeInTheDocument();
        // One board, not two orientations: the switch is List | Board.
        expect(screen.getAllByRole('button').filter((b) => (b.getAttribute('aria-label') ?? '').startsWith('overview.view.')).map((b) => b.getAttribute('aria-label'))).toEqual(['overview.view.list', 'overview.view.board']);

        fireEvent.click(screen.getByRole('button', { name: 'overview.view.board' }));
        expect(localStorage.getItem('tingly-project.overview.view')).toBe('board');
        expect(screen.getByRole('button', { name: 'overview.view.board' })).toHaveAttribute('aria-pressed', 'true');
        for (const [status, titles] of Object.entries({ waiting: ['Pick a backoff', 'Approve the plan'], failed: ['Broken build'], ready: ['Cache keys'], working: ['SDK retries'], resolved: ['Old tracing'] })) {
            expect(cards(status).map((b) => b.textContent)).toEqual(titles.map((x) => expect.stringContaining(x)));
        }
        // A status with no threads has no lane.
        expect(screen.queryByRole('group', { name: 'overview.group.idle' })).not.toBeInTheDocument();
        // The wait reason shows on the card, as in the list.
        expect(within(lane('waiting')).getByText('Which one?')).toBeInTheDocument();
        // Lanes follow the statuses: what runs first, then what needs the user, then what waits for review.
        expect(screen.getAllByRole('group').map((g) => g.getAttribute('aria-label'))).toEqual(['overview.by.label', 'overview.view.label', 'overview.group.working', 'overview.group.waiting', 'overview.group.ready', 'overview.group.failed', 'overview.group.resolved']);
    });

    it('never scrolls sideways: the pane clips x and the board is one width-bound grid', () => {
        localStorage.setItem('tingly-project.overview.view', 'board');
        const { container } = show();
        const board = container.querySelector('[data-board]') as HTMLElement;
        expect(getComputedStyle(board).overflowX).toBe('hidden');
        expect(getComputedStyle(board.parentElement as HTMLElement).overflowX).toBe('hidden');
        expect(getComputedStyle(board.parentElement as HTMLElement).overflowY).toBe('auto');
    });

    it.each(['kanban', 'vertical', 'horizontal'])('reads the old %s choice as the board', (old) => {
        localStorage.setItem('tingly-project.overview.view', old);
        show();
        expect(screen.getByRole('button', { name: 'overview.view.board' })).toHaveAttribute('aria-pressed', 'true');
    });

    it('remembers the choice and offers it only in the Threads view, outside the Tab row', () => {
        localStorage.setItem('tingly-project.overview.view', 'board');
        show();
        expect(screen.getByRole('button', { name: 'overview.view.board' })).toHaveAttribute('aria-pressed', 'true');
        expect(lane('failed')).toBeInTheDocument();
        // The tabs row holds tabs and nothing else: a narrow pane cannot squeeze one out for a control.
        const tabs = screen.getByRole('tablist');
        expect(within(tabs.parentElement!.parentElement!).queryByRole('group', { name: 'overview.view.label' })).not.toBeInTheDocument();
        fireEvent.click(screen.getByRole('tab', { name: 'overview.library' }));
        expect(screen.queryByRole('group', { name: 'overview.view.label' })).not.toBeInTheDocument();
    });

    it('opens a thread from a card as from a row, and marks the open one', () => {
        localStorage.setItem('tingly-project.overview.view', 'board');
        const onOpen = vi.fn();
        show(onOpen, 'k1');
        fireEvent.click(within(lane('working')).getByText('SDK retries'));
        expect(onOpen).toHaveBeenCalledWith('k1');
        expect(cards('working')[0]).toHaveAttribute('aria-current', 'page');
        const other = cards('failed')[0];
        fireEvent.keyDown(other, { key: 'Enter' });
        expect(onOpen).toHaveBeenLastCalledWith('f1');
        expect(other).not.toHaveAttribute('aria-current');
    });

    it('pins cards to the section above every status, newest first, without opening them', async () => {
        localStorage.setItem('tingly-project.overview.view', 'board');
        const onOpen = vi.fn();
        show(onOpen);
        // The second waiting card's star: pin it.
        fireEvent.click(within(lane('waiting')).getAllByRole('button', { name: 'overview.pin' })[1]);
        expect(onOpen).not.toHaveBeenCalled();
        expect(m.post).toHaveBeenLastCalledWith('/api/v1/projects/threads/{id}/pin', { params: { path: { id: 'w2' } } });
        // It leaves its status for the pinned section, which sits above every group.
        const pinnedLane = () => screen.getByRole('group', { name: 'overview.pinned' });
        expect(within(pinnedLane()).getAllByRole('button').filter((b) => b.getAttribute('aria-label') == null).map((b) => b.textContent)).toEqual([expect.stringContaining('Approve the plan')]);
        expect(screen.getAllByRole('group').map((g) => g.getAttribute('aria-label'))).toEqual(['overview.by.label', 'overview.view.label', 'overview.pinned', 'overview.group.working', 'overview.group.waiting', 'overview.group.ready', 'overview.group.failed', 'overview.group.resolved']);
        // A second pin, from another status, joins above it: newest pin first. The pause keeps the
        // two client stamps apart; they are the row's order until the server's values come back.
        await new Promise((resolve) => setTimeout(resolve, 5));
        fireEvent.click(within(lane('failed')).getByRole('button', { name: 'overview.pin' }));
        expect(m.post).toHaveBeenLastCalledWith('/api/v1/projects/threads/{id}/pin', { params: { path: { id: 'f1' } } });
        expect(within(pinnedLane()).getAllByRole('button').filter((b) => b.getAttribute('aria-label') == null).map((b) => b.textContent)).toEqual([expect.stringContaining('Broken build'), expect.stringContaining('Approve the plan')]);
        // The status the pinned card left, now empty, disappears; the rest keep their order.
        expect(cards('waiting').map((b) => b.textContent)).toEqual([expect.stringContaining('Pick a backoff')]);
        expect(screen.queryByRole('group', { name: 'overview.group.failed' })).not.toBeInTheDocument();
        // A fresh mount, as a browser reload, reads the stored pins back from the server (newest first).
        cleanup();
        const saved = threads.map((t) => (t.id === 'w2' ? { ...t, pinned_at: '2026-11-01T00:00:00Z' } : t.id === 'f1' ? { ...t, pinned_at: '2026-11-02T00:00:00Z' } : t));
        show(vi.fn(), undefined, saved);
        expect(within(pinnedLane()).getAllByRole('button').filter((b) => b.getAttribute('aria-label') == null).map((b) => b.textContent)).toEqual([expect.stringContaining('Broken build'), expect.stringContaining('Approve the plan')]);
        expect(within(pinnedLane()).getAllByRole('button', { name: 'overview.unpin' })).toHaveLength(2);
    });

    it('unpins and the cards return to their statuses and order', () => {
        localStorage.setItem('tingly-project.overview.view', 'board');
        show(vi.fn(), undefined, threads.map((t) => (t.id === 'w2' ? { ...t, pinned_at: '2026-11-01T00:00:00Z' } : t)));
        const pinnedLane = screen.getByRole('group', { name: 'overview.pinned' });
        expect(within(pinnedLane).getAllByRole('button').filter((b) => b.getAttribute('aria-label') == null).map((b) => b.textContent)).toEqual([expect.stringContaining('Approve the plan')]);
        expect(cards('waiting').map((b) => b.textContent)).toEqual([expect.stringContaining('Pick a backoff')]);
        fireEvent.click(within(pinnedLane).getByRole('button', { name: 'overview.unpin' }));
        expect(m.post).toHaveBeenLastCalledWith('/api/v1/projects/threads/{id}/unpin', { params: { path: { id: 'w2' } } });
        expect(screen.queryByRole('group', { name: 'overview.pinned' })).not.toBeInTheDocument();
        expect(cards('waiting').map((b) => b.textContent)).toEqual([expect.stringContaining('Pick a backoff'), expect.stringContaining('Approve the plan')]);
    });

    it('keeps the star quiet: an unpinned card hides it until hover, a pinned one always shows it', () => {
        localStorage.setItem('tingly-project.overview.view', 'board');
        show();
        const star = within(lane('working')).getByRole('button', { name: 'overview.pin' });
        expect(getComputedStyle(star).opacity).toBe('0');
        fireEvent.click(star);
        // The pinned card now lives in the pinned section above every status.
        // It is running, so its slot is labelled for both: pinned and running.
        const pinned = screen.getByRole('group', { name: 'overview.pinned' });
        expect(getComputedStyle(within(pinned).getByRole('button', { name: 'overview.pinnedWorking' })).opacity).toBe('1');
    });
});

describe('OverviewPane toolbar', () => {
    it('counts the threads and, when some run tasks, offers all of them in one chip', () => {
        const onTasks = vi.fn();
        const withTasks = [...threads.slice(0, 4), th('k2', 'SDK retries', 'working', { running_tasks: 2 }), th('k3', 'Other', 'working', { running_tasks: 1 })];
        render(<OverviewPane projectId="p" threads={withTasks} onOpen={vi.fn()} onTasks={onTasks} libraryKey={0} />);
        // The count is on the view switch that leads the toolbar.
        expect(screen.getByRole('button', { name: 'overview.by.threads:6' })).toHaveAttribute('aria-pressed', 'true');
        fireEvent.click(screen.getByRole('button', { name: 'thread.tasksBadge:3' }));
        expect(onTasks).toHaveBeenCalledTimes(1);
        expect(onTasks.mock.calls[0][0].map((x: Thread) => x.id)).toEqual(['k2', 'k3']);
    });

    it('stays quiet about tasks when none run', () => {
        show();
        expect(screen.queryByRole('button', { name: /thread\.tasksBadge/ })).not.toBeInTheDocument();
    });
});

describe('OverviewPane tabs', () => {
    it('has Threads, Bookmarks and Library, and no Status tab: the coordinator\'s status is atop its conversation', () => {
        show();
        expect(screen.getAllByRole('tab').map((tab) => tab.textContent)).toEqual(['overview.threads3', 'bookmarks.title', 'overview.library']);
        expect(screen.queryByRole('tab', { name: 'overview.status' })).not.toBeInTheDocument();
    });

    it('has a Project files tab only when the project turned it on, and a remembered pick of it falls back to Threads', () => {
        localStorage.setItem('tingly-project.overview.tab', 'files');
        const { unmount } = show();
        expect(screen.queryByRole('tab', { name: 'overview.projectFiles' })).not.toBeInTheDocument();
        expect(screen.getByRole('tab', { selected: true }).textContent).toBe('overview.threads3');
        unmount();
        render(<OverviewPane projectId="p" threads={threads} onOpen={vi.fn()} libraryKey={0} projectFiles />);
        expect(screen.getByRole('tab', { name: 'overview.projectFiles', selected: true })).toBeInTheDocument();
        localStorage.clear();
    });

    it('opens on the tab asked for, as a window does', () => {
        render(<OverviewPane projectId="p" threads={threads} onOpen={vi.fn()} libraryKey={0} initialTab="library" />);
        expect(screen.getByRole('tab', { name: 'overview.library', selected: true })).toBeInTheDocument();
    });

    it('shows the issues and PRs as the Threads tab\'s other view, switched in its toolbar and remembered', () => {
        const link = { repo: 'acme/pay', kind: 'pr', number: 7, title: 'Cache keys', state: 'open', url: 'https://github.com/acme/pay/pull/7', created_at: '2026-10-22T00:00:00Z', refreshed_at: '2026-10-22T00:00:00Z' };
        const own = { ...link, number: 9, title: 'Bump Go', url: 'https://github.com/acme/pay/pull/9' };
        const onOpen = vi.fn();
        const props = { projectId: 'p', threads: [th('r1', 'Cache keys', 'ready', { links: [link], seq: 2 } as Partial<Thread>)], coordinator: th('main', 'Payments', 'idle', { links: [own], seq: 0 } as Partial<Thread>), onOpen, libraryKey: 0 };
        const { unmount } = render(<OverviewPane {...props} />);
        expect(screen.queryByRole('region', { name: 'links.prs' })).not.toBeInTheDocument();
        // The open count counts the coordinator's own PR too.
        fireEvent.click(screen.getByRole('button', { name: 'overview.by.links:2' }));
        expect(localStorage.getItem('tingly-project.overview.by')).toBe('links');
        const prs = screen.getByRole('region', { name: 'links.prs' });
        expect(within(prs).getByText('links.coordinator')).toBeInTheDocument();
        // Still the Threads tab, with the switch where the thread count was.
        expect(screen.getByRole('tab', { name: /^overview\.threads/, selected: true })).toBeInTheDocument();
        fireEvent.click(within(prs).getByRole('button', { name: '#2Cache keys' }));
        expect(onOpen).toHaveBeenCalledWith('r1');
        unmount();
        render(<OverviewPane {...props} />);
        expect(screen.getByRole('button', { name: 'overview.by.links:2' })).toHaveAttribute('aria-pressed', 'true');
        fireEvent.click(screen.getByRole('button', { name: 'overview.by.threads:1' }));
        expect(screen.getByRole('group', { name: 'overview.view.label' })).toBeInTheDocument();
    });

    it('keeps one search and its query across the two views, without remounting the thread list', () => {
        const link = (number: number, title: string) => ({ repo: 'acme/pay', kind: 'pr', number, title, state: 'open', url: `https://github.com/acme/pay/pull/${number}`, created_at: '2026-10-22T00:00:00Z', refreshed_at: '2026-10-22T00:00:00Z' });
        const list = [
            th('a', 'Cache keys', 'ready', { links: [link(7, 'Cache keys in Redis')], seq: 1 } as Partial<Thread>),
            th('b', 'SDK retries', 'working', { links: [link(8, 'Retry budget')], seq: 2 } as Partial<Thread>),
            th('c', 'Docs', 'waiting', { seq: 3 } as Partial<Thread>),
        ];
        show(vi.fn(), undefined, list);
        fireEvent.change(screen.getByRole('textbox', { name: 'overview.searchThreads' }), { target: { value: 'retr' } });
        const workingLane = screen.getByRole('region', { name: 'overview.group.working' });
        // Each count says how many the query matches, in either view.
        expect(screen.getByRole('button', { name: 'overview.by.threads:1' })).toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', { name: 'overview.by.links:1' }));
        // The same field, the same query, worded for issues and PRs; only the matching PR is listed.
        const field = screen.getByRole('textbox', { name: 'overview.searchLinks' });
        expect(field).toHaveValue('retr');
        const prs = screen.getByRole('region', { name: 'links.prs' });
        expect(within(prs).getByText(/Retry budget/)).toBeInTheDocument();
        expect(within(prs).queryByText(/Cache keys in Redis/)).not.toBeInTheDocument();
        // Back on the threads: the query is still applied.
        fireEvent.click(screen.getByRole('button', { name: 'overview.by.threads:1' }));
        expect(screen.getByRole('textbox', { name: 'overview.searchThreads' })).toHaveValue('retr');
        expect(within(workingLane).getByText('SDK retries')).toBeInTheDocument();
        expect(screen.queryByRole('region', { name: 'overview.group.waiting' })).not.toBeInTheDocument();
        // Not remounted: the list (its scroll, folds and picks) is the one left behind.
        expect(screen.getByRole('region', { name: 'overview.group.working' })).toBe(workingLane);
        // A number finds its PR.
        fireEvent.click(screen.getByRole('button', { name: 'overview.by.links:1' }));
        fireEvent.change(field, { target: { value: '#7' } });
        expect(within(screen.getByRole('region', { name: 'links.prs' })).getByText(/Cache keys in Redis/)).toBeInTheDocument();
        fireEvent.change(field, { target: { value: 'nothing like it' } });
        expect(screen.getByText('links.noMatches')).toBeInTheDocument();
    });

    it('reads an old Issues & PRs tab choice as the Threads tab on its issues and PRs', () => {
        localStorage.setItem('tingly-project.overview.tab', 'links');
        show();
        expect(screen.getByRole('tab', { name: /^overview\.threads/, selected: true })).toBeInTheDocument();
        expect(screen.getByRole('button', { name: /^overview\.by\.links/ })).toHaveAttribute('aria-pressed', 'true');
        // Reading writes nothing: the old value stays until the user picks again.
        expect(localStorage.getItem('tingly-project.overview.tab')).toBe('links');
        fireEvent.click(screen.getByRole('button', { name: /^overview\.by\.threads/ }));
        expect(localStorage.getItem('tingly-project.overview.by')).toBe('threads');
    });
});

describe('OverviewPane bulk actions', () => {
    it('archives only title matches after narrowing a selection, including a pinned match once', async () => {
        m.ops.mockClear();
        m.archiveSession.mockReset().mockResolvedValue({});
        localStorage.setItem('tingly-project.overview.pinned.p', JSON.stringify(['b']));
        render(<OverviewPane projectId="p" onOpen={vi.fn()} libraryKey={0} threads={[
            th('a', '修复缓存', 'waiting'), th('b', '缓存刷新', 'waiting'), th('c', '重试', 'working'),
            th('d', '旧缓存', 'waiting', { archived_at: '2026-10-01' }),
        ]} />);
        fireEvent.click(screen.getByRole('button', { name: 'overview.select' }));
        fireEvent.click(screen.getByText('重试'));
        fireEvent.change(screen.getByRole('textbox'), { target: { value: '缓存' } });
        expect(screen.getByText('overview.selectedCount:0')).toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', { name: 'overview.selectAll' }));
        fireEvent.click(screen.getByRole('button', { name: 'overview.bulkArchive' }));
        await screen.findByText('overview.bulkArchiveConfirm:2');
        fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'overview.bulkArchive' }));
        await waitFor(() => expect(m.archiveSession).toHaveBeenCalledTimes(2));
        expect(m.ops.mock.calls).toEqual([['a'], ['b']]);
    });

    it('resolves the picked threads one by one, keeping going past a refusal', async () => {
        m.finish.mockReset().mockImplementation((id: unknown) => (id === 'p-w1' ? Promise.reject(new Error('busy')) : Promise.resolve({})));
        m.archiveSession.mockReset();
        render(<OverviewPane projectId="p" threads={threads} onOpen={vi.fn()} libraryKey={0} />);
        fireEvent.click(screen.getByRole('button', { name: 'overview.select' }));
        fireEvent.click(screen.getByRole('button', { name: 'overview.selectAll' }));
        expect(screen.getByText('overview.selectedCount:6')).toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', { name: 'overview.bulkResolve' }));
        await screen.findByText('overview.bulkResolveConfirm:6');
        fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'overview.bulkResolve' }));
        await waitFor(() => expect(m.finish).toHaveBeenCalledTimes(6));
        expect(m.archiveSession).not.toHaveBeenCalled();
    });

    it('archives the picked threads after the confirm says what archive frees', async () => {
        m.finish.mockReset();
        m.archiveSession.mockReset().mockResolvedValue({});
        render(<OverviewPane projectId="p" threads={threads} onOpen={vi.fn()} libraryKey={0} />);
        fireEvent.click(screen.getByRole('button', { name: 'overview.select' }));
        fireEvent.click(screen.getByText('Pick a backoff'));
        fireEvent.click(screen.getByText('Cache keys'));
        fireEvent.click(screen.getByRole('button', { name: 'overview.bulkArchive' }));
        await screen.findByText('overview.bulkArchiveConfirm:2');
        expect(screen.getByText('overview.bulkArchiveBody')).toBeInTheDocument();
        fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'overview.bulkArchive' }));
        await waitFor(() => expect(m.archiveSession).toHaveBeenCalledTimes(2));
        expect(m.finish).not.toHaveBeenCalled();
    });
});

describe('OverviewPane Needs you tab', () => {
    const card = { id: 'd1', kind: 'decision', content: '', created_at: '', updated_at: '', payload: JSON.stringify({ question: 'Tag 2.4?', options: [{ label: 'Yes' }, { label: 'Wait' }], recommended: 0 }) } as ThreadEvent;
    const none = { project: { id: 'p' } as never, decisions: [] as ThreadEvent[], proposals: [] as ThreadEvent[], threadMap: new Map(), onChooseDecision: vi.fn(async () => {}), onShowDecision: vi.fn(), onCardAction: vi.fn(async () => {}) };
    const needs = { ...none, decisions: [card] };
    const tab = (name: string) => screen.getByRole('tab', { name: new RegExp(`^${name}`) });

    it('leads with Needs you, carries the waiting count there, and opens on it while something waits', () => {
        render(<OverviewPane projectId="p" threads={threads} onOpen={vi.fn()} libraryKey={0} needs={needs} />);
        const names = screen.getAllByRole('tab').map((t) => t.textContent);
        expect(names[0]).toBe('needsYou.title1');
        expect(names[1]).toBe('overview.threads');
        expect(tab('needsYou')).toHaveAttribute('aria-selected', 'true');
        expect(screen.getByRole('region', { name: 'needsYou.decisions' })).toBeInTheDocument();
    });

    it('opens on Threads when no card waits, even with threads waiting or failed', () => {
        render(<OverviewPane projectId="p" threads={threads} onOpen={vi.fn()} libraryKey={0} needs={none} />);
        expect(screen.getAllByRole('tab')[0].textContent).toBe('needsYou.title');
        expect(tab('overview.threads')).toHaveAttribute('aria-selected', 'true');
    });

    it('remembers the tab the user picked, per browser', () => {
        const { unmount } = render(<OverviewPane projectId="p" threads={threads} onOpen={vi.fn()} libraryKey={0} needs={needs} />);
        fireEvent.click(tab('overview.library'));
        unmount();
        render(<OverviewPane projectId="p" threads={threads} onOpen={vi.fn()} libraryKey={0} needs={needs} />);
        expect(tab('overview.library')).toHaveAttribute('aria-selected', 'true');
    });

    it('opens a band window on its own tab without remembering it', () => {
        const { unmount } = render(<OverviewPane projectId="p" threads={threads} onOpen={vi.fn()} libraryKey={0} needs={needs} initialTab="links" />);
        // Issues & PRs opens the Threads tab on its issues and PRs.
        expect(tab('overview.threads')).toHaveAttribute('aria-selected', 'true');
        expect(screen.getByRole('button', { name: /^overview\.by\.links/ })).toHaveAttribute('aria-pressed', 'true');
        fireEvent.click(screen.getByRole('button', { name: /^overview\.by\.threads/ }));
        fireEvent.click(tab('overview.library'));
        unmount();
        render(<OverviewPane projectId="p" threads={threads} onOpen={vi.fn()} libraryKey={0} needs={needs} />);
        expect(tab('needsYou')).toHaveAttribute('aria-selected', 'true');
        expect(localStorage.getItem('tingly-project.overview.by')).toBeNull();
    });
});
