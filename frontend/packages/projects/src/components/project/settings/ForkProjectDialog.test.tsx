import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom';
import { ForkProjectDialog } from './ForkProjectDialog';
import { ProjectsHostProvider } from '../../../host/ProjectsHost';

const m = vi.hoisted(() => ({ post: vi.fn(), get: vi.fn() }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string, o?: { name?: string; count?: number; size?: string }) => (o?.name != null ? `${key}:${o.name}` : o?.count != null ? `${key}:${o.count}:${o.size ?? ''}` : key) }) }));
vi.mock('../../../client', async (actual) => ({ ...await actual<typeof import('../../../client')>(), api: { POST: m.post, GET: m.get } }));
const host = { paths: { list: '/projects', project: (id: string) => `/projects/${id}`, folder: () => '/folders' } };
const project = { id: 'p', type: 'project', name: 'Origin', goal: '', instructions: '', repos: [], coordinator_model: '', thread_model: '', max_running_threads: 4 };
const fork = { id: 'f', name: 'Origin (fork)' };
const ok = (data: unknown) => ({ data, response: new Response() });
const idle = { state: '', files: 0, files_total: 0, bytes: 0, bytes_total: 0 };
afterEach(() => { cleanup(); vi.clearAllMocks(); vi.useRealTimers(); });

// preview answers the dialog's GET of what a fork could copy, and the library
// copy's progress after that, one status per read.
function preview(p: object, ...copies: object[]) {
    m.get.mockImplementation((path: string) => {
        if (path === '/api/v1/projects/{id}/fork') return Promise.resolve(ok(p));
        return Promise.resolve(ok(copies.length > 1 ? copies.shift() : copies[0]));
    });
}

// Where shows the route the page is on now, so the move to the fork is visible.
function Where() {
    return <div data-testid="where">{useLocation().pathname}</div>;
}

function open() {
    render(
        <ProjectsHostProvider host={host}>
            <MemoryRouter initialEntries={['/projects/p']}>
                <Routes>
                    <Route path="/projects/p" element={<ForkProjectDialog project={project as never} open onClose={vi.fn()} />} />
                    <Route path="/projects/f" element={<div>the fork</div>} />
                    <Route path="*" element={<Where />} />
                </Routes>
            </MemoryRouter>
        </ProjectsHostProvider>,
    );
    return screen.getByRole('textbox', { name: 'project.name' }) as HTMLInputElement;
}

it('prefers "<source> (fork)" as the default name and explains what is copied', () => {
    preview({ library_files: 3, library_bytes: 2048, memory_files: 2, schedules: 1 });
    const field = open();
    expect(field.value).toBe('Origin (fork)');
    expect(screen.getByText('projectSettings.forkCopies')).toBeTruthy();
    expect(screen.getByText('projectSettings.forkNotCopied')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'projectSettings.fork' })).toBeEnabled();
});

it('forks under the given name and moves to the new project', async () => {
    preview({ library_files: 3, library_bytes: 2048, memory_files: 2, schedules: 1 });
    m.post.mockResolvedValue(ok({ project: fork, library_copy: idle }));
    const field = open();
    fireEvent.change(field, { target: { value: '  Round two  ' } });
    fireEvent.click(screen.getByRole('button', { name: 'projectSettings.fork' }));
    await waitFor(() => expect(m.post).toHaveBeenCalledWith('/api/v1/projects/{id}/fork', { params: { path: { id: 'p' } }, body: { name: 'Round two', library: true, memory: true, schedules: false } }));
    await waitFor(() => expect(screen.getByText('the fork')).toBeTruthy());
});

it('sizes each part and defaults to the library and memory, not the schedules', async () => {
    preview({ library_files: 3, library_bytes: 2048, memory_files: 2, schedules: 1 });
    open();
    expect(await screen.findByText(/projectSettings.forkLibrarySize:3:2 KB/)).toBeTruthy();
    expect(screen.getByRole('checkbox', { name: 'projectSettings.forkLibrary' })).toBeChecked();
    expect(screen.getByRole('checkbox', { name: 'projectSettings.forkMemory' })).toBeChecked();
    expect(screen.getByRole('checkbox', { name: 'projectSettings.forkSchedules' })).not.toBeChecked();
});

it('sends what was chosen, and cannot choose a part the source does not have', async () => {
    preview({ library_files: 3, library_bytes: 2048, memory_files: 0, schedules: 2 });
    m.post.mockResolvedValue(ok({ project: fork, library_copy: idle }));
    open();
    await screen.findByText('projectSettings.forkMemoryEmpty');
    const memory = screen.getByRole('checkbox', { name: 'projectSettings.forkMemory' });
    expect(memory).toBeDisabled();
    expect(memory).not.toBeChecked();
    fireEvent.click(screen.getByRole('checkbox', { name: 'projectSettings.forkLibrary' }));
    fireEvent.click(screen.getByRole('checkbox', { name: 'projectSettings.forkSchedules' }));
    fireEvent.click(screen.getByRole('button', { name: 'projectSettings.fork' }));
    await waitFor(() => expect(m.post).toHaveBeenCalledWith('/api/v1/projects/{id}/fork', { params: { path: { id: 'p' } }, body: { name: 'Origin (fork)', library: false, memory: false, schedules: true } }));
});

it('shows the library copy and opens the fork when it is done', async () => {
    preview(
        { library_files: 3, library_bytes: 2048, memory_files: 0, schedules: 0 },
        { state: 'copying', files: 2, files_total: 3, bytes: 1024, bytes_total: 2048 },
        { state: 'done', files: 3, files_total: 3, bytes: 2048, bytes_total: 2048 },
    );
    m.post.mockResolvedValue(ok({ project: fork, library_copy: { state: 'copying', files: 0, files_total: 3, bytes: 0, bytes_total: 2048 } }));
    open();
    fireEvent.click(screen.getByRole('button', { name: 'projectSettings.fork' }));
    expect(await screen.findByText('projectSettings.forkCopyingTitle:Origin (fork)')).toBeTruthy();
    expect(screen.getByRole('progressbar')).toBeTruthy();
    await waitFor(() => expect(screen.getByText('the fork')).toBeTruthy(), { timeout: 3000 });
});

it('keeps a failed copy on screen with a way into the fork', async () => {
    preview(
        { library_files: 3, library_bytes: 2048, memory_files: 0, schedules: 0 },
        { state: 'failed', files: 1, files_total: 3, bytes: 10, bytes_total: 2048, error: 'disk full' },
    );
    m.post.mockResolvedValue(ok({ project: fork, library_copy: { state: 'copying', files: 0, files_total: 3, bytes: 0, bytes_total: 2048 } }));
    open();
    fireEvent.click(screen.getByRole('button', { name: 'projectSettings.fork' }));
    expect(await screen.findByText('projectSettings.forkCopyFailed', {}, { timeout: 3000 })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'projectSettings.forkOpenNow' }));
    await waitFor(() => expect(screen.getByText('the fork')).toBeTruthy());
});

it('stays put when closed while a progress read is in flight', async () => {
    let answer: (v: unknown) => void = () => {};
    const inFlight = new Promise((resolve) => { answer = resolve; });
    m.get.mockImplementation((path: string) => {
        if (path === '/api/v1/projects/{id}/fork') return Promise.resolve(ok({ library_files: 3, library_bytes: 2048, memory_files: 0, schedules: 0 }));
        return inFlight;
    });
    m.post.mockResolvedValue(ok({ project: fork, library_copy: { state: 'copying', files: 0, files_total: 3, bytes: 0, bytes_total: 2048 } }));
    open();
    fireEvent.click(screen.getByRole('button', { name: 'projectSettings.fork' }));
    await screen.findByText('projectSettings.forkCopyingTitle:Origin (fork)');
    await waitFor(() => expect(m.get).toHaveBeenCalledWith('/api/v1/projects/{id}/library/copy', expect.anything()), { timeout: 2000 });
    fireEvent.click(screen.getByRole('button', { name: 'common.close' }));
    answer(ok({ state: 'done', files: 3, files_total: 3, bytes: 2048, bytes_total: 2048 }));
    const reads = m.get.mock.calls.length;
    await new Promise((r) => setTimeout(r, 1200));
    expect(screen.queryByText('the fork')).toBeNull();
    expect(m.get.mock.calls.length).toBe(reads);
});
