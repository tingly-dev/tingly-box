import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Thread, ThreadLink } from '../../client';
import { ProjectLinks } from './ProjectLinks';

const { post } = vi.hoisted(() => ({ post: vi.fn() }));
vi.mock('../../client', async (importOriginal) => ({ ...(await importOriginal<typeof import('../../client')>()), api: { POST: post } }));

vi.mock('react-i18next', () => ({
    useTranslation: () => ({ t: (key: string, o?: Record<string, unknown>) => (o?.count != null ? `${key}:${o.count}` : o?.title ? `${key}:${o.title}` : key), i18n: { language: 'en' } }),
}));

afterEach(() => {
    post.mockReset();
    cleanup();
    localStorage.clear();
});

const now = new Date().toISOString();
const link = (o: Partial<ThreadLink>): ThreadLink => ({
    kind: 'pr', repo: 'acme/w', number: 12, url: 'https://github.com/acme/w/pull/12', title: 'Add the tool',
    role: 'opened', state: 'open', refreshed_at: now, attempted_at: now, created_at: now, ...o,
} as ThreadLink);
const thread = (links: ThreadLink[], o: Partial<Thread> = {}): Thread => ({ id: 't1', title: 'Fix export', links, ...o } as Thread);

const mixed = () => {
    const old = new Date(Date.now() - 3600_000).toISOString();
    return [
        thread([link({ number: 1, title: 'Older', created_at: old }), link({ kind: 'issue', number: 5, title: 'Flaky test', url: 'https://github.com/acme/w/issues/5' })], { id: 'a', title: 'Thread A' }),
        thread([link({ number: 2, title: 'Newer' }), link({ number: 3, title: 'Shipped', state: 'merged' })], { id: 'b', title: 'Thread B' }),
        thread([], { id: 'c', title: 'No links' }),
    ];
};

describe('ProjectLinks', () => {
    it('shows the open items, PRs and issues in groups of their own, newest first, each under its thread', () => {
        render(<ProjectLinks projectId="p1" threads={mixed()} onOpen={vi.fn()} />);
        const prs = screen.getByRole('region', { name: 'links.prs' });
        expect(within(prs).getAllByRole('link').map((a) => a.textContent)).toEqual(['#2 Newer', '#1 Older']);
        expect(within(prs).getByText('Thread A')).toBeInTheDocument();
        expect(within(prs).getByText('Thread B')).toBeInTheDocument();
        expect(within(screen.getByRole('region', { name: 'links.issues' })).getByRole('link', { name: '#5 Flaky test' })).toBeInTheDocument();
        expect(within(prs).queryByText('#3 Shipped')).not.toBeInTheDocument();
        expect(screen.queryByText('No links')).not.toBeInTheDocument();
    });

    it('keeps the merged and closed items in a last group, folded until opened, and remembers the choice', () => {
        const { unmount } = render(<ProjectLinks projectId="p1" threads={mixed()} onOpen={vi.fn()} />);
        // No Open | Closed switch: the finished ones are a group, as Resolved is in the thread list.
        expect(screen.queryByRole('button', { name: /links\.filter/ })).not.toBeInTheDocument();
        expect(screen.getAllByRole('region').map((r) => r.getAttribute('aria-label'))).toEqual(['links.prs', 'links.issues', 'links.closedGroup']);
        const heading = screen.getByRole('button', { name: 'links.closedGroup 1' });
        expect(heading).toHaveAttribute('aria-expanded', 'false');
        fireEvent.click(heading);
        expect(heading).toHaveAttribute('aria-expanded', 'true');
        expect(within(screen.getByRole('region', { name: 'links.closedGroup' })).getByRole('link', { name: '#3 Shipped' })).toBeVisible();
        unmount();
        render(<ProjectLinks projectId="p1" threads={mixed()} onOpen={vi.fn()} />);
        expect(screen.getByRole('button', { name: 'links.closedGroup 1' })).toHaveAttribute('aria-expanded', 'true');
    });

    it('lists the coordinator\'s own items with the threads\', marked as the coordinator\'s and with no thread to open', () => {
        const coordinator = thread([link({ number: 40, title: 'Bump Go' })], { id: 'main', seq: 0, title: 'Payments API' });
        render(<ProjectLinks projectId="p1" threads={mixed()} coordinator={coordinator} onOpen={vi.fn()} />);
        const prs = screen.getByRole('region', { name: 'links.prs' });
        expect(within(prs).getAllByRole('link').map((a) => a.textContent)).toEqual(['#40 Bump Go', '#2 Newer', '#1 Older']);
        expect(within(prs).getByText('links.coordinator')).toBeInTheDocument();
        expect(within(prs).queryByRole('button', { name: 'Payments API' })).not.toBeInTheDocument();
    });

    it('puts the view switch it is given at the start of its toolbar', () => {
        render(<ProjectLinks projectId="p1" threads={mixed()} onOpen={vi.fn()} lead={<button type="button">switch</button>} />);
        expect(screen.getByRole('button', { name: 'switch' })).toBeInTheDocument();
    });

    it('opens the thread an item came from', () => {
        const onOpen = vi.fn();
        render(<ProjectLinks projectId="p1" threads={mixed()} onOpen={onOpen} />);
        fireEvent.click(screen.getByRole('button', { name: 'Thread B' }));
        expect(onOpen).toHaveBeenCalledWith('b');
    });

    it('lists under each item the threads it belongs to, the way a thread\'s row lists its PRs', () => {
        const onOpen = vi.fn();
        render(<ProjectLinks projectId="p1" threads={[thread([link({ number: 7 })], { id: 'n93', seq: 93, title: 'Cache keys', status: 'ready' }), thread([link({ number: 8 })], { id: 'main', seq: 0, title: 'Coordinator' })]} onOpen={onOpen} />);
        const line = document.querySelector('[data-owner-row="n93"]') as HTMLElement;
        // The thread's state mark, `#93 title` that opens it, then its state.
        expect(line).toHaveTextContent('#93Cache keys');
        expect(line).toHaveTextContent('thread.status.ready');
        fireEvent.click(within(line).getByRole('button', { name: 'Cache keys' }));
        expect(onOpen).toHaveBeenCalledWith('n93');
        // A thread with no number shows its title, still the way in.
        expect(screen.getByRole('button', { name: 'Coordinator' })).toBeInTheDocument();
    });

    it('draws one row per item however many threads recorded it, the one that opened it first', () => {
        const touched = link({ number: 7, role: 'touched', refreshed_at: new Date(Date.now() - 60_000).toISOString() });
        const opened = link({ number: 7, title: 'Fresh title' });
        render(<ProjectLinks projectId="p1" threads={[thread([touched], { id: 'b', seq: 4, title: 'Reviewer' }), thread([opened], { id: 'a', seq: 3, title: 'Author' })]} onOpen={vi.fn()} />);
        const prs = screen.getByRole('region', { name: 'links.prs' });
        // The freshest reading names the row.
        expect(within(prs).getAllByRole('link').map((a) => a.textContent)).toEqual(['#7 Fresh title']);
        expect([...prs.querySelectorAll('[data-owner-row]')].map((e) => e.getAttribute('data-owner-row'))).toEqual(['a', 'b']);
    });

    it('says what it is for when no thread touched anything', () => {
        render(<ProjectLinks projectId="p1" threads={[thread([])]} onOpen={vi.fn()} />);
        expect(screen.getByText('links.empty')).toBeInTheDocument();
    });

    it('folds every finished item away when nothing is open, with nothing to refresh', () => {
        render(<ProjectLinks projectId="p1" threads={[thread([link({ state: 'merged' })])]} onOpen={vi.fn()} />);
        expect(screen.getByRole('button', { name: 'links.closedGroup 1' })).toHaveAttribute('aria-expanded', 'false');
        expect(screen.queryByRole('region', { name: 'links.prs' })).not.toBeInTheDocument();
    });

    it('refreshes every open item from GitHub in one request, and says what it did', async () => {
        post.mockResolvedValue({ data: { results: [{ repo: 'acme/w', kind: 'pr', number: 1, status: 'refreshed' }, { repo: 'acme/w', kind: 'pr', number: 2, status: 'failed', error: 'boom' }] }, response: { ok: true } });
        render(<ProjectLinks projectId="p1" threads={mixed()} onOpen={vi.fn()} />);
        fireEvent.click(screen.getByRole('button', { name: 'links.refreshAll' }));
        expect(post).toHaveBeenCalledWith('/api/v1/projects/{id}/links/refresh', { params: { path: { id: 'p1' } } });
        await waitFor(() => expect(screen.getByText('links.refreshedSome')).toBeInTheDocument());
        expect(screen.getByRole('button', { name: 'links.refreshAll' })).toBeEnabled();
    });

    it('has nothing to refresh all of when nothing is open, and a row refreshes through the thread it belongs to', () => {
        render(<ProjectLinks projectId="p1" threads={[thread([link({ state: 'merged' })])]} onOpen={vi.fn()} />);
        expect(screen.queryByRole('button', { name: 'links.refreshAll' })).not.toBeInTheDocument();
    });

    it('sends a row\'s refresh to the thread that owns the item', async () => {
        post.mockResolvedValue({ data: { results: [{ repo: 'acme/w', kind: 'pr', number: 2, status: 'refreshed' }] }, response: { ok: true } });
        render(<ProjectLinks projectId="p1" threads={mixed()} onOpen={vi.fn()} />);
        let row = screen.getByRole('link', { name: '#2 Newer' }) as HTMLElement;
        while (!within(row).queryByRole('button', { name: 'links.refresh' })) row = row.parentElement!;
        fireEvent.click(within(row).getByRole('button', { name: 'links.refresh' }));
        expect(post).toHaveBeenCalledWith('/api/v1/threads/{id}/links/refresh', { params: { path: { id: 'b' } }, body: { repo: 'acme/w', kind: 'pr', number: 2 } });
    });

    it('folds a group from its heading and remembers it', () => {
        const { unmount } = render(<ProjectLinks projectId="p1" threads={mixed()} onOpen={vi.fn()} />);
        const heading = screen.getByRole('button', { name: 'links.prs 2' });
        expect(heading).toHaveAttribute('aria-expanded', 'true');
        fireEvent.click(heading);
        expect(heading).toHaveAttribute('aria-expanded', 'false');
        unmount();
        render(<ProjectLinks projectId="p1" threads={mixed()} onOpen={vi.fn()} />);
        expect(screen.getByRole('button', { name: 'links.prs 2' })).toHaveAttribute('aria-expanded', 'false');
        expect(screen.getByRole('button', { name: 'links.issues 1' })).toHaveAttribute('aria-expanded', 'true');
    });

    it('keeps the place when the threads update', () => {
        const { container, rerender } = render(<ProjectLinks projectId="p1" threads={mixed()} onOpen={vi.fn()} />);
        const scroller = [...container.querySelectorAll<HTMLElement>('div')].find((d) => getComputedStyle(d).overflowY === 'auto')!;
        scroller.scrollTop = 120;
        rerender(<ProjectLinks projectId="p1" threads={[...mixed()]} onOpen={vi.fn()} />);
        expect(scroller.scrollTop).toBe(120);
    });
});

describe('rowParts', () => {
    const t = (key: string) => key;
    it('leaves out "Open", which the mark says, and puts what is wrong last', async () => {
        const { rowParts } = await import('./ProjectLinks');
        const pr = link({ ci: 'failing', merge_state: 'conflicts' } as Partial<ThreadLink>);
        expect(rowParts(pr, t).map((p) => p.text)).toEqual(['links.checksFailing', 'links.conflicts']);
        expect(rowParts(link({ ci: 'pending', merge_state: 'ready' } as Partial<ThreadLink>), t).map((p) => p.text)).toEqual(['links.checksPending', 'links.ready']);
        // A draft says so; it is not what the mark says.
        expect(rowParts(link({ draft: true } as Partial<ThreadLink>), t).map((p) => p.text)).toEqual(['links.draft']);
    });
});

describe('projectLinks', () => {
    it('lists the coordinator once even when the threads already hold it', async () => {
        const { projectLinks } = await import('./ProjectLinks');
        const coordinator = thread([link({ number: 40 })], { id: 'main', seq: 0 });
        expect(projectLinks([coordinator, thread([link({ number: 2 })], { id: 'b' })], coordinator).map((r) => r.threadId)).toEqual(['main', 'b']);
    });

    it('keeps an open stack\'s PRs together, top first, under one line, each with its place', () => {
        const old = new Date(Date.now() - 3600_000).toISOString();
        const threads = [
            thread([link({ number: 1, title: 'Bottom', head: 'a', base: 'main', created_at: old })], { id: 'a', title: 'Thread A' }),
            thread([link({ number: 9, title: 'Alone', head: 'x', base: 'main' })], { id: 'x', title: 'Thread X' }),
            thread([link({ number: 2, title: 'Top', head: 'b', base: 'a' })], { id: 'b', title: 'Thread B' }),
        ];
        render(<ProjectLinks projectId="p1" threads={threads} onOpen={vi.fn()} />);
        const prs = screen.getByRole('region', { name: 'links.prs' });
        expect(within(prs).getAllByRole('link').map((a) => a.textContent)).toEqual(['#9 Alone', '#2 Top', '#1 Bottom']);
        expect(within(prs).getAllByText('links.stack.group:2')).toHaveLength(1);
        expect(within(prs).getAllByText('links.stack.place')).toHaveLength(2);
    });

    it('marks each thread under an item with its number as a chip that opens it', () => {
        const onOpen = vi.fn();
        render(<ProjectLinks projectId="p1" threads={[thread([link({ number: 7 })], { id: 'n93', seq: 93, title: 'Cache keys' }), thread([link({ number: 8 })], { id: 'n0', title: 'Unnumbered' })]} onOpen={onOpen} />);
        const chips = document.querySelectorAll('[data-thread-chip]');
        expect(chips).toHaveLength(1);
        expect(chips[0]).toHaveTextContent('#93');
        expect(chips[0]).toHaveAccessibleName('links.openThread:#93 Cache keys');
        fireEvent.click(chips[0]);
        expect(onOpen).toHaveBeenCalledWith('n93');
        expect(screen.getByText('Cache keys')).toBeInTheDocument();
    });
});
