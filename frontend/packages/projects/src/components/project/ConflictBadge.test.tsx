import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Thread, ThreadLink } from '../../client';

const { post, notify } = vi.hoisted(() => ({ post: vi.fn(), notify: vi.fn() }));
vi.mock('../../client', async (importOriginal) => ({ ...(await importOriginal<typeof import('../../client')>()), api: { POST: post } }));
vi.mock('../../hooks/useNotify', () => ({ useNotify: () => notify }));
vi.mock('react-i18next', () => ({
    useTranslation: () => ({ t: (key: string, o?: Record<string, unknown>) => (o ? `${key} ${Object.values(o).join(' ')}` : key), i18n: { language: 'en' } }),
}));

import { ConflictBadges, conflictPhase } from './ConflictBadge';
import { ThreadBadges } from './threadStatus';

const now = new Date().toISOString();
const link = (o: Partial<ThreadLink> = {}): ThreadLink => ({
    kind: 'pr', repo: 'acme/w', number: 12, url: 'https://github.com/acme/w/pull/12', title: 'Fix export', head: 'tp/x', base: 'main',
    role: 'opened', state: 'open', merge_state: 'conflicts', refreshed_at: now, attempted_at: now, created_at: now, ...o,
} as ThreadLink);
const thread = (o: Partial<Thread> = {}): Thread => ({ id: 't1', seq: 3, title: 'Fix export', status: 'ready', links: [link()], running_tasks: 0, ...o } as Thread);

beforeEach(() => {
    post.mockReset();
    notify.mockReset();
});
afterEach(cleanup);

describe('ConflictBadge', () => {
    it('shows a conflicting PR with Resolve on the card', () => {
        render(<ThreadBadges thread={thread()} links />);
        expect(screen.getByText('links.conflict.badge 12')).toBeInTheDocument();
        expect(screen.getByRole('button', { name: 'links.conflict.resolveLabel 12' })).toBeEnabled();
    });

    it('shows nothing once the conflict cleared, the PR merged, or for a PR the thread did not open', () => {
        const { container, rerender } = render(<ConflictBadges thread={thread({ links: [link({ merge_state: 'ready' })] })} />);
        expect(container).toBeEmptyDOMElement();
        rerender(<ConflictBadges thread={thread({ links: [link({ state: 'merged' })] })} />);
        expect(container).toBeEmptyDOMElement();
        rerender(<ConflictBadges thread={thread({ links: [link({ role: 'commented' })] })} />);
        expect(container).toBeEmptyDOMElement();
    });

    it('sends the Resolve for that PR, and the click stays on the badge', async () => {
        post.mockResolvedValue({ data: thread(), response: { ok: true, status: 200 } });
        const open = vi.fn();
        render(<div onClick={open}><ConflictBadges thread={thread()} /></div>);
        fireEvent.click(screen.getByRole('button', { name: 'links.conflict.resolveLabel 12' }));
        expect(post).toHaveBeenCalledWith('/api/v1/threads/{id}/prs/{number}/resolve-conflicts', { params: { path: { id: 't1', number: 12 } }, body: { repo: 'acme/w' } });
        expect(screen.getByText('links.conflict.resolving 12')).toBeInTheDocument();
        await waitFor(() => expect(screen.getByRole('button', { name: 'links.conflict.resolveLabel 12' })).toBeEnabled());
        expect(open).not.toHaveBeenCalled();
    });

    it('says when the thread could not be asked', async () => {
        post.mockResolvedValue({ error: { error: 'this PR has no merge conflict to resolve now' }, response: { ok: false, status: 409 } });
        render(<ConflictBadges thread={thread()} />);
        fireEvent.click(screen.getByRole('button', { name: 'links.conflict.resolveLabel 12' }));
        await waitFor(() => expect(notify).toHaveBeenCalledWith(expect.stringContaining('links.conflict.failed'), 'error'));
    });

    it('follows the Resolve: running, waiting on the user, pushed, needs help', () => {
        const at = now;
        expect(conflictPhase(link({ resolve: { state: 'resolving', at } }), { status: 'working' })).toBe('resolving');
        expect(conflictPhase(link({ resolve: { state: 'resolving', at } }), { status: 'waiting' })).toBe('waiting');
        expect(conflictPhase(link({ resolve: { state: 'resolving', at } }), { status: 'ready' })).toBe('needs_help');
        expect(conflictPhase(link({ resolve: { state: 'checking', at } }), { status: 'ready' })).toBe('checking');
        expect(conflictPhase(link({ resolve: { state: 'needs_help', at, note: 'GitHub still reports conflicts' } }), { status: 'ready' })).toBe('needs_help');
        expect(conflictPhase(link(), { status: 'ready' })).toBe('conflict');
    });

    it('has no button while it runs, and Retry when it needs help', () => {
        const { rerender } = render(<ConflictBadges thread={thread({ status: 'working', links: [link({ resolve: { state: 'resolving', at: now } })] })} />);
        expect(screen.getByText('links.conflict.resolving 12')).toBeInTheDocument();
        expect(screen.queryByRole('button')).not.toBeInTheDocument();
        rerender(<ConflictBadges thread={thread({ links: [link({ resolve: { state: 'needs_help', at: now, note: 'GitHub still reports conflicts' } })] })} />);
        expect(screen.getByRole('button', { name: 'links.conflict.resolveLabel 12' })).toHaveTextContent('links.conflict.retry');
        expect(screen.getByText('links.conflict.needsHelp 12').closest('[data-conflict]')).toHaveAttribute('title', 'GitHub still reports conflicts');
    });
});
