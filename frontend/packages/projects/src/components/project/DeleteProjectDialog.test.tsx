import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { DeleteProjectDialog } from './DeleteProjectDialog';

const m = vi.hoisted(() => ({ del: vi.fn(), notify: vi.fn() }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string, o?: Record<string, unknown>) => (o ? `${key}:${JSON.stringify(o)}` : key) }) }));
vi.mock('../../client', async (actual) => ({ ...await actual<typeof import('../../client')>(), api: { DELETE: m.del } }));
vi.mock('../../hooks/useNotify', () => ({ useNotify: () => m.notify }));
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
