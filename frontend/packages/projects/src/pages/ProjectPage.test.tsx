import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { useState } from 'react';
import { MemoryRouter, Route, Routes, useLocation, useNavigate } from 'react-router-dom';
import { afterEach, expect, it, vi } from 'vitest';
import { resetPermissionModes } from '../components/workdir/PermissionModeSelect';
import ProjectPage, { forgetProjectDetails } from './ProjectPage';
import { writeLocal } from '../utils/storage';
import { useProjectEvents } from '../hooks/useProjectEvents';
import { ProjectsHostProvider } from '../host/ProjectsHost';

const m = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn(), post: vi.fn(), patch: vi.fn(), placement: { overview: 'side', thread: 'side', overviewFloat: false, setThread: vi.fn() } }));
const transcript = vi.hoisted(() => vi.fn());
// How often the mocked panes rendered: a streamed thread event must not render the page around the thread.
const renders = vi.hoisted(() => ({ conversation: 0, thread: 0 }));
const emptyTranscript = () => ({ events: [] as unknown[], apply: vi.fn(), edit: vi.fn(), catchUp: vi.fn(async () => undefined), subagents: {} });
transcript.mockImplementation(emptyTranscript);
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key }) }));
vi.mock('../client', async (actual) => ({ ...await actual<typeof import('../client')>(), api: { GET: m.get, PUT: m.put, POST: m.post, PATCH: m.patch } }));
vi.mock('../hooks/useProjectEvents', () => ({ useProjectEvents: vi.fn() }));
// The shared list, as the split page reads it to restore a remembered grid: a project and a folder.
vi.mock('../hooks/useProjectList', () => ({ useProjectList: (enabled = true) => ({ all: enabled ? [{ id: 'p', type: 'project' }, { id: 'q', type: 'project' }, { id: 'f', type: 'folder', path: '/work' }] : null }) }));
vi.mock('../hooks/useTranscript', () => ({ useTranscript: transcript }));
vi.mock('../components/project/ConversationPane', () => ({ ConversationPane: ({ composerContext, disabledReason, autoAnswerControl, onSend, busy, disabled, nextPrompt }: { composerContext: React.ReactNode; disabledReason: React.ReactNode; autoAnswerControl?: React.ReactNode; onSend: (text: string, attachments: never[]) => Promise<boolean>; busy: boolean; disabled: boolean; nextPrompt?: string }) => { renders.conversation++; return <div data-testid="defaults" data-busy={busy} data-disabled={disabled} data-next-prompt={nextPrompt ?? ''}>{disabledReason}{composerContext}{autoAnswerControl}<button onClick={() => void onSend("hello", [])}>send message</button><button onClick={() => void onSend("/clear", [])}>new session</button></div>; } }));
// The Overview stands in as one button, plus the real Needs you view it is handed (the page's decision cards live there).
vi.mock('../components/project/OverviewPane', async () => {
    const { NeedsYouView } = await vi.importActual<typeof import('../components/project/NeedsYouView')>('../components/project/NeedsYouView');
    return {
        OverviewPane: ({ onOpen, needs, threads }: { onOpen: (id: string) => void; needs?: Omit<Parameters<typeof NeedsYouView>[0], 'threads' | 'onOpen'>; threads: Parameters<typeof NeedsYouView>[0]['threads'] }) => (
            <>
                <button onClick={() => onOpen('a')}>open thread</button>
                {needs && <NeedsYouView {...needs} threads={threads} onOpen={onOpen} />}
            </>
        ),
    };
});
vi.mock('../components/workspace/WorkspaceLayout', () => ({ useWorkspacePane: () => ({ narrow: false, reveal: vi.fn() }), WorkspaceLayout: ({ main, side }: { main: React.ReactNode; side: React.ReactNode }) => <>{main}{side}</> }));
vi.mock('../hooks/usePlacement', () => ({ usePlacement: () => m.placement }));
vi.mock('../components/project/ThreadPanel', () => ({ ThreadPanel: ({ onPopOut, composerContext, modelControl, effortControl, belowComposer, quotaRing, settingsSaving, canSend, onBack, liveTasks, nextPrompt }: { onPopOut?: () => void; nextPrompt?: string; liveTasks?: unknown[]; quotaRing?: React.ReactNode; composerContext: React.ReactNode; modelControl: React.ReactNode; effortControl: React.ReactNode; belowComposer: React.ReactNode; settingsSaving: boolean; canSend: () => boolean; onBack: () => void }) => { renders.thread++; return <div data-testid="thread" data-next-prompt={nextPrompt ?? ''} data-live-tasks={liveTasks?.length ?? 0} data-saving={settingsSaving} data-can-send={canSend()}><button onClick={onBack}>back</button>{onPopOut && <button onClick={onPopOut}>window.float</button>}{quotaRing}{modelControl}{effortControl}{composerContext}{belowComposer}</div>; } }));
vi.mock('../components/ModelPicker', () => ({ ModelPicker: ({ value, defaultLabel, disabled, onChange }: { value: string; defaultLabel?: string; disabled?: boolean; onChange: (v: string) => void }) => <button disabled={disabled} onClick={() => onChange('worker-choice')}>{value || defaultLabel}</button> }));
const host = { paths: { list: '/projects', project: (id: string) => `/projects/${id}`, folder: () => '/folders' } };
const p = { id: 'p', type: 'project', main_thread_id: 'main', name: 'Project', thread_model: 'project-choice', thread_permission_mode: 'auto', primary_repo_path: '/one', repos: [{ path: '/one', base_branch: 'main', kind: 'git', workspace_mode: 'worktree' }, { path: '/two', base_branch: 'main', kind: 'git', workspace_mode: 'shared' }] };
const a = { id: 'a', project_id: 'p', model: 'observed-upstream', status: 'idle' };
const b = { id: 'b', project_id: 'p', model_override: 'sibling-choice', status: 'idle' };
function Switch() { const nav = useNavigate(); return <button onClick={() => nav('/projects/p?thread=b')}>switch</button>; }
afterEach(() => { forgetProjectDetails(); resetPermissionModes(); m.placement.thread = 'side'; cleanup(); localStorage.clear(); vi.clearAllMocks(); transcript.mockReset(); transcript.mockImplementation(emptyTranscript); });

it('keeps the coordinator idle when /clear is refused while it works', async () => {
    m.get.mockImplementation(async (url: string) => ({ data: url === '/api/v1/projects/{id}'
        ? { project: p, threads: [], coordinator_busy: false }
        : url.endsWith('permission-modes') ? { modes: [] } : {}, response: new Response() }));
    m.post.mockResolvedValue({ error: { error: 'cannot start a new session while the coordinator is working; wait for it or stop it first: stop or wait for the current turn first' }, response: new Response(null, { status: 400 }) });
    render(<MemoryRouter initialEntries={['/projects/p']}><ProjectsHostProvider host={host}><Routes><Route path="/projects/:id" element={<ProjectPage />} /></Routes></ProjectsHostProvider></MemoryRouter>);
    fireEvent.click(await screen.findByRole('button', { name: 'new session' }));
    await waitFor(() => expect(m.post).toHaveBeenCalledWith('/api/v1/projects/threads/{id}/messages', expect.objectContaining({ body: { content: '/clear', attachments: [] } })));
    expect(screen.getByTestId('defaults')).toHaveAttribute('data-busy', 'false');
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
});

it('keeps the coordinator idle when /clear starts a new session synchronously', async () => {
    m.get.mockImplementation(async (url: string) => ({ data: url === '/api/v1/projects/{id}'
        ? { project: p, threads: [], coordinator_busy: false }
        : url.endsWith('permission-modes') ? { modes: [] } : {}, response: new Response() }));
    m.post.mockResolvedValue({ data: { id: 'main' }, response: new Response() });
    render(<MemoryRouter initialEntries={['/projects/p']}><ProjectsHostProvider host={host}><Routes><Route path="/projects/:id" element={<ProjectPage />} /></Routes></ProjectsHostProvider></MemoryRouter>);
    fireEvent.click(await screen.findByRole('button', { name: 'new session' }));
    await waitFor(() => expect(m.post).toHaveBeenCalled());
    await waitFor(() => expect(screen.getByTestId('defaults')).toHaveAttribute('data-busy', 'false'));
});

it('lets the user go on past an interrupted coordinator input', async () => {
    m.get.mockImplementation(async (url: string) => ({ data: url === '/api/v1/projects/{id}'
        ? { project: p, threads: [], coordinator_busy: false, coordinator_recovery: 'input-1' }
        : url.endsWith('permission-modes') ? { modes: [] } : {}, response: new Response() }));
    m.post.mockResolvedValue({ data: { id: 'main' }, response: new Response() });
    writeLocal('worktreeNoticeSeen', '1');
    render(<MemoryRouter initialEntries={['/projects/p']}><ProjectsHostProvider host={host}><Routes><Route path="/projects/:id" element={<ProjectPage />} /></Routes></ProjectsHostProvider></MemoryRouter>);
    await screen.findByText('conversation.recoveryMessage');
    expect(screen.getByTestId('defaults')).toHaveAttribute('data-disabled', 'false');
    fireEvent.click(screen.getByRole('button', { name: 'send message' }));
    await waitFor(() => expect(m.post).toHaveBeenCalledWith('/api/v1/projects/threads/{id}/messages', expect.anything()));
    await waitFor(() => expect(screen.queryByText('conversation.recoveryMessage')).not.toBeInTheDocument());
});

it('asks before retrying an interrupted coordinator input', async () => {
    m.get.mockImplementation(async (url: string) => ({ data: url === '/api/v1/projects/{id}'
        ? { project: p, threads: [], coordinator_busy: false, coordinator_recovery: 'input-1' }
        : url.endsWith('permission-modes') ? { modes: [] } : {}, response: new Response() }));
    m.post.mockResolvedValue({ data: { project: p, threads: [], coordinator_busy: false }, response: new Response() });
    render(<MemoryRouter initialEntries={['/projects/p']}><ProjectsHostProvider host={host}><Routes><Route path="/projects/:id" element={<ProjectPage />} /></Routes></ProjectsHostProvider></MemoryRouter>);
    fireEvent.click(await screen.findByRole('button', { name: 'conversation.recoveryRetry' }));
    const dialog = screen.getByRole('dialog');
    expect(within(dialog).getByText('conversation.recoveryRetryConfirm')).toBeInTheDocument();
    expect(m.post).not.toHaveBeenCalled();
    fireEvent.click(within(dialog).getByRole('button', { name: 'conversation.recoveryRetry' }));
    await waitFor(() => expect(m.post).toHaveBeenCalledWith('/api/v1/projects/{id}/coordinator/recover', { params: { path: { id: 'p' } }, body: { input_id: 'input-1', action: 'retry' } }));
    await waitFor(() => expect(screen.queryByText('conversation.recoveryMessage')).not.toBeInTheDocument());
});

it('restarts the coordinator from the interrupted banner, asking first while a turn runs', async () => {
    m.get.mockImplementation(async (url: string) => ({ data: url === '/api/v1/projects/{id}'
        ? { project: p, threads: [], coordinator_busy: true, coordinator_recovery: 'input-1' }
        : url.endsWith('permission-modes') ? { modes: [] } : {}, response: new Response() }));
    m.post.mockResolvedValue({ data: { project: p, threads: [], coordinator_busy: false, coordinator_recovery: 'input-1' }, response: new Response() });
    render(<MemoryRouter initialEntries={['/projects/p']}><ProjectsHostProvider host={host}><Routes><Route path="/projects/:id" element={<ProjectPage />} /></Routes></ProjectsHostProvider></MemoryRouter>);
    const banner = (await screen.findByText('conversation.recoveryMessage')).closest('[role="status"]') as HTMLElement;
    fireEvent.click(within(banner).getByRole('button', { name: 'conversation.restart' }));
    const dialog = screen.getByRole('dialog');
    expect(within(dialog).getByText('conversation.restartConfirm')).toBeInTheDocument();
    expect(m.post).not.toHaveBeenCalled();
    fireEvent.click(within(dialog).getByRole('button', { name: 'conversation.restart' }));
    await waitFor(() => expect(m.post).toHaveBeenCalledWith('/api/v1/projects/{id}/coordinator/restart', { params: { path: { id: 'p' } } }));
});

it('lists a waiting decision the loaded transcript no longer holds', async () => {
    const card = { id: 'old', kind: 'decision', content: '', created_at: '2026-01-01T00:00:00Z', updated_at: '', payload: JSON.stringify({ question: 'Merge the old PR?', options: [{ label: 'Merge' }, { label: 'Wait' }], recommended: 0 }) };
    const main = { id: 'main', project_id: 'p', status: 'idle', turns: 3, input_tokens: 10, output_tokens: 2, cache_read_tokens: 0, cache_write_tokens: 0, context_tokens: 0, context_window: 0 };
    m.get.mockImplementation(async (url: string) => ({ data: url === '/api/v1/projects/{id}'
        ? { project: p, threads: [], coordinator: main, coordinator_busy: false }
        : url === '/api/v1/projects/threads/{id}/decisions' ? { decisions: [card] }
            : url.endsWith('permission-modes') ? { modes: [] } : {}, response: new Response() }));
    render(<MemoryRouter initialEntries={['/projects/p']}><ProjectsHostProvider host={host}><Routes><Route path="/projects/:id" element={<ProjectPage />} /></Routes></ProjectsHostProvider></MemoryRouter>);
    // In the Overview's Needs you tab, which it opens on while something waits.
    const inbox = await screen.findByRole('region', { name: 'needsYou.decisions' });
    expect(within(inbox).getByTestId('decision-card')).toHaveTextContent('Merge the old PR?');
});

it('shows the coordinator status atop its conversation, not in the Overview', async () => {
    const main = { id: 'main', project_id: 'p', status: 'working', turns: 5, input_tokens: 1000, output_tokens: 200, cache_read_tokens: 500, cache_write_tokens: 0, context_tokens: 57500, context_window: 200000, last_turn_ms: 4200 };
    m.get.mockImplementation(async (url: string) => ({ data: url === '/api/v1/projects/{id}'
        ? { project: p, threads: [a], coordinator: main, coordinator_busy: true, coordinator_queued: 3 }
        : url.endsWith('permission-modes') ? { modes: [] } : {}, response: new Response() }));
    render(<MemoryRouter initialEntries={['/projects/p']}><ProjectsHostProvider host={host}><Routes><Route path="/projects/:id" element={<ProjectPage />} /></Routes></ProjectsHostProvider></MemoryRouter>);
    const strip = await screen.findByRole('region', { name: 'rail.coordinatorStatus' });
    expect(within(strip).queryByText(/^thread\.status\./)).not.toBeInTheDocument();
    expect(within(strip).getByText('29%')).toBeInTheDocument();
    fireEvent.click(within(strip).getByRole('button', { name: 'rail.coordinatorStatusShow' }));
    fireEvent.click(within(strip).getByRole('button', { name: /rail.status/ }));
    const card = within(strip).getByRole('region', { name: 'rail.status' });
    expect(within(card).getByText('57.5k / 200k · 29%')).toBeInTheDocument();
    expect(within(card).queryByText('rail.state')).not.toBeInTheDocument();
    expect(within(card).getByText('3')).toBeInTheDocument();
    const onEvent = vi.mocked(useProjectEvents).mock.lastCall![1];
    act(() => onEvent({ type: 'thread', project_id: 'p', data: { ...main, turns: 0, context_tokens: 0, context_window: 0 } }));
    expect(within(strip).queryByText('57.5k / 200k · 29%')).not.toBeInTheDocument();
});

it('uses independent worker values, guards saves across thread switching and never patches project defaults', async () => {
    m.get.mockImplementation(async (url: string, options: { params?: { path: { id: string } } }) => ({ data:
        url === '/api/v1/projects/{id}' ? { project: p, threads: [a, b], coordinator_busy: false }
            : url.endsWith('permission-modes') ? { modes: ['auto', 'plan'] }
                : { thread: options.params?.path.id === 'a' ? a : b }, response: new Response() }));
    let finish!: (value: unknown) => void;
    m.put.mockReturnValue(new Promise((r) => { finish = r; }));
    render(<MemoryRouter initialEntries={['/projects/p?thread=a']}><ProjectsHostProvider host={host}><Switch /><Routes><Route path="/projects/:id" element={<ProjectPage />} /></Routes></ProjectsHostProvider></MemoryRouter>);
    const choose = await screen.findByRole('button', { name: 'threadSettings.defaultModel' });
    expect(screen.queryByRole('button', { name: 'observed-upstream' })).not.toBeInTheDocument();
    fireEvent.click(choose);
    expect(m.put).toHaveBeenCalledWith('/api/v1/projects/threads/{id}/model', { params: { path: { id: 'a' } }, body: { model: 'worker-choice' } });
    expect(screen.getByTestId('thread')).toHaveAttribute('data-saving', 'true');
    fireEvent.click(screen.getByRole('button', { name: 'switch' }));
    await screen.findByRole('button', { name: 'sibling-choice' });
    await act(async () => finish({ data: { ...a, model_override: 'worker-choice' }, response: new Response() }));
    expect(screen.getByRole('button', { name: 'sibling-choice' })).not.toBeDisabled();
    expect(m.patch).not.toHaveBeenCalled();
    expect(screen.getByTestId('defaults')).toHaveTextContent('project-choice');
    fireEvent.mouseDown(screen.getByRole('combobox', { name: 'threadSettings.defaultPermissions' }));
    await waitFor(() => expect(screen.queryByRole('option', { name: 'session.permissionDefault' })).not.toBeInTheDocument());
});


it.each(['main', 'side', 'float'])('offers one placement action for a %s thread', async (where) => {
    m.placement.thread = where;
    m.get.mockImplementation(async (url: string) => ({ data:
        url === '/api/v1/projects/{id}' ? { project: p, threads: [a], coordinator_busy: false }
            : url.endsWith('permission-modes') ? { modes: ['auto'] } : { thread: a }, response: new Response() }));
    render(<MemoryRouter initialEntries={['/projects/p?thread=a']}><ProjectsHostProvider host={host}><Routes><Route path="/projects/:id" element={<ProjectPage />} /></Routes></ProjectsHostProvider></MemoryRouter>);
    await screen.findByTestId('thread');
    const action = screen.getByRole('button', { name: /^window\.(dock|dockMain|float)$/ });
    expect(action).toHaveAccessibleName(where === 'float' ? 'window.dockMain' : 'window.float');
    fireEvent.click(action);
    expect(m.placement.setThread).toHaveBeenCalledWith(where === 'float' ? 'main' : 'float');
});

it('switches the main surface to a thread and returns to the preserved project conversation', async () => {
    m.placement.thread = 'main';
    m.get.mockImplementation(async (url: string) => ({ data:
        url === '/api/v1/projects/{id}' ? { project: p, threads: [a], coordinator_busy: false }
            : url.endsWith('permission-modes') ? { modes: ['auto'] } : { thread: a }, response: new Response() }));
    render(<MemoryRouter initialEntries={['/projects/p']}><ProjectsHostProvider host={host}><Routes><Route path="/projects/:id" element={<ProjectPage />} /></Routes></ProjectsHostProvider></MemoryRouter>);
    await screen.findByTestId('defaults');
    fireEvent.click(screen.getByRole('button', { name: 'open thread' }));
    expect(await screen.findByTestId('thread')).toBeVisible();
    expect(screen.getByTestId('defaults')).not.toBeVisible();
    fireEvent.click(screen.getByRole('button', { name: 'back' }));
    expect(screen.getByTestId('defaults')).toBeVisible();
    expect(screen.queryByTestId('thread')).not.toBeInTheDocument();
    m.placement.thread = 'side';
});


it('lets standalone users recover an imported project and worker profile', async () => {
    const imported = { ...p, coordinator_profile: 'tb-coordinator', thread_profile: 'tb-workers', coordinator_model: 'opus' };
    const worker = { ...a, profile_override: 'tb-worker' };
    m.get.mockImplementation(async (url: string) => ({ data: url === '/api/v1/projects/{id}'
        ? { project: imported, threads: [worker], coordinator_busy: false }
        : url.endsWith('permission-modes') ? { modes: ['auto'] } : { thread: worker }, response: new Response() }));
    m.patch.mockResolvedValue({ data: { ...imported, coordinator_profile: '', coordinator_model: '' }, response: new Response() });
    m.put.mockResolvedValue({ data: { ...worker, profile_override: '' }, response: new Response() });
    render(<MemoryRouter initialEntries={['/projects/p?thread=a']}><ProjectsHostProvider host={host}><Routes><Route path="/projects/:id" element={<ProjectPage />} /></Routes></ProjectsHostProvider></MemoryRouter>);
    await screen.findByText('threadSettings.coordinatorProfileUnavailable');
    expect(screen.getByText('threadSettings.defaultProfileUnavailable')).toBeInTheDocument();
    expect(screen.getByText('threadSettings.threadProfileUnavailable')).toBeInTheDocument();
    const buttons = screen.getAllByRole('button', { name: 'threadSettings.useConnection' });
    fireEvent.click(buttons[2]);
    await waitFor(() => expect(m.put).toHaveBeenCalledWith('/api/v1/projects/threads/{id}/profile', { params: { path: { id: 'a' } }, body: { profile: '', inherit: false } }));
    fireEvent.click(buttons[0]);
    await waitFor(() => expect(m.patch).toHaveBeenCalledWith('/api/v1/projects/{id}', { params: { path: { id: 'p' } }, body: { coordinator_profile: '', coordinator_model: '' } }));
});

it('changes the project workspace default from the composer settings', async () => {
    let project = { ...p, disable_worktree: false };
    m.get.mockImplementation(async (url: string) => ({ data:
        url === '/api/v1/projects/{id}' ? { project, threads: [], coordinator_busy: false }
            : url.endsWith('permission-modes') ? { modes: ['auto'] } : {}, response: new Response() }));
    m.patch.mockImplementation(async (_url: string, options: { body: { primary_directory_mode: { path: string; workspace_mode: string } } }) => {
        project = { ...project, repos: project.repos.map((r) => r.path === options.body.primary_directory_mode.path ? { ...r, workspace_mode: options.body.primary_directory_mode.workspace_mode } : r) };
        return { data: project, response: new Response() };
    });
    render(<MemoryRouter initialEntries={['/projects/p']}><ProjectsHostProvider host={host}><Routes><Route path="/projects/:id" element={<ProjectPage />} /></Routes></ProjectsHostProvider></MemoryRouter>);
    const picker = await screen.findByRole('combobox', { name: 'threadSettings.worktreeMode' });
    expect(picker).toHaveTextContent('threadSettings.workspace.worktree');
    fireEvent.mouseDown(picker);
    fireEvent.click(screen.getByRole('option', { name: 'threadSettings.workspace.shared' }));
    await waitFor(() => expect(m.patch).toHaveBeenCalledWith('/api/v1/projects/{id}', { params: { path: { id: 'p' } }, body: { primary_directory_mode: { path: '/one', workspace_mode: 'shared' } } }));
    await waitFor(() => expect(picker).toHaveTextContent('threadSettings.workspace.shared'));
    fireEvent.mouseDown(picker);
    fireEvent.click(screen.getByRole('option', { name: 'threadSettings.workspace.worktree' }));
    await waitFor(() => expect(m.patch).toHaveBeenCalledWith('/api/v1/projects/{id}', { params: { path: { id: 'p' } }, body: { primary_directory_mode: { path: '/one', workspace_mode: 'worktree' } } }));
    await waitFor(() => expect(picker).toHaveTextContent('threadSettings.workspace.worktree'));
});


it('asks once before the first message, saves the chosen mode before sending, and allows cancellation', async () => {
    m.get.mockImplementation(async (url: string) => ({ data: url === '/api/v1/projects/{id}'
        ? { project: { ...p, disable_worktree: false }, threads: [], coordinator_busy: false }
        : url.endsWith('permission-modes') ? { modes: ['auto'] } : {}, response: new Response() }));
    m.patch.mockResolvedValue({ data: { ...p, disable_worktree: true }, response: new Response() });
    m.post.mockResolvedValue({ data: {}, response: new Response() });
    render(<MemoryRouter initialEntries={['/projects/p']}><ProjectsHostProvider host={host}><Routes><Route path="/projects/:id" element={<ProjectPage />} /></Routes></ProjectsHostProvider></MemoryRouter>);
    fireEvent.click(await screen.findByRole('button', { name: 'send message' }));
    expect(await screen.findByRole('radio', { name: 'worktreeNotice.worktree' })).toBeChecked();
    fireEvent.click(screen.getByRole('button', { name: 'common.cancel' }));
    expect(m.post).not.toHaveBeenCalled();
    fireEvent.click(await screen.findByRole('button', { name: 'send message' }));
    fireEvent.click(await screen.findByRole('radio', { name: 'worktreeNotice.shared' }));
    fireEvent.click(screen.getByRole('button', { name: 'worktreeNotice.continue' }));
    await waitFor(() => expect(m.post).toHaveBeenCalledTimes(1));
    expect(m.patch).toHaveBeenCalledWith('/api/v1/projects/{id}', { params: { path: { id: 'p' } }, body: { primary_directory_mode: { path: '/one', workspace_mode: 'shared' } } });
    expect(m.patch.mock.invocationCallOrder[0]).toBeLessThan(m.post.mock.invocationCallOrder[0]);
    fireEvent.click(await screen.findByRole('button', { name: 'send message' }));
    await waitFor(() => expect(m.post).toHaveBeenCalledTimes(2));
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
});

it('does not send or dismiss the notice permanently when saving the chosen mode fails', async () => {
    m.get.mockImplementation(async (url: string) => ({ data: url === '/api/v1/projects/{id}'
        ? { project: { ...p, disable_worktree: false }, threads: [], coordinator_busy: false }
        : url.endsWith('permission-modes') ? { modes: ['auto'] } : {}, response: new Response() }));
    m.patch.mockResolvedValue({ error: { error: 'save failed' }, response: new Response(null, { status: 500 }) });
    render(<MemoryRouter initialEntries={['/projects/p']}><ProjectsHostProvider host={host}><Routes><Route path="/projects/:id" element={<ProjectPage />} /></Routes></ProjectsHostProvider></MemoryRouter>);
    fireEvent.click(await screen.findByRole('button', { name: 'send message' }));
    fireEvent.click(await screen.findByRole('radio', { name: 'worktreeNotice.shared' }));
    fireEvent.click(screen.getByRole('button', { name: 'worktreeNotice.continue' }));
    await waitFor(() => expect(m.patch).toHaveBeenCalled());
    expect(m.post).not.toHaveBeenCalled();
    expect(localStorage.getItem('tingly-project.worktreeNoticeSeen')).toBeNull();
});

it('hands a worker\'s running background tasks to its panel, and takes a change of the set from the thread\'s frame', async () => {
    const running = { ...a, status: 'working', running_tasks: 2 };
    const tasks = [{ task_id: 'b1', task_type: 'local_bash', description: 'pnpm test' }, { task_id: 'a1', task_type: 'local_agent', description: 'review' }];
    m.get.mockImplementation(async (url: string) => ({ data:
        url === '/api/v1/projects/{id}' ? { project: p, threads: [running], coordinator_busy: false }
            : url.endsWith('permission-modes') ? { modes: ['auto'] } : { thread: running, running: true, background_tasks: tasks }, response: new Response() }));
    render(<MemoryRouter initialEntries={['/projects/p?thread=a']}><ProjectsHostProvider host={host}><Routes><Route path="/projects/:id" element={<ProjectPage />} /></Routes></ProjectsHostProvider></MemoryRouter>);
    await waitFor(() => expect(screen.getByTestId('thread')).toHaveAttribute('data-live-tasks', '2'));

    const threadReads = () => m.get.mock.calls.filter(([url]) => url === '/api/v1/projects/threads/{id}').length;
    const before = threadReads();
    const onEvent = vi.mocked(useProjectEvents).mock.calls.at(-1)![1];
    // The set changing comes as the thread's frame, which carries the tasks: nothing is read.
    act(() => onEvent({ type: 'thread_event', data: { thread_id: 'a', kind: 'task', payload: JSON.stringify({ event: 'background_tasks_changed', tasks: [] }) } } as never));
    act(() => onEvent({ type: 'thread', project_id: 'p', data: { ...running, running_tasks: 1, background_tasks: tasks.slice(0, 1) } } as never));
    expect(screen.getByTestId('thread')).toHaveAttribute('data-live-tasks', '1');
    expect(threadReads()).toBe(before);
});

it('does not show the tasks of a thread the user already left', async () => {
    const tasksOf = { a: [{ task_id: 'a1', task_type: 'local_bash', description: 'a task' }], b: [] as unknown[] };
    let answerA!: () => void;
    m.get.mockImplementation(async (url: string, options: { params?: { path: { id: string } } }) => {
        if (url === '/api/v1/projects/{id}') return { data: { project: p, threads: [a, b], coordinator_busy: false }, response: new Response() };
        if (url.endsWith('permission-modes')) return { data: { modes: ['auto'] }, response: new Response() };
        const tid = options.params?.path.id as 'a' | 'b';
        if (tid === 'a') await new Promise<void>((r) => { answerA = r; });
        return { data: { thread: tid === 'a' ? a : b, running: true, background_tasks: tasksOf[tid] }, response: new Response() };
    });
    render(<MemoryRouter initialEntries={['/projects/p?thread=a']}><ProjectsHostProvider host={host}><Switch /><Routes><Route path="/projects/:id" element={<ProjectPage />} /></Routes></ProjectsHostProvider></MemoryRouter>);
    await waitFor(() => expect(answerA).toBeDefined());
    fireEvent.click(screen.getByRole('button', { name: 'switch' }));
    await waitFor(() => expect(m.get.mock.calls.filter(([u, o]) => u === '/api/v1/projects/threads/{id}' && o.params.path.id === 'b').length).toBeGreaterThan(0));
    await act(async () => answerA());
    await waitFor(() => expect(screen.getByTestId('thread')).toHaveAttribute('data-live-tasks', '0'));
});


it('sends scratch and ordinary-directory projects without a worktree notice', async () => {
    for (const repos of [[], [{ path: '/docs', base_branch: '', kind: 'directory', workspace_mode: 'shared' }]]) {
        m.get.mockImplementation(async (url: string) => ({ data: url === '/api/v1/projects/{id}'
            ? { project: { ...p, repos, primary_repo_path: repos[0]?.path ?? '' }, threads: [], coordinator_busy: false }
            : url.endsWith('permission-modes') ? { modes: [] } : {}, response: new Response() }));
        m.post.mockResolvedValue({ data: {}, response: new Response() });
        render(<MemoryRouter initialEntries={['/projects/p']}><ProjectsHostProvider host={host}><Routes><Route path="/projects/:id" element={<ProjectPage />} /></Routes></ProjectsHostProvider></MemoryRouter>);
        await screen.findByTestId('defaults');
        expect(screen.queryByRole('combobox', { name: 'threadSettings.worktreeMode' })).not.toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', { name: 'send message' }));
        await waitFor(() => expect(m.post).toHaveBeenCalled());
        expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
        expect(m.patch).not.toHaveBeenCalled();
        cleanup(); vi.clearAllMocks();
    }
});

it('shows the coordinator auto-answer off by default and persists a choice', async () => {
    m.get.mockImplementation(async (url: string) => ({ data: url === '/api/v1/projects/{id}'
        ? { project: p, threads: [], coordinator_busy: false }
        : url.endsWith('permission-modes') ? { modes: [] } : {}, response: new Response() }));
    m.patch.mockResolvedValue({ data: { ...p, coordinator_auto_answer: 'now' }, response: new Response() });
    render(<MemoryRouter initialEntries={['/projects/p']}><ProjectsHostProvider host={host}><Routes><Route path="/projects/:id" element={<ProjectPage />} /></Routes></ProjectsHostProvider></MemoryRouter>);
    const picker = await screen.findByRole('combobox', { name: 'autoAnswer.title' });
    expect(picker).toHaveTextContent('autoAnswer.offLabel');
    fireEvent.mouseDown(picker);
    fireEvent.click(within(await screen.findByRole('listbox')).getByText('autoAnswer.now'));
    await waitFor(() => expect(m.patch).toHaveBeenCalledWith('/api/v1/projects/{id}', { params: { path: { id: 'p' } }, body: { coordinator_auto_answer: 'now' } }));
});

it('answers a waiting decision from the Needs you tab with the same choose endpoint', async () => {
    const decision = {
        id: 'dec1', kind: 'decision', content: 'Merge?', created_at: '', updated_at: '',
        payload: JSON.stringify({ question: 'Merge the PR?', options: [{ label: 'Merge main and push' }, { label: "I'll handle it" }], recommended: 0 }),
    };
    transcript.mockReturnValue({ events: [decision], apply: vi.fn(), edit: vi.fn(), catchUp: vi.fn(async () => undefined), subagents: {} });
    const main = { id: 'main', project_id: 'p', status: 'idle', turns: 1, input_tokens: 1, output_tokens: 1, cache_read_tokens: 0, cache_write_tokens: 0, context_tokens: 0, context_window: 0 };
    m.get.mockImplementation(async (url: string) => ({ data: url === '/api/v1/projects/{id}'
        ? { project: p, threads: [], coordinator: main, coordinator_busy: false }
        : url.endsWith('permission-modes') ? { modes: [] } : {}, response: new Response() }));
    m.post.mockResolvedValue({ data: decision, response: new Response() });
    render(<MemoryRouter initialEntries={['/projects/p']}><ProjectsHostProvider host={host}><Routes><Route path="/projects/:id" element={<ProjectPage />} /></Routes></ProjectsHostProvider></MemoryRouter>);
    const inbox = await screen.findByRole('region', { name: 'needsYou.decisions' });
    fireEvent.click(within(inbox).getAllByRole('button', { name: 'conversation.choose' })[0]);
    await waitFor(() => expect(m.post).toHaveBeenCalledWith('/api/v1/projects/threads/{id}/events/{eid}/choose', { params: { path: { id: 'main', eid: 'dec1' } }, body: { index: 0 } }));
});

it('puts the host\'s quota ring in a worker\'s composer, for the route the worker launches with', async () => {
    const worker = { ...a, profile_override: 'worker-profile', model_override: 'worker-model' };
    const quotaRing = vi.fn(({ session }: { session: { profile?: string; model?: string } }) => <span data-testid="ring">{session.profile}/{session.model}</span>);
    m.get.mockImplementation(async (url: string) => ({ data:
        url === '/api/v1/projects/{id}' ? { project: { ...p, coordinator_profile: 'coordinator-profile' }, threads: [worker], coordinator_busy: false }
            : url.endsWith('permission-modes') ? { modes: ['auto'] } : { thread: worker, running: false }, response: new Response() }));
    render(<MemoryRouter initialEntries={['/projects/p?thread=a']}><ProjectsHostProvider host={{ ...host, session: { quotaRing } }}><Routes><Route path="/projects/:id" element={<ProjectPage />} /></Routes></ProjectsHostProvider></MemoryRouter>);
    expect(await within(await screen.findByTestId('thread')).findByTestId('ring')).toHaveTextContent('worker-profile/worker-model');
    act(() => vi.mocked(useProjectEvents).mock.lastCall![1]({ type: 'thread_models_reset', project_id: 'p', data: null }));
    expect(screen.getByTestId('ring')).toHaveTextContent('/project-choice');
});

it('leaves a worker\'s composer without a ring when the host has none', async () => {
    m.get.mockImplementation(async (url: string) => ({ data:
        url === '/api/v1/projects/{id}' ? { project: p, threads: [a], coordinator_busy: false }
            : url.endsWith('permission-modes') ? { modes: ['auto'] } : { thread: a, running: false }, response: new Response() }));
    render(<MemoryRouter initialEntries={['/projects/p?thread=a']}><ProjectsHostProvider host={host}><Routes><Route path="/projects/:id" element={<ProjectPage />} /></Routes></ProjectsHostProvider></MemoryRouter>);
    await screen.findByTestId('thread');
    expect(screen.queryByTestId('ring')).not.toBeInTheDocument();
});

it('hands each conversation the next prompt the stream suggests, and takes it back', async () => {
    m.get.mockImplementation(async (url: string) => ({ data: url === '/api/v1/projects/{id}'
        ? { project: p, threads: [a], coordinator_busy: false }
        : url.endsWith('permission-modes') ? { modes: [] } : { thread: a }, response: new Response() }));
    render(<MemoryRouter initialEntries={['/projects/p?thread=a']}><ProjectsHostProvider host={host}><Routes><Route path="/projects/:id" element={<ProjectPage />} /></Routes></ProjectsHostProvider></MemoryRouter>);
    await screen.findByTestId('defaults');
    await screen.findByTestId('thread');
    await waitFor(() => expect(vi.mocked(useProjectEvents).mock.lastCall?.[0]).toBe('p'));
    const fire = (data: unknown) => act(() => vi.mocked(useProjectEvents).mock.lastCall![1]({ type: 'next_prompt', project_id: 'p', data }));
    fire({ thread_id: 'main', text: 'start it' });
    fire({ thread_id: 'a', text: 'run the tests' });
    expect(screen.getByTestId('defaults')).toHaveAttribute('data-next-prompt', 'start it');
    expect(screen.getByTestId('thread')).toHaveAttribute('data-next-prompt', 'run the tests');
    fire({ thread_id: 'main', text: '' });
    expect(screen.getByTestId('defaults')).toHaveAttribute('data-next-prompt', '');
    expect(screen.getByTestId('thread')).toHaveAttribute('data-next-prompt', 'run the tests');
});

it('opens the project settings when a project card gear lands with ?settings=basic', async () => {
    m.get.mockImplementation(async (url: string) => ({ data: url === '/api/v1/projects/{id}'
        ? { project: p, threads: [], coordinator_busy: false }
        : url.endsWith('permission-modes') ? { modes: [] } : {}, response: new Response() }));
    render(<MemoryRouter initialEntries={['/projects/p?settings=basic']}><ProjectsHostProvider host={host}><Routes><Route path="/projects/:id" element={<ProjectPage />} /></Routes></ProjectsHostProvider></MemoryRouter>);
    expect(await screen.findByRole('dialog')).toBeInTheDocument();
});

it('streams the open thread into its panel without rendering the page around it', async () => {
    // A transcript that holds what it is given, like the real one.
    const applied: Record<string, ReturnType<typeof vi.fn>> = {};
    const caughtUp: Record<string, ReturnType<typeof vi.fn>> = {};
    transcript.mockImplementation((tid: string) => {
        const [events, setEvents] = useState<unknown[]>([]);
        applied[tid] ??= vi.fn((e: unknown) => setEvents((list) => [...list, e]));
        caughtUp[tid] ??= vi.fn(async () => undefined);
        return { events, apply: applied[tid], edit: vi.fn(), catchUp: caughtUp[tid], subagents: {} };
    });
    m.get.mockImplementation(async (url: string) => ({ data:
        url === '/api/v1/projects/{id}' ? { project: p, threads: [a], coordinator_busy: false }
            : url.endsWith('permission-modes') ? { modes: ['auto'] } : { thread: a, background_tasks: [] }, response: new Response() }));
    render(<MemoryRouter initialEntries={['/projects/p?thread=a']}><ProjectsHostProvider host={host}><Routes><Route path="/projects/:id" element={<ProjectPage />} /></Routes></ProjectsHostProvider></MemoryRouter>);
    await screen.findByTestId('defaults');
    await screen.findByTestId('thread');
    await waitFor(() => expect(m.get.mock.calls.some(([u]) => u === '/api/v1/projects/threads/{id}')).toBe(true));
    await act(async () => undefined);

    const page = renders.conversation;
    const panel = renders.thread;
    const onEvent = vi.mocked(useProjectEvents).mock.calls.at(-1)![1];
    for (let i = 0; i < 3; i++) act(() => onEvent({ type: 'thread_event', data: { id: `e${i}`, thread_id: 'a', kind: 'assistant', payload: 'hi' } } as never));
    expect(applied.a).toHaveBeenCalledTimes(3);
    expect(applied.main).not.toHaveBeenCalled();
    // The panel drew each event; the page (the conversation beside it) none.
    expect(renders.thread).toBe(panel + 3);
    expect(renders.conversation).toBe(page);

    // A reconnect reads what the open thread missed.
    const onOpen = vi.mocked(useProjectEvents).mock.calls.at(-1)![2]!;
    act(() => onOpen());
    expect(caughtUp.a).toHaveBeenCalled();
});

it('shows two projects one above the other, each with its own data and event stream', async () => {
    const q = { ...p, id: 'q', name: 'Second', main_thread_id: 'main-q' };
    m.get.mockImplementation(async (url: string, opts?: { params?: { path?: { id?: string } } }) => ({ data: url === '/api/v1/projects/{id}'
        ? { project: opts?.params?.path?.id === 'q' ? q : p, threads: [], coordinator_busy: false }
        : url.endsWith('permission-modes') ? { modes: [] } : {}, response: new Response() }));
    render(<MemoryRouter initialEntries={['/projects/p?split=q']}><ProjectsHostProvider host={host}><Routes><Route path="/projects/:id" element={<ProjectPage />} /></Routes></ProjectsHostProvider></MemoryRouter>);
    await waitFor(() => expect(screen.getAllByTestId('defaults')).toHaveLength(2));
    expect(m.get).toHaveBeenCalledWith('/api/v1/projects/{id}', { params: { path: { id: 'p' } } });
    expect(m.get).toHaveBeenCalledWith('/api/v1/projects/{id}', { params: { path: { id: 'q' } } });
    const streams = new Set(vi.mocked(useProjectEvents).mock.calls.map((c) => c[0]));
    expect(streams).toEqual(new Set(['p', 'q']));
    // The bottom project's coordinator starts a turn: only its pane is busy.
    const onQ = vi.mocked(useProjectEvents).mock.calls.filter((c) => c[0] === 'q').at(-1)![1];
    act(() => onQ({ type: 'coordinator', project_id: 'q', data: { busy: true } }));
    const [top, bottom] = screen.getAllByTestId('defaults');
    expect(bottom).toHaveAttribute('data-busy', 'true');
    expect(top).toHaveAttribute('data-busy', 'false');
});

function Where() { const l = useLocation(); return <output data-testid="where">{l.pathname + l.search}</output>; }

it('closes a split pane that names a folder instead of leaving the page for it', async () => {
    const folder = { ...p, id: 'f', type: 'folder', path: '/work', name: 'Folder' };
    m.get.mockImplementation(async (url: string, opts?: { params?: { path?: { id?: string } } }) => ({ data: url === '/api/v1/projects/{id}'
        ? { project: opts?.params?.path?.id === 'f' ? folder : p, threads: [], coordinator_busy: false }
        : url.endsWith('permission-modes') ? { modes: [] } : {}, response: new Response() }));
    render(<MemoryRouter initialEntries={['/projects/p?split=f']}><ProjectsHostProvider host={host}><Routes><Route path="/projects/:id" element={<><ProjectPage /><Where /></>} /></Routes></ProjectsHostProvider></MemoryRouter>);
    await waitFor(() => expect(screen.getByTestId('where')).toHaveTextContent(/^\/projects\/p$/));
    expect(screen.getAllByTestId('defaults')).toHaveLength(1);
    // The remembered grid does not bring the folder back (it would only close again, round and round).
    await act(() => new Promise((r) => setTimeout(r, 300)));
    expect(screen.getByTestId('where').textContent).toBe('/projects/p');
});

it('lets a split pane that cannot load close itself', async () => {
    m.get.mockImplementation(async (url: string, opts?: { params?: { path?: { id?: string } } }) => (url === '/api/v1/projects/{id}' && opts?.params?.path?.id === 'gone'
        ? { error: { error: 'project not found' }, response: new Response(null, { status: 404 }) }
        : { data: url === '/api/v1/projects/{id}' ? { project: p, threads: [], coordinator_busy: false } : url.endsWith('permission-modes') ? { modes: [] } : {}, response: new Response() }));
    render(<MemoryRouter initialEntries={['/projects/p?split=gone']}><ProjectsHostProvider host={host}><Routes><Route path="/projects/:id" element={<><ProjectPage /><Where /></>} /></Routes></ProjectsHostProvider></MemoryRouter>);
    const alert = await screen.findByRole('alert');
    fireEvent.click(within(alert).getByRole('button', { name: 'split.close' }));
    expect(screen.getByTestId('where').textContent).toBe('/projects/p');
});

it('opens a remote host\'s project and thread by their ids, through the one API (D14)', async () => {
    // The gateway answers with every id prefixed; the page needs nothing else.
    const rp = { ...p, id: 'dev~p', main_thread_id: 'dev~main' };
    const ra = { ...a, id: 'dev~a', project_id: 'dev~p' };
    m.get.mockImplementation(async (url: string) => ({ data: url === '/api/v1/projects/{id}'
        ? { project: rp, threads: [ra], coordinator_busy: false }
        : url === '/api/v1/projects/threads/{id}' ? { thread: ra, running: false, tasks: [] }
            : url.endsWith('permission-modes') ? { modes: ['plan'] } : {}, response: new Response() }));
    m.post.mockResolvedValue({ data: {}, response: new Response() });
    render(<MemoryRouter initialEntries={['/projects/dev~p?thread=dev~a']}><ProjectsHostProvider host={host}><Routes><Route path="/projects/:id" element={<ProjectPage />} /></Routes></ProjectsHostProvider></MemoryRouter>);
    await screen.findByTestId('thread');
    const calls = m.get.mock.calls;
    expect(calls.some(([url, o]) => url === '/api/v1/projects/{id}' && o?.params?.path?.id === 'dev~p')).toBe(true);
    expect(calls.some(([url, o]) => url === '/api/v1/projects/threads/{id}' && o?.params?.path?.id === 'dev~a')).toBe(true);
    // The one call that names no entity says which machine (?host=).
    const modes = calls.find(([url]) => url === '/api/v1/projects/threads/permission-modes');
    expect(modes?.[1]?.fetch).toBeTypeOf('function');

    const visibility = vi.spyOn(document, 'visibilityState', 'get');
    try {
        m.get.mockClear();
        visibility.mockReturnValue('hidden');
        fireEvent(document, new Event('visibilitychange'));
        expect(m.get).not.toHaveBeenCalled();
        visibility.mockReturnValue('visible');
        await act(async () => { fireEvent(document, new Event('visibilitychange')); });
        expect(m.get).toHaveBeenCalledWith('/api/v1/projects/{id}', { params: { path: { id: 'dev~p' } } });
    } finally {
        visibility.mockRestore();
    }
});

it('keeps the coordinator\'s state from the stream: a turn ending or a card asked reads nothing again', async () => {
    const decisionsUrl = '/api/v1/projects/threads/{id}/decisions';
    m.get.mockImplementation(async (url: string) => ({ data: url === '/api/v1/projects/{id}'
        ? { project: p, threads: [], coordinator_busy: true }
        : url === decisionsUrl ? { decisions: [] }
        : url.endsWith('permission-modes') ? { modes: [] } : {}, response: new Response() }));
    render(<MemoryRouter initialEntries={['/projects/p']}><ProjectsHostProvider host={host}><Routes><Route path="/projects/:id" element={<ProjectPage />} /></Routes></ProjectsHostProvider></MemoryRouter>);
    await waitFor(() => expect(m.get).toHaveBeenCalledWith(decisionsUrl, expect.anything()));
    const reads = (url: string) => m.get.mock.calls.filter((c) => c[0] === url).length;
    const onEvent = () => vi.mocked(useProjectEvents).mock.lastCall![1];

    act(() => onEvent()({ type: 'thread_event', project_id: 'p', data: { id: 'd1', thread_id: 'main', kind: 'decision', created_at: '2026-12-01T00:00:00Z', payload: JSON.stringify({ question: 'Ship it?', options: [] }) } }));
    // The turn ended: the frame carries the queue and the interrupted input, so nothing is read.
    act(() => onEvent()({ type: 'coordinator', project_id: 'p', data: { busy: false, queued: [], recovery: 'input-1' } }));
    expect(await screen.findByText('conversation.recoveryMessage')).toBeInTheDocument();
    expect(reads('/api/v1/projects/{id}')).toBe(1);
    expect(reads(decisionsUrl)).toBe(1);
    // An older server's frame lacks them: the project is read again, the cards still are not.
    act(() => onEvent()({ type: 'coordinator', project_id: 'p', data: { busy: false } }));
    await waitFor(() => expect(reads('/api/v1/projects/{id}')).toBe(2));
    expect(reads(decisionsUrl)).toBe(1);
});

it('shows a project visited before at once, while it is read again', async () => {
    m.get.mockImplementation(async (url: string) => ({ data: url === '/api/v1/projects/{id}'
        ? { project: p, threads: [], coordinator_busy: false }
        : url.endsWith('permission-modes') ? { modes: [] } : {}, response: new Response() }));
    const page = () => render(<MemoryRouter initialEntries={['/projects/p']}><ProjectsHostProvider host={host}><Routes><Route path="/projects/:id" element={<ProjectPage />} /></Routes></ProjectsHostProvider></MemoryRouter>);
    const first = page();
    // The composer opens once the project is in hand.
    await waitFor(() => expect(screen.getByTestId('defaults')).toHaveAttribute('data-disabled', 'false'));
    first.unmount();

    // The second visit's read never answers: the page still shows what the first one read.
    m.get.mockImplementation((url: string) => url === '/api/v1/projects/{id}'
        ? new Promise(() => undefined)
        : Promise.resolve({ data: url.endsWith('permission-modes') ? { modes: [] } : {}, response: new Response() }));
    page();
    await waitFor(() => expect(m.get.mock.calls.filter((c) => c[0] === '/api/v1/projects/{id}')).toHaveLength(2));
    expect(screen.getByTestId('defaults')).toHaveAttribute('data-disabled', 'false');
});
