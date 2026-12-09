import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { LocalSessionsDialog } from './LocalSessionsDialog';

const m = vi.hoisted(() => {
    class ApiError extends Error {
        status: number;
        constructor(message: string, status: number) { super(message); this.status = status; }
    }
    return { get: vi.fn(), post: vi.fn(), ApiError };
});
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key, i18n: { language: 'en' } }) }));
vi.mock('../../client', () => ({
    api: { GET: m.get, POST: m.post },
    // The mocks resolve to the data, or reject with the error, directly.
    unwrap: (p: Promise<unknown>) => p,
    ApiError: m.ApiError,
}));
afterEach(() => { cleanup(); vi.resetAllMocks(); });

const session = (over: Record<string, unknown> = {}) => ({
    session_id: '7a0f2838-e090-4ef1-a358-ddbdaef7042b', title: 'fix the bug', started_at: '2026-12-08T10:00:00Z', updated_at: '2026-12-08T10:05:00Z', ...over,
});

it('imports a folder session and opens its thread', async () => {
    m.get.mockResolvedValue({ dir: '/work', sessions: [session()] });
    m.post.mockResolvedValue({ id: 't1', session_id: session().session_id });
    const opened = vi.fn();
    const closed = vi.fn();
    render(<LocalSessionsDialog open onClose={closed} projectId="f1" onOpen={opened} />);
    fireEvent.click(await screen.findByText('fix the bug'));
    await waitFor(() => expect(opened).toHaveBeenCalledWith({ id: 't1', session_id: session().session_id }));
    expect(closed).toHaveBeenCalled();
    expect(m.get).toHaveBeenCalledWith('/api/v1/projects/{id}/local-sessions', { params: { path: { id: 'f1' }, query: {} } });
    expect(m.post).toHaveBeenCalledWith('/api/v1/projects/{id}/local-sessions', { params: { path: { id: 'f1' } }, body: { session_id: session().session_id, dir: undefined, force: false } });
});

it('asks before importing a session still open in a terminal', async () => {
    m.get.mockResolvedValue({ dir: '/work', sessions: [session({ live: true, pid: 4242 })] });
    m.post.mockResolvedValue({ id: 't1' });
    render(<LocalSessionsDialog open onClose={vi.fn()} projectId="f1" onOpen={vi.fn()} />);
    expect(await screen.findByText('session.localLive')).toBeInTheDocument();
    fireEvent.click(screen.getByText('fix the bug'));
    expect(await screen.findByText('session.localLivePid')).toBeInTheDocument();
    expect(m.post).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: 'session.importAnyway' }));
    await waitFor(() => expect(m.post).toHaveBeenCalled());
    expect(m.post.mock.calls[0][1].body.force).toBe(true);
});

it('offers import anyway when the session opened in a terminal after the list was read', async () => {
    m.get.mockResolvedValue({ dir: '/work', sessions: [session()] });
    m.post.mockRejectedValueOnce(new m.ApiError('the session is still open in Claude Code (process 7): exit it there first, or import anyway', 409)).mockResolvedValueOnce({ id: 't1' });
    const opened = vi.fn();
    render(<LocalSessionsDialog open onClose={vi.fn()} projectId="f1" onOpen={opened} />);
    fireEvent.click(await screen.findByText('fix the bug'));
    fireEvent.click(await screen.findByRole('button', { name: 'session.importAnyway' }));
    await waitFor(() => expect(opened).toHaveBeenCalledWith({ id: 't1' }));
});

it('opens the thread a session already is instead of importing it again', async () => {
    m.get.mockResolvedValue({ dir: '/work', sessions: [session({ thread_id: 't9', thread_project_id: 'f1' })] });
    const opened = vi.fn();
    render(<LocalSessionsDialog open onClose={vi.fn()} projectId="f1" onOpen={opened} />);
    expect(await screen.findByText('session.localImported')).toBeInTheDocument();
    fireEvent.click(screen.getByText('fix the bug'));
    expect(opened).toHaveBeenCalledWith({ id: 't9' });
    expect(m.post).not.toHaveBeenCalled();
});

it('reads a project\'s shared directory and never a worktree one', async () => {
    m.get.mockResolvedValue({ dir: '/shared', sessions: [] });
    render(<LocalSessionsDialog open onClose={vi.fn()} projectId="p1" onOpen={vi.fn()} primary="/repo"
        dirs={[{ path: '/repo', workspace_mode: 'worktree' }, { path: '/shared', workspace_mode: 'shared' }]} />);
    expect(await screen.findByText('session.noLocal')).toBeInTheDocument();
    expect(m.get).toHaveBeenCalledWith('/api/v1/projects/{id}/local-sessions', { params: { path: { id: 'p1' }, query: { dir: '/shared' } } });
});

it('explains a project whose directories all use worktrees', () => {
    render(<LocalSessionsDialog open onClose={vi.fn()} projectId="p1" onOpen={vi.fn()} dirs={[{ path: '/repo', workspace_mode: 'worktree' }]} />);
    expect(screen.getByText('session.localNoShared')).toBeInTheDocument();
    expect(m.get).not.toHaveBeenCalled();
});

it('filters by title or pasted id', async () => {
    m.get.mockResolvedValue({ dir: '/work', sessions: [session(), session({ session_id: '11111111-2222-4333-8444-555555555555', title: 'other' })] });
    render(<LocalSessionsDialog open onClose={vi.fn()} projectId="f1" onOpen={vi.fn()} />);
    await screen.findByText('other');
    fireEvent.change(screen.getByPlaceholderText('session.localFilter'), { target: { value: '11111111' } });
    expect(screen.queryByText('fix the bug')).not.toBeInTheDocument();
    expect(screen.getByText('other')).toBeInTheDocument();
});

it('imports a copy of its own when another project imported the session', async () => {
    m.get.mockResolvedValue({ dir: '/work', sessions: [session({ thread_id: 't9', thread_project_id: 'other' })] });
    m.post.mockResolvedValue({ id: 't2' });
    const opened = vi.fn();
    render(<LocalSessionsDialog open onClose={vi.fn()} projectId="f1" onOpen={opened} />);
    expect(await screen.findByText('session.localElsewhere')).toBeInTheDocument();
    fireEvent.click(screen.getByText('fix the bug'));
    await waitFor(() => expect(opened).toHaveBeenCalledWith({ id: 't2' }));
});
