import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { DeleteFolderDialog } from './DeleteFolderDialog';

const m = vi.hoisted(() => ({ del: vi.fn(), get: vi.fn(), notify: vi.fn() }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string, o?: Record<string, unknown>) => (o ? `${key}:${JSON.stringify(o)}` : key) }) }));
vi.mock('../../../client', async (actual) => ({ ...await actual<typeof import('../../../client')>(), api: { DELETE: m.del, GET: m.get } }));
vi.mock('../../../hooks/useNotify', () => ({ useNotify: () => m.notify }));
afterEach(() => { cleanup(); vi.clearAllMocks(); });

it('says what the folder holds and deletes only once its name is typed back', async () => {
    m.get.mockResolvedValue({ data: { path: 'outputs/run-1', files: 12, folders: 2, bytes: 2048, truncated: false }, response: new Response() });
    m.del.mockResolvedValue({ data: { ok: true }, response: new Response() });
    const onDeleted = vi.fn();
    render(<DeleteFolderDialog projectId="p" folder={{ path: 'outputs/run-1', name: 'run-1' }} onClose={vi.fn()} onDeleted={onDeleted} />);
    expect(m.get).toHaveBeenCalledWith('/api/v1/projects/{id}/library/folder', { params: { path: { id: 'p' }, query: { path: 'outputs/run-1' } } });
    expect(await screen.findByText(/library\.deleteDialog\.holds:.*files:\{\\"count\\":12\}.*folders:\{\\"count\\":2\}/)).toBeTruthy();
    expect(screen.getByText('library.deleteDialog.permanent')).toBeTruthy();
    const button = screen.getByRole('button', { name: 'library.deleteDialog.confirm' });
    expect(button).toBeDisabled();
    const field = screen.getByRole('textbox', { name: 'library.deleteDialog.typeName' });
    fireEvent.change(field, { target: { value: 'run' } });
    expect(button).toBeDisabled();
    fireEvent.change(field, { target: { value: 'run-1' } });
    expect(button).toBeEnabled();
    fireEvent.click(button);
    await waitFor(() => expect(m.del).toHaveBeenCalledWith('/api/v1/projects/{id}/library/folder', { params: { path: { id: 'p' }, query: { path: 'outputs/run-1' } }, body: { confirm_name: 'run-1' } }));
    await waitFor(() => expect(onDeleted).toHaveBeenCalledWith('outputs/run-1'));
});

it('asks for the name on disk, not the title a scratch folder shows', async () => {
    m.get.mockResolvedValue({ data: { path: '.tmp/3f9c', files: 1, folders: 0, bytes: 10, truncated: true }, response: new Response() });
    render(<DeleteFolderDialog projectId="p" folder={{ path: '.tmp/3f9c', name: 'Profile the pool' }} onClose={vi.fn()} onDeleted={vi.fn()} />);
    expect(await screen.findByText('library.deleteDialog.atLeast')).toBeTruthy();
    const field = screen.getByRole('textbox', { name: 'library.deleteDialog.typeName' });
    fireEvent.change(field, { target: { value: 'Profile the pool' } });
    expect(screen.getByRole('button', { name: 'library.deleteDialog.confirm' })).toBeDisabled();
    fireEvent.change(field, { target: { value: '3f9c' } });
    expect(screen.getByRole('button', { name: 'library.deleteDialog.confirm' })).toBeEnabled();
});

it('stays open and says why when the delete fails', async () => {
    m.get.mockResolvedValue({ data: { path: 'a', files: 0, folders: 0, bytes: 0, truncated: false }, response: new Response() });
    m.del.mockResolvedValue({ error: { error: 'folder not found' }, response: new Response(null, { status: 404 }) });
    const onDeleted = vi.fn();
    render(<DeleteFolderDialog projectId="p" folder={{ path: 'a', name: 'a' }} onClose={vi.fn()} onDeleted={onDeleted} />);
    fireEvent.change(screen.getByRole('textbox', { name: 'library.deleteDialog.typeName' }), { target: { value: 'a' } });
    fireEvent.click(screen.getByRole('button', { name: 'library.deleteDialog.confirm' }));
    await waitFor(() => expect(m.notify).toHaveBeenCalledWith('folder not found', 'error'));
    expect(onDeleted).not.toHaveBeenCalled();
});
