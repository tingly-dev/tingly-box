import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { ProjectManager } from './ProjectManager';

vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key.split('.').pop() }) }));
const source = { name: 'a', title: 'Same', kind: 'design' } as const;
function setup(enabled = true) {
    const api = {
        createProject: vi.fn().mockResolvedValue({ name: 'actual' }),
        duplicateProject: vi.fn().mockResolvedValue({ name: 'copy-2' }),
        patchProject: vi.fn().mockResolvedValue({ ok: true }),
        trashProject: vi.fn().mockResolvedValue({ id: 'item' }),
        trash: vi.fn().mockResolvedValue([{ ...source, id: 'item' }]),
        restoreTrashed: vi.fn().mockResolvedValue({ name: 'a-2' }),
    };
    const open = vi.fn();
    const refresh = vi.fn().mockResolvedValue(undefined);
    render(<ProjectManager api={api} projects={[source]} can={() => enabled} open={open} refresh={refresh} />);
    return { api, open, refresh };
}

it('keeps project navigation without showing unsupported actions', () => {
    const { open, api } = setup(false);
    fireEvent.click(screen.getByText('Same'));
    expect(open).toHaveBeenCalledWith('a');
    for (const action of ['create','rename','duplicate','move','trash']) expect(screen.queryByText(action)).toBeNull();
    expect(api.trash).not.toHaveBeenCalled();
});

it('selects from six blank types and opens the returned project', async () => {
    const { api, open, refresh } = setup();
    fireEvent.change(screen.getByRole('textbox'), { target: { value: ' Same ' } });
    fireEvent.mouseDown(screen.getByRole('combobox'));
    expect(screen.getAllByRole('option')).toHaveLength(6);
    fireEvent.click(screen.getByRole('option', { name: 'motion' }));
    fireEvent.click(screen.getByText('create'));
    await waitFor(() => expect(open).toHaveBeenCalledWith('actual'));
    expect(api.createProject).toHaveBeenCalledWith(expect.any(String), 'Same', 'motion');
    expect(refresh).toHaveBeenCalledOnce();
});

it('does not navigate on duplicate failure, then opens the actual copy on retry', async () => {
    const { api, open, refresh } = setup();
    api.duplicateProject.mockRejectedValueOnce({ status: 409 });
    fireEvent.click(screen.getByText('duplicate'));
    await screen.findByText('conflict');
    expect(open).not.toHaveBeenCalled();
    fireEvent.click(screen.getByText('duplicate'));
    await waitFor(() => expect(open).toHaveBeenCalledWith('copy-2'));
    expect(refresh).toHaveBeenCalledOnce();
});

it('restores by trash id and opens the collision-safe returned name', async () => {
    const { api, open, refresh } = setup();
    fireEvent.click(screen.getByText('trash'));
    fireEvent.click(await screen.findByText('restore'));
    await waitFor(() => expect(open).toHaveBeenCalledWith('a-2'));
    expect(api.restoreTrashed).toHaveBeenCalledWith('item');
    expect(refresh).toHaveBeenCalledOnce();
});

it('renames by stable project name, disables blank titles and only retries the failed refresh', async () => {
    const { api, refresh } = setup();
    refresh.mockRejectedValueOnce(new Error('offline'));
    fireEvent.click(screen.getByText('rename'));
    const input = screen.getByDisplayValue('Same');
    fireEvent.change(input, { target: { value: ' ' } });
    expect(screen.getByText('save')).toBeDisabled();
    fireEvent.change(input, { target: { value: ' Next ' } });
    fireEvent.click(screen.getByText('save'));
    fireEvent.click(await screen.findByText('retry'));
    await waitFor(() => expect(refresh).toHaveBeenCalledTimes(2));
    expect(api.patchProject).toHaveBeenCalledExactlyOnceWith('a', { title: 'Next' });
});

it('requires confirmation before moving a project to trash', async () => {
    const { api, refresh } = setup();
    fireEvent.click(screen.getByText('move'));
    expect(api.trashProject).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: 'move' }));
    await waitFor(() => expect(refresh).toHaveBeenCalledOnce());
    expect(api.trashProject).toHaveBeenCalledExactlyOnceWith('a');
});
