import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { createDesignClient } from '@tingly-dev/tingly-design/client';
import type { DesignCreateProjectDialogProps } from '@tingly-dev/tingly-design/react/create';
import { ProjectManager } from './ProjectManager';

vi.mock('react-i18next', () => ({ useTranslation: () => ({ i18n: { language: 'ru' }, t: (key: string) => key.split('.').pop() }) }));
const source = { name: 'a', title: 'Same', kind: 'design' } as const;
function setupApi() {
    return {
        ...createDesignClient({ baseUrl: 'http://localhost/api/v1/design/' }),
        files: vi.fn().mockResolvedValue({ files: {} }),
        createProject: vi.fn().mockResolvedValue({ name: 'actual' }),
        duplicateProject: vi.fn().mockResolvedValue({ name: 'copy-2' }),
        patchProject: vi.fn().mockResolvedValue({ ok: true }),
        trashProject: vi.fn().mockResolvedValue({ id: 'item' }),
        trash: vi.fn().mockResolvedValue([{ ...source, id: 'item' }]),
        restoreTrashed: vi.fn().mockResolvedValue({ name: 'a-2' }),
    };
}
function setup(enabled = true, linked = false) {
    const api = setupApi();
    const open = vi.fn();
    const refresh = vi.fn().mockResolvedValue(undefined);
    render(<ProjectManager api={api} projects={[{ ...source, path: linked ? '/external' : undefined }]} capabilities={enabled ? { write: true, createProject: true, duplicateProject: true, renameProject: true, trashProject: true, trash: true, restoreTrashed: true } : undefined} open={open} refresh={refresh} />);
    return { api, open, refresh };
}

it('keeps project navigation without showing unsupported actions', () => {
    const { open, api } = setup(false);
    fireEvent.click(screen.getByText('Same'));
    expect(open).toHaveBeenCalledWith('a');
    for (const action of ['create','rename','duplicate','move','trash']) expect(screen.queryByText(action)).toBeNull();
    expect(api.trash).not.toHaveBeenCalled();
});

vi.mock('@tingly-dev/tingly-design/react/create', () => ({
    DesignCreateProjectDialog: ({ initialKind, language, projectName, onCancel, onCreated }: DesignCreateProjectDialogProps) => (
        <div role="dialog" data-name={projectName}>
            {initialKind}:{language}
            <button onClick={onCancel}>Cancel</button>
            <button onClick={() => onCreated('actual')}>Done</button>
        </div>
    ),
}));

it('leaves creation to the dialog, renews the UUID on reopen and opens its result even if refresh fails', async () => {
    const { api, open, refresh } = setup();
    const card = screen.getByRole('button', { name: 'motion' });
    fireEvent.click(card);
    const first = await screen.findByRole('dialog');
    expect(first).toHaveTextContent('motion:en');
    const name = first.dataset.name;
    expect(name).toMatch(/^[a-f0-9-]{36}$/);
    fireEvent.click(screen.getByText('Cancel'));
    expect(open).not.toHaveBeenCalled();
    expect(refresh).not.toHaveBeenCalled();
    fireEvent.click(card);
    expect((await screen.findByRole('dialog')).dataset.name).not.toBe(name);
    refresh.mockRejectedValueOnce(new Error('offline'));
    fireEvent.click(screen.getByText('Done'));
    await waitFor(() => expect(open).toHaveBeenCalledWith('actual'));
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(api.createProject).not.toHaveBeenCalled();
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

it('previews an actual board in an inert thumbnail without affecting card navigation', async () => {
    const api = { files: vi.fn().mockResolvedValue({ files: {
        'canvas.json': { content: JSON.stringify({ order: ['Cover.dc.html'], boards: { 'Cover.dc.html': { x: 0, y: 0, w: 960, h: 540 } } }) },
        'Cover.dc.html': { content: '<h1>Real cover</h1><script>alert(1)</script><meta http-equiv="refresh" content="0;url=https://example.org">' },
    } }) };
    const open = vi.fn();
    const width = vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(320);
    const height = vi.spyOn(HTMLElement.prototype, 'clientHeight', 'get').mockReturnValue(180);
    const { container } = render(<ProjectManager api={{ ...setupApi(), ...api }} projects={[source]} capabilities={undefined} open={open} refresh={vi.fn()} />);
    await waitFor(() => expect(container.querySelector('iframe')?.srcdoc).toContain('Real cover'));
    width.mockRestore();
    height.mockRestore();
    const frame = container.querySelector('iframe')!;
    expect(frame.getAttribute('sandbox')).toBe('');
    expect(frame.srcdoc).not.toMatch(/<script|http-equiv="refresh"/i);
    fireEvent.click(screen.getByText('Same'));
    expect(open).toHaveBeenCalledWith('a');
});

it('does not offer managed-only actions for external projects', () => {
    setup(true, true);
    expect(screen.getByText('rename')).toBeVisible();
    expect(screen.queryByText('duplicate')).toBeNull();
    expect(screen.queryByText('move')).toBeNull();
});

it('separates archive read from import and full archive grants', () => {
    const api = setupApi();
    const props = { api, projects: [source], open: vi.fn(), refresh: vi.fn() };
    const { rerender } = render(<ProjectManager {...props} />);
    expect(screen.queryByText('archive')).toBeNull();
    const caps = { archive: true, importArchive: true, write: false, createProject: true };
    rerender(<ProjectManager {...props} capabilities={caps} />);
    expect(screen.getByText('archive')).toBeVisible();
    expect(screen.queryByText('archiveFull')).toBeNull();
    expect(screen.queryByText('importArchive')).toBeNull();
    rerender(<ProjectManager {...props} capabilities={{ ...caps, write: true }} />);
    expect(screen.getByText('importArchive')).toBeVisible();
});
