import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { AddWorkdirDialog } from './AddWorkdirDialog';

const m = vi.hoisted(() => ({ post: vi.fn(), unwrap: vi.fn() }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key }) }));
vi.mock('../../client', async (actual) => ({ onHost: (await actual<typeof import('../../client')>()).onHost, api: { POST: m.post }, unwrap: m.unwrap }));
vi.mock('../common/DirectoryPicker', () => ({
    DirectoryPicker: ({ onClose, onSelect, initialPath, host }: { onClose: () => void; onSelect: (p: string) => void; initialPath?: string; host?: string }) => (
        <div><span data-testid="initial-path">{initialPath ?? ''}</span><span data-testid="picker-host">{host ?? ''}</span><button onClick={() => onSelect('/work/repo')}>pick</button><button onClick={onClose}>dismiss</button></div>
    ),
}));
afterEach(() => { cleanup(); vi.resetAllMocks(); });

it('adds the project as soon as a directory is picked', async () => {
    m.unwrap.mockResolvedValue({ path: '/work/repo' });
    const added = vi.fn();
    render(<AddWorkdirDialog onClose={vi.fn()} onAdded={added} />);
    fireEvent.click(screen.getByText('directory.browse'));
    fireEvent.click(screen.getByText('pick'));
    await waitFor(() => expect(added).toHaveBeenCalledWith({ path: '/work/repo' }));
    expect(m.post).toHaveBeenCalledWith('/api/v1/projects', { body: { type: 'folder', path: '/work/repo' } });
});

it('adds nothing when the picker is dismissed', () => {
    render(<AddWorkdirDialog onClose={vi.fn()} onAdded={vi.fn()} />);
    fireEvent.click(screen.getByText('directory.browse'));
    fireEvent.click(screen.getByText('dismiss'));
    expect(m.post).not.toHaveBeenCalled();
});

it('shows the server error for a picked directory and allows retrying', async () => {
    m.unwrap.mockRejectedValueOnce(new Error('already added')).mockResolvedValueOnce({ path: '/work/repo' });
    const added = vi.fn();
    render(<AddWorkdirDialog onClose={vi.fn()} onAdded={added} />);
    fireEvent.click(screen.getByText('directory.browse'));
    fireEvent.click(screen.getByText('pick'));
    expect(await screen.findByText('already added')).toBeInTheDocument();
    expect(added).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: 'workdir.add' }));
    await waitFor(() => expect(added).toHaveBeenCalled());
});

it('still adds a typed path with the Add button', async () => {
    m.unwrap.mockResolvedValue({ path: '/typed' });
    const added = vi.fn();
    render(<AddWorkdirDialog onClose={vi.fn()} onAdded={added} />);
    fireEvent.change(screen.getByRole('textbox'), { target: { value: ' /typed ' } });
    fireEvent.click(screen.getByRole('button', { name: 'workdir.add' }));
    await waitFor(() => expect(added).toHaveBeenCalled());
    expect(m.post).toHaveBeenCalledWith('/api/v1/projects', { body: { type: 'folder', path: '/typed' } });
});

it('opens the picker at the path already typed', () => {
    render(<AddWorkdirDialog onClose={vi.fn()} onAdded={vi.fn()} />);
    fireEvent.change(screen.getByRole('textbox'), { target: { value: '/work/typed' } });
    fireEvent.click(screen.getByText('directory.browse'));
    expect(screen.getByTestId('initial-path')).toHaveTextContent('/work/typed');
});

// Same shape as New Project's directory field: a heading with its help line,
// the path box with Browse beside it (the shared PathInput), a quiet Cancel.
it('lays out like the New Project dialog', () => {
    render(<AddWorkdirDialog onClose={vi.fn()} onAdded={vi.fn()} />);
    expect(screen.getByText('session.folder')).toBeInTheDocument();
    expect(screen.getByText('workdir.addHelp')).toBeInTheDocument();
    const box = screen.getByRole('textbox', { name: 'session.folder' });
    const row = box.closest('[data-path-input]');
    expect(row).not.toBeNull();
    expect(row).toContainElement(screen.getByRole('button', { name: 'directory.browse' }));
});

it('opens the folder on a remote host: its folders, its project (?host=, D14)', async () => {
    m.unwrap.mockResolvedValue({ id: 'dev~f1', path: '/srv/app' });
    const seen: string[] = [];
    vi.stubGlobal('fetch', (req: Request) => { seen.push(req.url); return Promise.resolve(new Response('{}')); });
    const added = vi.fn();
    render(<AddWorkdirDialog host="dev" onClose={vi.fn()} onAdded={added} />);
    expect(screen.getByText('workdir.addOn')).toBeInTheDocument();
    fireEvent.click(screen.getByText('directory.browse'));
    // The picker browses that host's folders.
    expect(screen.getByTestId('picker-host')).toHaveTextContent('dev');
    fireEvent.click(screen.getByText('pick'));
    await waitFor(() => expect(added).toHaveBeenCalledWith({ id: 'dev~f1', path: '/srv/app' }));
    const [, options] = m.post.mock.calls[0];
    expect(options.body).toEqual({ type: 'folder', path: '/work/repo' });
    // The typed call goes out with ?host=dev.
    await options.fetch(new Request('http://tb.test/api/v1/projects', { method: 'POST' }));
    expect(seen).toEqual(['http://tb.test/api/v1/projects?host=dev']);
    vi.unstubAllGlobals();
});

// A folder that already has a workdir group can get another one
// (.design/workdir-groups.md): the dialog names the group it has, offers
// "<folder> (2)", and can still open the existing group instead.
it('adds another group for a folder that has one, under the suggested name', async () => {
    m.unwrap.mockResolvedValue({ id: 'g2', path: '/work/repo' });
    const added = vi.fn();
    const folders = [{ id: 'g1', path: '/work/repo', name: 'repo' }];
    render(<AddWorkdirDialog onClose={vi.fn()} onAdded={added} folders={folders} />);
    fireEvent.click(screen.getByText('directory.browse'));
    fireEvent.click(screen.getByText('pick'));
    // Picking a folder that has a group does not add it straight away.
    expect(m.post).not.toHaveBeenCalled();
    expect(screen.getByText('workdir.existing')).toBeInTheDocument();
    expect(screen.getByRole('textbox', { name: 'workdir.groupName' })).toHaveAttribute('placeholder', 'repo (2)');
    fireEvent.click(screen.getByRole('button', { name: 'workdir.addGroup' }));
    await waitFor(() => expect(added).toHaveBeenCalled());
    expect(m.post).toHaveBeenCalledWith('/api/v1/projects', { body: { type: 'folder', path: '/work/repo', new_group: true, name: 'repo (2)' } });
});

it('names the new group as typed, or opens the existing group', async () => {
    m.unwrap.mockResolvedValue({ id: 'g1', path: '/work/repo' });
    const folders = [{ id: 'g1', path: '/work/repo/', name: 'repo' }];
    render(<AddWorkdirDialog onClose={vi.fn()} onAdded={vi.fn()} folders={folders} />);
    fireEvent.change(screen.getByRole('textbox', { name: 'session.folder' }), { target: { value: '/work/repo' } });
    fireEvent.change(screen.getByRole('textbox', { name: 'workdir.groupName' }), { target: { value: ' review ' } });
    fireEvent.click(screen.getByRole('button', { name: 'workdir.addGroup' }));
    await waitFor(() => expect(m.post).toHaveBeenCalledWith('/api/v1/projects', { body: { type: 'folder', path: '/work/repo', new_group: true, name: 'review' } }));
    m.post.mockClear();
    fireEvent.click(screen.getByRole('button', { name: 'workdir.openExisting' }));
    await waitFor(() => expect(m.post).toHaveBeenCalledWith('/api/v1/projects', { body: { type: 'folder', path: '/work/repo' } }));
});
