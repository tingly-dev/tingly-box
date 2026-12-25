import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Thread, ThreadLink } from '../../../client';

const { post, notify } = vi.hoisted(() => ({ post: vi.fn(), notify: vi.fn() }));
vi.mock('../../../client', async (importOriginal) => ({ ...(await importOriginal<typeof import('../../../client')>()), api: { POST: post } }));
vi.mock('../../../hooks/useNotify', () => ({ useNotify: () => notify }));
vi.mock('react-i18next', () => ({
    useTranslation: () => ({ t: (key: string, o?: Record<string, unknown>) => (o ? `${key} ${Object.values(o).join(' ')}` : key), i18n: { language: 'en' } }),
}));

import { ConflictBadges } from './ConflictBadge';
import { ThreadBadges } from '../threads/threadStatus';

const now = new Date().toISOString();
const link = (o: Partial<ThreadLink> = {}): ThreadLink => ({
    kind: 'pr', repo: 'acme/w', number: 12, url: 'https://github.com/acme/w/pull/12', title: 'Fix export', head: 'tp/x', base: 'main',
    role: 'opened', state: 'open', merge_state: 'conflicts', refreshed_at: now, attempted_at: now, created_at: now, ...o,
} as ThreadLink);
const thread = (o: Partial<Thread> = {}): Thread => ({ id: 't1', seq: 3, title: 'Fix export', status: 'ready', links: [link()], running_tasks: 0, ...o } as Thread);
const ok = { data: {}, response: { ok: true, status: 200 } };
const mark = () => screen.getByRole('button', { name: 'links.conflict.title 12 main' });

beforeEach(() => {
    post.mockReset();
    post.mockResolvedValue(ok);
    notify.mockReset();
});
afterEach(cleanup);

describe('ConflictBadge', () => {
    it('shows a conflicting PR as one quiet pill, without the number its own pill already shows', () => {
        render(<ThreadBadges thread={thread()} links />);
        expect(mark()).toHaveTextContent(/^links\.conflict\.label$/);
        expect(mark()).toHaveAttribute('aria-haspopup', 'dialog');
        expect(screen.queryByRole('button', { name: 'links.conflict.resolveLabel 12' })).not.toBeInTheDocument();
    });

    it('numbers the pills when several PRs conflict', () => {
        render(<ConflictBadges thread={thread({ links: [link(), link({ number: 13, url: 'https://github.com/acme/w/pull/13' })] })} />);
        expect(screen.getByText('links.conflict.labelNumbered 12')).toBeInTheDocument();
        expect(screen.getByText('links.conflict.labelNumbered 13')).toBeInTheDocument();
    });

    it('shows nothing once GitHub says it merges cleanly, the PR merged, or for a PR the thread did not open', () => {
        const { container, rerender } = render(<ConflictBadges thread={thread({ links: [link({ merge_state: 'ready' })] })} />);
        expect(container).toBeEmptyDOMElement();
        rerender(<ConflictBadges thread={thread({ links: [link({ state: 'merged' })] })} />);
        expect(container).toBeEmptyDOMElement();
        rerender(<ConflictBadges thread={thread({ links: [link({ role: 'commented' })] })} />);
        expect(container).toBeEmptyDOMElement();
        rerender(<ConflictBadges thread={thread()} />);
        expect(mark()).toBeInTheDocument();
    });

    it('opens a card with the PR and reads the PR again, and the click stays on the mark', () => {
        const open = vi.fn();
        render(<div onClick={open}><ConflictBadges thread={thread()} /></div>);
        fireEvent.click(mark());
        expect(open).not.toHaveBeenCalled();
        expect(screen.getByRole('dialog')).toBeInTheDocument();
        expect(screen.getByRole('link', { name: '#12 Fix export' })).toHaveAttribute('href', 'https://github.com/acme/w/pull/12');
        expect(screen.getByText('links.conflict.with main')).toBeInTheDocument();
        expect(post).toHaveBeenCalledWith('/api/v1/projects/threads/{id}/links/refresh', { params: { path: { id: 't1' } }, body: { repo: 'acme/w', kind: 'pr', number: 12 } });
    });

    it('sends the Resolve from the card and says so', async () => {
        render(<ConflictBadges thread={thread()} />);
        fireEvent.click(mark());
        fireEvent.click(screen.getByRole('button', { name: 'links.conflict.resolveLabel 12' }));
        expect(post).toHaveBeenCalledWith('/api/v1/projects/threads/{id}/prs/{number}/resolve-conflicts', { params: { path: { id: 't1', number: 12 } }, body: { repo: 'acme/w' } });
        await waitFor(() => expect(notify).toHaveBeenCalledWith('links.conflict.sent 12', 'success'));
        expect(mark()).toBeInTheDocument();
    });

    it('says when the thread could not be asked', async () => {
        post.mockImplementation(async (path: string) => (path.endsWith('resolve-conflicts')
            ? { error: { error: 'this PR has no merge conflict to resolve now' }, response: { ok: false, status: 409 } }
            : ok));
        render(<ConflictBadges thread={thread()} />);
        fireEvent.click(mark());
        fireEvent.click(screen.getByRole('button', { name: 'links.conflict.resolveLabel 12' }));
        await waitFor(() => expect(notify).toHaveBeenCalledWith(expect.stringContaining('links.conflict.failed'), 'error'));
    });
});
