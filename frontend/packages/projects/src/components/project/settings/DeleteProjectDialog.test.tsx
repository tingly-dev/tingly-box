import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { DeleteProjectDialog } from './DeleteProjectDialog';
import { ProjectLeftoversView } from './ProjectLeftoversDialog';

const m = vi.hoisted(() => ({ del: vi.fn(), get: vi.fn(), notify: vi.fn() }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string, o?: Record<string, unknown>) => (o ? `${key}:${JSON.stringify(o)}` : key) }) }));
vi.mock('../../../client', async (actual) => ({ ...await actual<typeof import('../../../client')>(), api: { DELETE: m.del, GET: m.get } }));
vi.mock('../../../hooks/useNotify', () => ({ useNotify: () => m.notify }));
const project = { id: 'p', type: 'project', name: 'Payments', goal: '', instructions: '', repos: [], coordinator_model: '', thread_model: '', max_running_threads: 4 };
afterEach(() => { cleanup(); vi.clearAllMocks(); });

it('deletes only once the project name is typed back, and says nothing on disk goes', async () => {
    m.del.mockResolvedValue({ data: { ok: true }, response: new Response() });
    const onDeleted = vi.fn();
    render(<DeleteProjectDialog project={project as never} open onClose={vi.fn()} onDeleted={onDeleted} />);
    expect(screen.getByText('deletion.keeps')).toBeTruthy();
    const button = screen.getByRole('button', { name: 'deletion.confirm' });
    expect(button).toBeDisabled();
    const field = screen.getByRole('textbox', { name: 'deletion.typeName' });
    fireEvent.change(field, { target: { value: 'Payment' } });
    expect(button).toBeDisabled();
    fireEvent.change(field, { target: { value: ' Payments ' } });
    expect(button).toBeEnabled();
    fireEvent.click(button);
    await waitFor(() => expect(m.del).toHaveBeenCalledWith('/api/v1/projects/{id}', { params: { path: { id: 'p' } }, body: { confirm_name: 'Payments' } }));
    await waitFor(() => expect(onDeleted).toHaveBeenCalled());
});

it('stays open and says why when the delete fails', async () => {
    m.del.mockResolvedValue({ error: { error: 'boom' }, response: new Response(null, { status: 500 }) });
    const onDeleted = vi.fn();
    render(<DeleteProjectDialog project={project as never} open onClose={vi.fn()} onDeleted={onDeleted} />);
    fireEvent.change(screen.getByRole('textbox', { name: 'deletion.typeName' }), { target: { value: 'Payments' } });
    fireEvent.click(screen.getByRole('button', { name: 'deletion.confirm' }));
    await waitFor(() => expect(m.notify).toHaveBeenCalledWith(expect.any(String), 'error'));
    expect(onDeleted).not.toHaveBeenCalled();
});

const report = {
    project_id: 'p', project_name: 'Payments', bytes_total: 3 * 1024 ** 2,
    items: [
        { kind: 'project_dir', path: '/data/p', bytes: 2 * 1024 ** 2 },
        { kind: 'worktree', path: '/r/.claude/worktrees/a', repo: '/r', branch: 'tp/a', bytes: 1024 ** 2, uncommitted: true },
        { kind: 'branch', repo: '/r', branch: 'tp/a', bytes: 0, unpushed: true },
    ],
};

it('lists the paths with their sizes and warnings, and gives no command', async () => {
    m.get.mockResolvedValue({ data: report, response: new Response() });
    const { container } = render(<ProjectLeftoversView projectId="p" />);
    expect(await screen.findByText('/data/p')).toBeTruthy();
    expect(screen.getByText('/r/.claude/worktrees/a')).toBeTruthy();
    expect(screen.getByText('tp/a · /r')).toBeTruthy();
    expect(screen.getByText('deletion.uncommitted')).toBeTruthy();
    expect(screen.getByText('deletion.unpushed')).toBeTruthy();
    expect(screen.getByText(/deletion\.summary:\{"count":3/)).toBeTruthy();
    expect(screen.getAllByRole('button', { name: 'deletion.copyPath' })).toHaveLength(3);
    expect(container.textContent).not.toMatch(/rm -|git -C/);
    expect(m.get).toHaveBeenCalledWith('/api/v1/projects/{id}/leftovers', { params: { path: { id: 'p' } } });
});

it('says when nothing is left', async () => {
    m.get.mockResolvedValue({ data: { ...report, bytes_total: 0, items: [] }, response: new Response() });
    render(<ProjectLeftoversView projectId="p" />);
    expect(await screen.findByText('deletion.nothingLeft')).toBeTruthy();
});
