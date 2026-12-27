import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { projectDirectories, primaryPath, RepoField, type RepoEntry } from './RepoField';
import { NewProjectDialog } from './NewProjectDialog';

const m = vi.hoisted(() => ({ post: vi.fn() }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key, i18n: { language: 'en' } }) }));
vi.mock('../../../client', async (actual) => ({ ...await actual<typeof import('../../../client')>(), api: { POST: m.post } }));
// RepoField drives the picker only through onSelect; the real one is covered by its own tests.
vi.mock('../../common/DirectoryPicker', () => ({
    DirectoryPicker: ({ onSelect }: { onSelect: (p: string) => void }) => (
        <button onClick={() => onSelect('/picked/repo')}>stub-pick</button>
    ),
}));

afterEach(() => { cleanup(); vi.clearAllMocks(); });

const inspectOk = () => m.post.mockResolvedValue({ data: { ok: true, root: '/picked/repo', kind: 'git', branch: 'main', dirty: false }, response: new Response() });

it('switches a directory mode in one click, preserves other directories, and keeps a selection', () => {
    const entries: RepoEntry[] = [
        { root: '/repo', branch: 'main', kind: 'git', workspace_mode: 'worktree' },
        { root: '/docs', branch: '', kind: 'directory', workspace_mode: 'shared' },
    ];
    const change = vi.fn();
    const { rerender } = render(<RepoField value={entries} onChange={change} />);
    const mode = screen.getByRole('group', { name: 'repo.mode /repo' });
    const shared = within(mode).getByRole('button', { name: 'shared dir' });
    const worktree = within(mode).getByRole('button', { name: 'git worktree' });
    expect(worktree).toHaveAttribute('aria-pressed', 'true');
    fireEvent.click(worktree);
    expect(change).not.toHaveBeenCalled();
    fireEvent.click(shared);
    expect(change).toHaveBeenCalledWith([{ ...entries[0], workspace_mode: 'shared' }, entries[1]]);
    rerender(<RepoField value={change.mock.calls[0][0]} onChange={change} />);
    expect(shared).toHaveAttribute('aria-pressed', 'true');
    fireEvent.click(worktree);
    expect(change).toHaveBeenLastCalledWith(entries);
    const folder = screen.getByRole('group', { name: 'repo.mode /docs' });
    expect(within(folder).getByRole('button', { name: 'shared dir' })).toHaveAttribute('aria-pressed', 'true');
    for (const button of within(folder).getAllByRole('button')) expect(button).toBeDisabled();
});

const renderField = (value: RepoEntry[] = []) => {
    const change = vi.fn();
    render(<RepoField value={value} onChange={change} />);
    const input = screen.getByPlaceholderText('repo.placeholder') as HTMLInputElement;
    return { change, input, browse: () => fireEvent.click(screen.getByRole('button', { name: 'directory.browse' })) };
};

it('adds the repo directly on a directory pick, without pressing Add', async () => {
    inspectOk();
    const { change, input, browse } = renderField();
    browse();
    fireEvent.click(screen.getByRole('button', { name: 'stub-pick' }));
    await waitFor(() => expect(m.post).toHaveBeenCalledWith('/api/v1/projects/directories/inspect', { body: { path: '/picked/repo' } }));
    await waitFor(() => expect(change).toHaveBeenCalledWith([{ root: '/picked/repo', branch: 'main', kind: 'git', workspace_mode: 'worktree', dirty: false }]));
    // The picked path never sits in the field: a successful pick leaves it empty.
    expect(input.value).toBe('');
    expect(screen.getByRole('button', { name: 'repo.add' })).toBeDisabled();
});

it('keeps the Add button for a typed path', async () => {
    inspectOk();
    const { change, input } = renderField();
    fireEvent.change(input, { target: { value: '/typed/repo' } });
    fireEvent.click(screen.getByRole('button', { name: 'repo.add' }));
    await waitFor(() => expect(m.post).toHaveBeenCalledWith('/api/v1/projects/directories/inspect', { body: { path: '/typed/repo' } }));
    await waitFor(() => expect(change).toHaveBeenCalledWith([{ root: '/picked/repo', branch: 'main', kind: 'git', workspace_mode: 'worktree', dirty: false }]));
    expect(input.value).toBe('');
});

it('on a failed inspect the picked path stays in the field with the error', async () => {
    m.post.mockResolvedValue({ data: { ok: false, error: 'not a git repository' }, response: new Response() });
    const { change, input, browse } = renderField();
    browse();
    fireEvent.click(screen.getByRole('button', { name: 'stub-pick' }));
    await waitFor(() => expect(input.value).toBe('/picked/repo'));
    expect(screen.getByText('not a git repository')).toBeTruthy();
    expect(change).not.toHaveBeenCalled();
});


it('accepts a non-Git directory as a shared workspace', async () => {
    m.post.mockResolvedValue({ data: { ok: true, root: '/docs', kind: 'directory' }, response: new Response() });
    const { change, input } = renderField();
    fireEvent.change(input, { target: { value: '/docs' } });
    fireEvent.click(screen.getByRole('button', { name: 'repo.add' }));
    await waitFor(() => expect(m.post).toHaveBeenCalledWith('/api/v1/projects/directories/inspect', { body: { path: '/docs' } }));
    await waitFor(() => expect(change).toHaveBeenCalledWith([{ root: '/docs', branch: '', kind: 'directory', workspace_mode: 'shared', dirty: undefined }]));
});

it('starts a repository with no commits in shared mode, since worktree needs a commit', async () => {
    m.post.mockResolvedValue({ data: { ok: true, root: '/empty/repo', kind: 'git', branch: 'main', dirty: false, empty: true }, response: new Response() });
    const { change, input } = renderField();
    fireEvent.change(input, { target: { value: '/empty/repo' } });
    fireEvent.click(screen.getByRole('button', { name: 'repo.add' }));
    await waitFor(() => expect(change).toHaveBeenCalledWith([{ root: '/empty/repo', branch: 'main', kind: 'git', workspace_mode: 'shared', dirty: false, empty: true }]));
});

it('shows a no-commits hint for an empty repository', () => {
    render(<RepoField value={[{ root: '/empty/repo', branch: 'main', kind: 'git', workspace_mode: 'shared', empty: true }]} onChange={vi.fn()} />);
    expect(screen.getByText('repo.noCommits')).toBeTruthy();
});

it('creates with the selected directory and explicit primary', async () => {
    inspectOk();
    const create = vi.fn().mockResolvedValue(undefined);
    render(<NewProjectDialog open onClose={vi.fn()} onCreate={create} />);
    fireEvent.change(screen.getByLabelText('project.name'), { target: { value: 'Example' } });
    fireEvent.change(screen.getByPlaceholderText('repo.placeholder'), { target: { value: '/picked/repo' } });
    fireEvent.click(screen.getByRole('button', { name: 'repo.add' }));
    await screen.findByText('repo.primary');
    fireEvent.click(screen.getByRole('button', { name: 'project.create' }));
    await waitFor(() => expect(create).toHaveBeenCalledWith({ name: 'Example', goal: '', directories: [{ path: '/picked/repo', workspace_mode: 'worktree' }], primary_repo_path: '/picked/repo' }));
});

it('treats a project without repos as having no directories, instead of crashing', () => {
    expect(projectDirectories({ repos: null as never, primary_repo_path: '' })).toEqual([]);
    expect(primaryPath({ repos: null as never, primary_repo_path: '' })).toBe('');
});

it('links a Git directory to its remote page and its GitHub branch, in a new tab', () => {
    renderField([
        { root: '/code/api', branch: 'feat/x', kind: 'git', workspace_mode: 'worktree', remote_url: 'https://github.com/acme/api' },
        { root: '/code/sdk', branch: 'main', kind: 'git', workspace_mode: 'worktree', remote_url: 'https://gitlab.acme.dev/pay/sdk' },
        { root: '/code/local', branch: 'main', kind: 'git', workspace_mode: 'worktree' },
    ]);
    const links = screen.getAllByRole('link', { name: 'repo.openRemote' });
    expect(links.map((a) => a.getAttribute('href'))).toEqual(['https://github.com/acme/api', 'https://gitlab.acme.dev/pay/sdk']);
    for (const a of links) {
        expect(a.getAttribute('target')).toBe('_blank');
        expect(a.getAttribute('rel')).toBe('noopener noreferrer');
    }
    // Only GitHub's branch page has a known shape.
    expect(screen.getByRole('link', { name: 'repo.baseOnRemote' }).getAttribute('href')).toBe('https://github.com/acme/api/tree/feat/x');
    expect(screen.queryAllByRole('link')).toHaveLength(3);
});

it('reads the remote page from the project and from an inspected directory', async () => {
    expect(projectDirectories({ repos: [{ path: '/code/api', base_branch: 'main', kind: 'git', remote_url: 'https://github.com/acme/api' }] })[0].remote_url).toBe('https://github.com/acme/api');
    m.post.mockResolvedValue({ data: { ok: true, root: '/picked/repo', kind: 'git', branch: 'main', remote_url: 'https://github.com/acme/repo' }, response: new Response() });
    const { change, browse } = renderField();
    browse();
    fireEvent.click(screen.getByRole('button', { name: 'stub-pick' }));
    await waitFor(() => expect(change).toHaveBeenCalledWith([expect.objectContaining({ root: '/picked/repo', remote_url: 'https://github.com/acme/repo' })]));
});

it('takes a path through the shared PathInput, with Browse and Add beside it', () => {
    render(<RepoField value={[]} onChange={vi.fn()} />);
    const row = screen.getByPlaceholderText('repo.placeholder').closest('[data-path-input]');
    expect(row).not.toBeNull();
    expect(row).toContainElement(screen.getByRole('button', { name: 'directory.browse' }));
    expect(row).toContainElement(screen.getByRole('button', { name: 'repo.add' }));
});
