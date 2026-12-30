import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { DirectoryPicker } from './DirectoryPicker';

const m = vi.hoisted(() => ({ fetch: vi.fn(), t: (key: string) => key }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: m.t }) }));
vi.mock('../../client', () => ({ apiFetch: m.fetch }));
afterEach(() => { cleanup(); vi.resetAllMocks(); });

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status });
const listing = (over: Record<string, unknown> = {}) => json({ home: '/home/me', root: '/home/me', path: '.', absolute: '/home/me', directories: [], ...over });
const folders = () => within(screen.getByRole('list', { name: 'directory.folders' }));
const selected = () => screen.getByTestId('directory-selected');
const showsSelected = (path: string) => waitFor(() => expect(selected()).toHaveTextContent(path));
const sent = (i: number) => JSON.parse(m.fetch.mock.calls[i][1].body);

it('starts at home, navigates and returns the selected directory', async () => {
    m.fetch.mockResolvedValueOnce(listing({ directories: ['work'] }))
        .mockResolvedValueOnce(listing({ path: 'work', absolute: '/home/me/work' }));
    const select = vi.fn();
    render(<DirectoryPicker onClose={vi.fn()} onSelect={select} />);
    fireEvent.click(await folders().findByText('work'));
    await showsSelected('/home/me/work');
    fireEvent.click(screen.getByRole('button', { name: 'directory.select' }));
    expect(select).toHaveBeenCalledWith('/home/me/work');
    expect(sent(0)).toEqual({ path: '.', hidden: false });
    expect(sent(1)).toEqual({ path: '/home/me/work', hidden: false });
});

it('opens at the path the dialog already has', async () => {
    m.fetch.mockResolvedValueOnce(listing({ path: 'work', absolute: '/home/me/work', directories: ['app'] }));
    render(<DirectoryPicker initialPath="/home/me/work" onClose={vi.fn()} onSelect={vi.fn()} />);
    await showsSelected('/home/me/work');
    expect(sent(0)).toEqual({ path: '/home/me/work', hidden: false });
    expect(screen.getByText('app')).toBeInTheDocument();
});

it('starts its breadcrumbs at the allowed root, without repeating it', async () => {
    m.fetch.mockResolvedValueOnce(listing());
    render(<DirectoryPicker onClose={vi.fn()} onSelect={vi.fn()} />);
    await showsSelected('/home/me');
    const trail = screen.getByRole('navigation', { name: 'directory.currentLocation' });
    expect(within(trail).getAllByRole('button')).toHaveLength(1);
    expect(within(trail).getByRole('button', { name: 'directory.home' })).toBeInTheDocument();
});

it('explains a rejected request and allows retrying', async () => {
    m.fetch.mockResolvedValueOnce(new Response('', { status: 403 }))
        .mockResolvedValueOnce(listing());
    render(<DirectoryPicker onClose={vi.fn()} onSelect={vi.fn()} />);
    expect(await screen.findByText('directory.blocked')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'directory.retry' }));
    await showsSelected('/home/me');
});

it('shows the server message when it wrote one', async () => {
    m.fetch.mockResolvedValueOnce(json({ error: 'cannot browse this directory' }, 400));
    render(<DirectoryPicker onClose={vi.fn()} onSelect={vi.fn()} />);
    expect(await screen.findByText('cannot browse this directory')).toBeInTheDocument();
});

it('keeps the path it could not browse visible', async () => {
    m.fetch.mockResolvedValueOnce(new Response('', { status: 400 }));
    render(<DirectoryPicker initialPath="/nope" onClose={vi.fn()} onSelect={vi.fn()} />);
    expect(await screen.findByText('directory.failed')).toBeInTheDocument();
    expect(screen.getByText('/nope', { selector: 'p' })).toBeInTheDocument();
});

it('returns home after a directory becomes unavailable', async () => {
    m.fetch.mockResolvedValueOnce(listing({ directories: ['work'] }))
        .mockResolvedValueOnce(new Response('', { status: 400 }))
        .mockResolvedValueOnce(listing({ directories: ['work'] }));
    render(<DirectoryPicker onClose={vi.fn()} onSelect={vi.fn()} />);
    expect(screen.getByRole('button', { name: 'directory.parent' })).toBeDisabled();
    fireEvent.click(await folders().findByText('work'));
    await screen.findByText('directory.failed');
    expect(screen.getByRole('button', { name: 'directory.select' })).toBeDisabled();
    fireEvent.click(screen.getAllByRole('button', { name: 'directory.home' })[0]);
    await showsSelected('/home/me');
    expect(sent(2)).toEqual({ path: '.', hidden: false });
});

it('goes to the parent directory and preserves backslashes in Unix names', async () => {
    m.fetch.mockResolvedValueOnce(listing({ directories: ['a\\b'] }))
        .mockResolvedValueOnce(listing({ path: 'a\\b', absolute: '/home/me/a\\b' }))
        .mockResolvedValueOnce(listing({ directories: ['a\\b'] }));
    const select = vi.fn();
    render(<DirectoryPicker onClose={vi.fn()} onSelect={select} />);
    fireEvent.click(await folders().findByText('a\\b'));
    await showsSelected('/home/me/a\\b');
    fireEvent.click(screen.getByRole('button', { name: 'directory.select' }));
    expect(select).toHaveBeenCalledWith('/home/me/a\\b');
    fireEvent.click(screen.getByRole('button', { name: 'directory.parent' }));
    await showsSelected('/home/me');
});

it('returns a Windows path and lets a breadcrumb navigate to an ancestor', async () => {
    m.fetch.mockResolvedValueOnce(listing({ home: 'C:\\Users\\me', root: 'C:\\Users\\me', absolute: 'C:\\Users\\me', directories: ['work'] }))
        .mockResolvedValueOnce(listing({ home: 'C:\\Users\\me', root: 'C:\\Users\\me', path: 'work', absolute: 'C:\\Users\\me\\work', directories: ['app'] }))
        .mockResolvedValueOnce(listing({ home: 'C:\\Users\\me', root: 'C:\\Users\\me', path: 'work\\app', absolute: 'C:\\Users\\me\\work\\app' }))
        .mockResolvedValueOnce(listing({ home: 'C:\\Users\\me', root: 'C:\\Users\\me', path: 'work', absolute: 'C:\\Users\\me\\work', directories: ['app'] }));
    const select = vi.fn();
    render(<DirectoryPicker onClose={vi.fn()} onSelect={select} />);
    fireEvent.click(await folders().findByText('work'));
    fireEvent.click(await folders().findByText('app'));
    await showsSelected('C:\\Users\\me\\work\\app');
    fireEvent.click(screen.getByRole('button', { name: 'directory.select' }));
    expect(select).toHaveBeenCalledWith('C:\\Users\\me\\work\\app');
    fireEvent.click(screen.getByRole('button', { name: 'work' }));
    await showsSelected('C:\\Users\\me\\work');
    expect(sent(3)).toEqual({ path: 'C:\\Users\\me\\work', hidden: false });
});

it('stops going up at the root the server allowed', async () => {
    m.fetch.mockResolvedValueOnce(listing({ home: '/home/me', root: '/srv/repo', absolute: '/srv/repo', directories: ['src'] }));
    render(<DirectoryPicker onClose={vi.fn()} onSelect={vi.fn()} />);
    await showsSelected('/srv/repo');
    expect(screen.getByRole('button', { name: 'directory.parent' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'repo' })).toBeInTheDocument();
});

it('navigates to a typed path', async () => {
    m.fetch.mockResolvedValueOnce(listing())
        .mockResolvedValueOnce(listing({ root: '/srv/repo', absolute: '/srv/repo', directories: ['src'] }));
    const select = vi.fn();
    render(<DirectoryPicker onClose={vi.fn()} onSelect={select} />);
    await showsSelected('/home/me');
    fireEvent.change(screen.getByRole('textbox', { name: 'directory.path' }), { target: { value: '/srv/repo' } });
    fireEvent.click(screen.getByRole('button', { name: 'directory.go' }));
    await showsSelected('/srv/repo');
    expect(sent(1)).toEqual({ path: '/srv/repo', hidden: false });
    fireEvent.click(screen.getByRole('button', { name: 'directory.select' }));
    expect(select).toHaveBeenCalledWith('/srv/repo');
});

it('filters the folders it shows', async () => {
    m.fetch.mockResolvedValueOnce(listing({ directories: ['alpha', 'beta'] }));
    render(<DirectoryPicker onClose={vi.fn()} onSelect={vi.fn()} />);
    await folders().findByText('alpha');
    fireEvent.change(screen.getByRole('textbox', { name: 'directory.filter' }), { target: { value: 'bet' } });
    expect(folders().queryByText('alpha')).not.toBeInTheDocument();
    expect(folders().getByText('beta')).toBeInTheDocument();
    fireEvent.change(screen.getByRole('textbox', { name: 'directory.filter' }), { target: { value: 'zzz' } });
    expect(screen.getByText('directory.noMatch')).toBeInTheDocument();
});

it('asks for hidden folders only when told to', async () => {
    m.fetch.mockResolvedValueOnce(listing({ directories: ['work'] }))
        .mockResolvedValueOnce(listing({ directories: ['.config', 'work'] }));
    render(<DirectoryPicker onClose={vi.fn()} onSelect={vi.fn()} />);
    await folders().findByText('work');
    expect(folders().queryByText('.config')).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('checkbox', { name: 'directory.showHidden' }));
    await folders().findByText('.config');
    expect(sent(1)).toEqual({ path: '/home/me', hidden: true });
});

it('creates a folder in the current directory and opens it', async () => {
    m.fetch.mockResolvedValueOnce(listing({ directories: ['work'] }))
        .mockResolvedValueOnce(json({ absolute: '/home/me/new' }))
        .mockResolvedValueOnce(listing({ path: 'new', absolute: '/home/me/new', directories: [] }));
    render(<DirectoryPicker onClose={vi.fn()} onSelect={vi.fn()} />);
    await folders().findByText('work');
    fireEvent.click(screen.getByRole('button', { name: 'directory.newFolder' }));
    fireEvent.change(screen.getByRole('textbox', { name: 'directory.folderName' }), { target: { value: 'new' } });
    fireEvent.click(screen.getByRole('button', { name: 'directory.create' }));
    await showsSelected('/home/me/new');
    expect(m.fetch.mock.calls[1][0]).toBe('/api/v1/projects/directories/create');
    expect(sent(1)).toEqual({ path: '/home/me', name: 'new' });
    expect(sent(2)).toEqual({ path: '/home/me/new', hidden: false });
});

it('keeps the create box open with the server reason when the name is taken', async () => {
    m.fetch.mockResolvedValueOnce(listing())
        .mockResolvedValueOnce(json({ error: 'a folder with that name already exists' }, 409));
    render(<DirectoryPicker onClose={vi.fn()} onSelect={vi.fn()} />);
    await showsSelected('/home/me');
    fireEvent.click(screen.getByRole('button', { name: 'directory.newFolder' }));
    fireEvent.change(screen.getByRole('textbox', { name: 'directory.folderName' }), { target: { value: 'work' } });
    fireEvent.click(screen.getByRole('button', { name: 'directory.create' }));
    expect(await screen.findByText('a folder with that name already exists')).toBeInTheDocument();
    expect(screen.getByRole('textbox', { name: 'directory.folderName' })).toHaveValue('work');
});

it('ignores a late response after returning home', async () => {
    let finish!: (response: Response) => void;
    m.fetch.mockResolvedValueOnce(listing({ directories: ['work'] }))
        .mockImplementationOnce(() => new Promise<Response>((resolve) => { finish = resolve; }))
        .mockResolvedValueOnce(listing());
    render(<DirectoryPicker onClose={vi.fn()} onSelect={vi.fn()} />);
    fireEvent.click(await folders().findByText('work'));
    fireEvent.click(screen.getAllByRole('button', { name: 'directory.home' })[0]);
    await showsSelected('/home/me');
    finish(listing({ path: 'work', absolute: '/home/me/work', directories: ['stale'] }));
    await waitFor(() => expect(screen.queryByText('stale')).not.toBeInTheDocument());
});
