import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { MemoryRouter } from 'react-router-dom';
import { ProjectSettingsDialog } from './ProjectSettingsDialog';
import { ProjectsHostProvider } from '../../../host/ProjectsHost';

const m = vi.hoisted(() => ({ get: vi.fn(), patch: vi.fn(), post: vi.fn(), del: vi.fn(), put: vi.fn() }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string, o?: { max?: number }) => (o?.max != null ? `${key}:${o.max}` : key), i18n: { language: 'en' } }) }));
vi.mock('../../../client', async (actual) => ({ ...await actual<typeof import('../../../client')>(), api: { GET: m.get, PATCH: m.patch, POST: m.post, DELETE: m.del, PUT: m.put } }));
vi.mock('../../../hooks/useModels', () => ({ useModels: () => ({ models: [] }) }));
// The page's all-projects stream, as the schedule tab joins it.
const stream = vi.hoisted(() => ({ emit: undefined as undefined | ((ev: { type: string; project_id: string; data: unknown }) => void), reopen: undefined as undefined | (() => void) }));
vi.mock('../../../hooks/projectListStore', async (actual) => ({
    ...await actual<typeof import('../../../hooks/projectListStore')>(),
    subscribeProjectList: (_onChange: () => void, onEvent: typeof stream.emit, onReopen: () => void) => {
        stream.emit = onEvent;
        stream.reopen = onReopen;
        return () => undefined;
    },
}));
const host = { paths: { list: '/projects', project: (id: string) => `/projects/${id}`, folder: () => '/folders' } };
const project = { id: 'p', type: 'project', name: 'P', goal: '', instructions: '', repos: [], coordinator_model: '', thread_model: '', max_running_threads: 4 };
afterEach(() => { cleanup(); vi.clearAllMocks(); });

function open(p: Record<string, unknown> = project) {
    m.get.mockResolvedValue({ data: { max_running_threads_limit: 100 }, response: new Response() });
    m.patch.mockResolvedValue({ data: { ...p }, response: new Response() });
    // The fork dialog (nested under General) navigates, so the tree needs a router.
    render(<ProjectsHostProvider host={host}><MemoryRouter><ProjectSettingsDialog project={p as never} open tab="basic" onTab={vi.fn()} onClose={vi.fn()} onChanged={vi.fn()} memoryKey={0} /></MemoryRouter></ProjectsHostProvider>);
    return screen.getByRole('textbox', { name: 'projectSettings.maxRunning' }) as HTMLInputElement;
}
const repos = [{ path: '/git', base_branch: 'main', kind: 'git', workspace_mode: 'worktree' }];
function openTab(tab: 'github' | 'runtime', p: Record<string, unknown> = project) {
    m.get.mockResolvedValue({ data: { max_running_threads_limit: 100, sandboxes: [] }, response: new Response() });
    m.patch.mockResolvedValue({ data: { ...p }, response: new Response() });
    render(<ProjectsHostProvider host={host}><MemoryRouter><ProjectSettingsDialog project={p as never} open tab={tab} onTab={vi.fn()} onClose={vi.fn()} onChanged={vi.fn()} memoryKey={0} /></MemoryRouter></ProjectsHostProvider>);
}
const withRepos = { ...project, repos };
function openDirectories(p: Record<string, unknown> = project) {
    m.get.mockResolvedValue({ data: { max_running_threads_limit: 100 }, response: new Response() });
    m.patch.mockResolvedValue({ data: { ...p }, response: new Response() });
    render(<ProjectsHostProvider host={host}><MemoryRouter><ProjectSettingsDialog project={p as never} open tab="directories" onTab={vi.fn()} onClose={vi.fn()} onChanged={vi.fn()} memoryKey={0} /></MemoryRouter></ProjectsHostProvider>);
}
const save = () => screen.getByRole('button', { name: 'common.save' });

it('shows the stored limit as a plain number, 4 for a new project', () => {
    const field = open();
    expect(field.value).toBe('4');
    // The explanation lives behind an info icon, not in a paragraph.
    expect(screen.getByRole('button', { name: 'projectSettings.maxRunningHelp' })).toBeTruthy();
    expect(screen.queryByText('projectSettings.maxRunningHelp')).not.toBeInTheDocument();
    expect(save()).toBeDisabled();
});

it('saves a chosen limit', async () => {
    const field = open();
    fireEvent.change(field, { target: { value: '2' } });
    fireEvent.click(save());
    await waitFor(() => expect(m.patch).toHaveBeenCalledWith('/api/v1/projects/{id}', { params: { path: { id: 'p' } }, body: expect.objectContaining({ max_running_threads: 2 }) }));
});

it('refuses anything but a whole number from 1 to the server limit; there is no unlimited', async () => {
    const field = open({ ...project, max_running_threads: 3 });
    expect(field.value).toBe('3');
    await waitFor(() => expect(m.get).toHaveBeenCalled());
    for (const bad of ['0', '-1', '1.5', 'many', '', '101']) {
        fireEvent.change(field, { target: { value: bad } });
        expect(save(), bad).toBeDisabled();
        expect(screen.getByText('projectSettings.maxRunningInvalid:100'), bad).toBeTruthy();
    }
    fireEvent.change(field, { target: { value: '100' } });
    expect(save()).not.toBeDisabled();
});

const usageOf = (by_model: unknown[], by_thread: unknown[]) =>
    m.get.mockImplementation((path: string) => Promise.resolve(
        path.endsWith('/usage')
            ? { data: { by_model, by_thread }, response: new Response() }
            : { data: { max_running_threads_limit: 100 }, response: new Response() },
    ));

const usageThread = { thread_id: 't1', title: 'Fix login', model: 'cc[1m]', turns: 5, input_tokens: 34_500_000, output_tokens: 98_500 };

function openUsage() {
    render(<ProjectsHostProvider host={host}><MemoryRouter><ProjectSettingsDialog project={project as never} open tab="usage" onTab={vi.fn()} onClose={vi.fn()} onChanged={vi.fn()} memoryKey={0} /></MemoryRouter></ProjectsHostProvider>);
}

it('renders usage as a stat strip over ranked tables with shares', async () => {
    usageOf(
        [{ model: 'cc[1m]', threads: 18, input_tokens: 305_000_000, output_tokens: 1_200_000 }],
        [usageThread, { thread_id: 't2', title: 'Split the i18n files', model: 'cc[1m]', turns: 6, input_tokens: 5_900_000, output_tokens: 50_200 }],
    );
    openUsage();
    expect(await screen.findByText('projectSettings.usage.totalTokens')).toBeTruthy();
    // The strip: compact totals with the exact figure on hover.
    expect(screen.getByTitle('40548700')).toBeTruthy();
    // The thread rows rank by tokens spent, each with its share by the meter.
    const titles = screen.getAllByText(/Fix login|Split the i18n files/).map((el) => el.textContent);
    expect(titles.indexOf('Fix login')).toBeLessThan(titles.indexOf('Split the i18n files'));
    expect(screen.getByText('85.3%')).toBeTruthy();
    expect(screen.getByText('14.7%')).toBeTruthy();
    expect(screen.getByText('305M')).toBeTruthy();
});

it('says so when the usage cannot be read, rather than spinning forever', async () => {
    m.get.mockImplementation((path: string) => Promise.resolve(
        path.endsWith('/usage')
            ? { data: undefined, error: { error: 'boom' }, response: new Response('{}', { status: 500 }) }
            : { data: { max_running_threads_limit: 100 }, response: new Response() },
    ));
    openUsage();
    expect(await screen.findByText('projectSettings.usage.loadFailed')).toBeTruthy();
    expect(screen.queryByRole('progressbar')).not.toBeInTheDocument();
});

it('opens a memory file from the keyboard, not only by click', async () => {
    m.get.mockImplementation((path: string) => Promise.resolve(
        path.endsWith('/memory')
            ? { data: { dir: '/m', files: [{ name: 'notes.md', size: 10, updated_at: new Date().toISOString() }] }, response: new Response() }
            : path.endsWith('/memory/{name}')
                ? { data: { name: 'notes.md', content: 'hello' }, response: new Response() }
                : { data: { max_running_threads_limit: 100 }, response: new Response() },
    ));
    render(<ProjectsHostProvider host={host}><MemoryRouter><ProjectSettingsDialog project={project as never} open tab="memory" onTab={vi.fn()} onClose={vi.fn()} onChanged={vi.fn()} memoryKey={0} /></MemoryRouter></ProjectsHostProvider>);
    const row = await screen.findByRole('button', { name: /notes\.md/ });
    fireEvent.keyDown(row, { key: 'Enter' });
    await waitFor(() => expect(m.get).toHaveBeenCalledWith('/api/v1/projects/{id}/memory/{name}', expect.anything()));
});

const memoryDialog = (files: unknown[]) => {
    m.get.mockImplementation((path: string) => Promise.resolve(
        path.endsWith('/memory')
            ? { data: { dir: '/m', files }, response: new Response() }
            : { data: { max_running_threads_limit: 100 }, response: new Response() },
    ));
    m.del.mockResolvedValue({ data: {}, response: new Response() });
    render(<ProjectsHostProvider host={host}><MemoryRouter><ProjectSettingsDialog project={project as never} open tab="memory" onTab={vi.fn()} onClose={vi.fn()} onChanged={vi.fn()} memoryKey={0} /></MemoryRouter></ProjectsHostProvider>);
};

it('asks before deleting a memory file, and does nothing on cancel', async () => {
    memoryDialog([{ name: 'notes.md', size: 10, updated_at: new Date().toISOString() }]);
    fireEvent.click(await screen.findByRole('button', { name: 'common.delete' }));
    expect(m.del).not.toHaveBeenCalled();
    expect(screen.getByText('projectSettings.memoryDeleteTitle')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'common.cancel' }));
    expect(m.del).not.toHaveBeenCalled();
    await waitFor(() => expect(screen.queryByText('projectSettings.memoryDeleteTitle')).not.toBeInTheDocument());
    fireEvent.click(screen.getByRole('button', { name: 'common.delete' }));
    const dialog = await screen.findByRole('dialog', { name: 'projectSettings.memoryDeleteTitle' });
    fireEvent.click(within(dialog).getByRole('button', { name: 'common.delete' }));
    await waitFor(() => expect(m.del).toHaveBeenCalledWith('/api/v1/projects/{id}/memory/{name}', { params: { path: { id: 'p', name: 'notes.md' } } }));
});

it('says there are no memory files once the list has loaded empty', async () => {
    memoryDialog([]);
    expect(await screen.findByText('projectSettings.memoryEmptyTitle')).toBeTruthy();
});

it('shows an error, not "no places", when the skill sources cannot be read', async () => {
    m.get.mockImplementation((path: string) => Promise.resolve(
        path.endsWith('/skill-sources')
            ? { data: undefined, error: { error: 'boom' }, response: new Response('{}', { status: 500 }) }
            : { data: { max_running_threads_limit: 100 }, response: new Response() },
    ));
    render(<ProjectsHostProvider host={host}><MemoryRouter><ProjectSettingsDialog project={project as never} open tab="skills" onTab={vi.fn()} onClose={vi.fn()} onChanged={vi.fn()} memoryKey={0} /></MemoryRouter></ProjectsHostProvider>);
    expect(await screen.findByText('projectSettings.skills.loadFailed')).toBeTruthy();
    expect(screen.queryByText('projectSettings.skills.none')).not.toBeInTheDocument();
});

it('reads a project without usage as empty, not as empty tables', async () => {
    usageOf([], []);
    openUsage();
    expect(await screen.findByText('projectSettings.usage.emptyTitle')).toBeTruthy();
    expect(screen.queryByText('projectSettings.usage.totalTokens')).not.toBeInTheDocument();
});

it('saves a newly selected primary without changing other modes', async () => {
    const p = { ...project, primary_repo_path: '/git', repos: [
        { path: '/git', base_branch: 'main', kind: 'git', workspace_mode: 'worktree' },
        { path: '/docs', base_branch: '', kind: 'directory', workspace_mode: 'shared' },
    ] };
    m.get.mockResolvedValue({ data: {}, response: new Response() });
    m.patch.mockResolvedValue({ data: p, response: new Response() });
    render(<ProjectsHostProvider host={host}><MemoryRouter><ProjectSettingsDialog project={p as never} open tab="directories" onTab={vi.fn()} onClose={vi.fn()} onChanged={vi.fn()} memoryKey={0} /></MemoryRouter></ProjectsHostProvider>);
    expect(within(screen.getByRole('group', { name: 'repo.mode /docs' })).getByRole('button', { name: 'git worktree' })).toBeDisabled();
    fireEvent.click(screen.getByRole('button', { name: 'repo.makePrimary' }));
    fireEvent.click(screen.getByRole('button', { name: 'common.save' }));
    await waitFor(() => expect(m.patch).toHaveBeenCalledWith('/api/v1/projects/{id}', expect.objectContaining({ params: { path: { id: 'p' } }, body: expect.objectContaining({ directories: [{ path: '/git', workspace_mode: 'worktree' }, { path: '/docs', workspace_mode: 'shared' }], primary_repo_path: '/docs' }) })));
});

it('leaves the directories out of a save that did not change them', async () => {
    const p = { ...project, primary_repo_path: '/git', repos: [{ path: '/git', base_branch: 'main', kind: 'git', workspace_mode: 'worktree' }] };
    m.get.mockResolvedValue({ data: {}, response: new Response() });
    m.patch.mockResolvedValue({ data: p, response: new Response() });
    render(<ProjectsHostProvider host={host}><MemoryRouter><ProjectSettingsDialog project={p as never} open tab="basic" onTab={vi.fn()} onClose={vi.fn()} onChanged={vi.fn()} memoryKey={0} /></MemoryRouter></ProjectsHostProvider>);
    fireEvent.change(screen.getByDisplayValue(p.name), { target: { value: 'Renamed' } });
    fireEvent.click(screen.getByRole('button', { name: 'common.save' }));
    await waitFor(() => expect(m.patch).toHaveBeenCalled());
    const sent = m.patch.mock.calls[0][1].body;
    expect(sent.name).toBe('Renamed');
    expect(sent).not.toHaveProperty('directories');
    expect(sent).not.toHaveProperty('primary_repo_path');
});

it('has Project files off by default and saves turning it on as config.project_files only', async () => {
    openDirectories();
    const files = screen.getByRole('switch', { name: 'projectSettings.projectFiles' }) as HTMLInputElement;
    expect(files.checked).toBe(false);
    fireEvent.click(files);
    fireEvent.click(save());
    await waitFor(() => expect(m.patch).toHaveBeenCalled());
    const sent = m.patch.mock.calls[0][1].body;
    expect(sent.config).toEqual({ project_files: true });
    expect(sent).not.toHaveProperty('directories');
});

it('leaves config out of a Basic save, and Basic has no Project files switch', async () => {
    const field = open({ ...project, config: { project_files: true } });
    expect(screen.queryByRole('switch', { name: 'projectSettings.projectFiles' })).not.toBeInTheDocument();
    fireEvent.change(field, { target: { value: '2' } });
    fireEvent.click(save());
    await waitFor(() => expect(m.patch).toHaveBeenCalled());
    expect(m.patch.mock.calls[0][1].body).not.toHaveProperty('config');
});

const sw = (g: string) => screen.getByRole('switch', { name: `projectSettings.githubGroups.${g}` });
const body = (b: Record<string, unknown>) => ({ params: { path: { id: 'p' } }, body: expect.objectContaining(b) });

it('shows the five GitHub switches off for a project with no github_auto, and saves a toggle as github_auto', async () => {
    openTab('github', withRepos);
    for (const g of ['publish', 'rewrite', 'others', 'close', 'merge']) expect(sw(g)).not.toBeChecked();
    expect(save()).toBeDisabled();
    fireEvent.click(sw('merge'));
    fireEvent.click(sw('publish'));
    expect(save()).not.toBeDisabled();
    fireEvent.click(save());
    await waitFor(() => expect(m.patch).toHaveBeenCalledWith('/api/v1/projects/{id}', body({ github_auto: ['publish', 'merge'] })));
    expect(m.patch.mock.calls[0][1].body).not.toHaveProperty('thread_github_access');
});

it('starts the switches from project.github_auto and saves an empty list when all are turned off', async () => {
    openTab('github', { ...withRepos, github_auto: ['publish', 'close'] });
    expect(sw('publish')).toBeChecked();
    expect(sw('close')).toBeChecked();
    expect(sw('merge')).not.toBeChecked();
    fireEvent.click(sw('publish'));
    fireEvent.click(sw('close'));
    expect(save()).not.toBeDisabled();
    fireEvent.click(save());
    await waitFor(() => expect(m.patch).toHaveBeenCalledWith('/api/v1/projects/{id}', body({ github_auto: [] })));
});

const conflictsSwitch = () => screen.getByRole('switch', { name: 'projectSettings.githubConflictsNotify' });

it('has PR conflict notifications off by default and saves turning them on', async () => {
    openTab('github', withRepos);
    expect(conflictsSwitch()).not.toBeChecked();
    expect(save()).toBeDisabled();
    fireEvent.click(conflictsSwitch());
    expect(save()).not.toBeDisabled();
    fireEvent.click(save());
    await waitFor(() => expect(m.patch).toHaveBeenCalledWith('/api/v1/projects/{id}', body({ notify_pr_conflicts: true })));
});

it('starts the conflicts switch from the project and discards a change', () => {
    openTab('github', { ...withRepos, notify_pr_conflicts: true });
    expect(conflictsSwitch()).toBeChecked();
    fireEvent.click(conflictsSwitch());
    expect(conflictsSwitch()).not.toBeChecked();
    fireEvent.click(screen.getByRole('button', { name: 'projectSettings.discard' }));
    expect(conflictsSwitch()).toBeChecked();
});

it('opens on Basic and keeps context, automation and resource settings together', () => {
    open();
    expect(screen.getByRole('tab', { selected: true })).toHaveTextContent('projectSettings.tabBasic');
    expect(screen.getAllByRole('tab').map((el) => el.textContent)).toEqual([
        'projectSettings.tabBasic', 'projectSettings.tabDirectories', 'projectSettings.tabAutomation', 'projectSettings.tabPrompt', 'projectSettings.tabMemory', 'projectSettings.tabSkills', 'projectSettings.tabSchedule', 'projectSettings.tabGithub', 'projectSettings.tabFiles', 'projectSettings.sandbox', 'projectSettings.tabUsage',
    ]);
});

it('keeps Basic to the non-GitHub cards, in order', () => {
    open();
    expect(screen.getAllByRole('region').map((el) => el.getAttribute('aria-label'))).toEqual([
        'projectSettings.threadDefaults',
        'projectSettings.runtimeDiagnostics',
        'projectSettings.projectManagement',
        'deletion.dangerZone',
    ]);
});

it('puts the working directories on their own tab, with the Project files switch', () => {
    openDirectories();
    expect(screen.getByRole('tab', { selected: true })).toHaveTextContent('projectSettings.tabDirectories');
    expect(screen.getAllByRole('region').map((el) => el.getAttribute('aria-label'))).toEqual(['projectSettings.workingDir']);
    expect(screen.getByRole('switch', { name: 'projectSettings.projectFiles' })).toBeTruthy();
});

it('keeps archive and delete in the danger zone, last on Basic', () => {
    open();
    const zone = screen.getByRole('region', { name: 'deletion.dangerZone' });
    expect(within(zone).getByRole('button', { name: 'projectSettings.archiveAction' })).toBeTruthy();
    // Like their neighbours, the actions carry no icon.
    // One word each, no icon: the row's title already says what it acts on.
    for (const name of ['projectSettings.pauseAction', 'projectSettings.forkAction', 'projectSettings.archiveAction', 'deletion.deleteAction']) {
        expect(screen.getByRole('button', { name }).querySelector('svg')).toBeNull();
    }
    fireEvent.click(within(zone).getByRole('button', { name: 'deletion.deleteAction' }));
    expect(screen.getByRole('button', { name: 'deletion.confirm' })).toBeDisabled();
});

it('gives GitHub its own tab with the approval card, the conflicts card and the directories they apply to', () => {
    openTab('github', withRepos);
    expect(screen.getAllByRole('region').map((el) => el.getAttribute('aria-label'))).toEqual(['projectSettings.githubAuto', 'projectSettings.githubConflicts']);
    expect(screen.getByText('projectSettings.githubAppliesTo')).toBeTruthy();
    expect(screen.getByText('/git')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'projectSettings.githubChangeDir' })).toBeTruthy();
});

it('explains a missing working directory instead of showing dead GitHub toggles', () => {
    openTab('github', project);
    expect(screen.getByText('projectSettings.githubNoReposTitle')).toBeTruthy();
    expect(screen.queryByRole('switch')).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'projectSettings.githubOpenBasic' })).toBeTruthy();
});

it('pairs each scope’s model and effort on one row, with a distinct effort label per scope', () => {
    open();
    for (const name of ['projectSettings.coordinatorModel', 'projectSettings.threadModel']) {
        const group = screen.getByRole('group', { name });
        // The model picker and its own scope's effort picker share this row container.
        expect(within(group).getByRole('combobox', { name })).toBeTruthy();
        expect(within(group).getByRole('button', { name: 'effort.default' })).toBeTruthy();
    }
    // Each effort label names its scope, so the two are no longer identical.
    expect(screen.getByText('projectSettings.coordinatorEffort')).toBeTruthy();
    expect(screen.getByText('projectSettings.threadEffort')).toBeTruthy();
    expect(screen.queryByText('projectSettings.effort')).not.toBeInTheDocument();
});

it('saves each scope’s model and effort as before', async () => {
    open();
    const group = screen.getByRole('group', { name: 'projectSettings.coordinatorModel' });
    fireEvent.change(within(group).getByRole('combobox', { name: 'projectSettings.coordinatorModel' }), { target: { value: 'cc[1m]' } });
    fireEvent.click(within(group).getByRole('button', { name: 'effort.default' }));
    fireEvent.click(await screen.findByText('effort.high'));
    fireEvent.click(save());
    await waitFor(() => expect(m.patch).toHaveBeenCalledWith('/api/v1/projects/{id}', expect.objectContaining({
        params: { path: { id: 'p' } },
        body: expect.objectContaining({ coordinator_model: 'cc[1m]', coordinator_effort: 'high', thread_model: '', thread_effort: '' }),
    })));
});

it('puts each thread-default detail behind a labelled info icon', () => {
    open();
    for (const name of [
        'projectSettings.mode.autoHelp', 'projectSettings.coordinatorModelHelp',
        'projectSettings.threadModelHelp', 'projectSettings.maxRunningHelp',
    ]) {
        expect(screen.getByRole('button', { name }), name).toBeTruthy();
    }
    expect(screen.getAllByRole('button', { name: 'projectSettings.effortHelp' })).toHaveLength(2);
    // The external label still names the control it belongs to.
    expect(screen.getByRole('combobox', { name: 'projectSettings.permissionMode' })).toBeTruthy();
    // The card's own explanation is an info icon too, not a paragraph.
    expect(screen.getByRole('button', { name: 'projectSettings.threadDefaultsHelp' })).toBeTruthy();
    expect(screen.queryByText('projectSettings.threadDefaultsHelp')).not.toBeInTheDocument();
});

it('offers threads three permission levels: ask for everything, auto, never ask', () => {
    open();
    fireEvent.mouseDown(screen.getByRole('combobox', { name: 'projectSettings.permissionMode' }));
    expect(within(screen.getByRole('listbox')).getAllByRole('option').map((o) => o.getAttribute('data-value'))).toEqual(['default', 'auto', 'bypassPermissions']);
});

it('exposes a thread-default detail on a focusable, labelled info icon', async () => {
    open();
    const hint = screen.getByRole('button', { name: 'projectSettings.maxRunningHelp' });
    // Reachable with Tab, and its name is the explanation a screen reader reads.
    expect(hint.tabIndex).toBe(0);
    hint.focus();
    expect(document.activeElement).toBe(hint);
    fireEvent.mouseOver(hint);
    expect(await screen.findByRole('tooltip', {}, { timeout: 3000 })).toHaveTextContent('projectSettings.maxRunningHelp');
});

it('does not silently discard unsaved edits when switching tabs', async () => {
    const onTab = vi.fn();
    m.get.mockResolvedValue({ data: { max_running_threads_limit: 100, sandboxes: [] }, response: new Response() });
    m.patch.mockResolvedValue({ data: { ...project }, response: new Response() });
    render(<ProjectsHostProvider host={host}><MemoryRouter><ProjectSettingsDialog project={project as never} open tab="basic" onTab={onTab} onClose={vi.fn()} onChanged={vi.fn()} memoryKey={0} /></MemoryRouter></ProjectsHostProvider>);
    fireEvent.change(screen.getByRole('textbox', { name: 'project.name' }), { target: { value: 'Renamed' } });
    fireEvent.click(screen.getByRole('tab', { name: 'projectSettings.sandbox' }));
    expect(screen.getByText('projectSettings.discardTitle')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'common.cancel' }));
    expect(onTab).not.toHaveBeenCalled();
    fireEvent.click(await screen.findByRole('tab', { name: 'projectSettings.sandbox' }));
    fireEvent.click(await screen.findByRole('button', { name: 'projectSettings.discardConfirm' }));
    expect(onTab).toHaveBeenCalledWith('runtime');
});

// ---- Schedule tab ----

const scheduleItem = {
    id: 's1', project_id: 'p', prompt: 'Daily brief', cron: '0 9 * * *', timezone: 'UTC', enabled: true,
    next_run_at: '2026-01-05T09:00:00Z', last_run_at: '2026-01-04T09:00:00Z', last_status: 'ok', last_skipped: 0, version: 1,
    created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-04T09:00:00Z',
};

function openSchedule(items: unknown[], id = project.id) {
    m.get.mockImplementation((path: string) => Promise.resolve(
        path.endsWith('/schedules')
            ? { data: { schedules: items }, response: new Response() }
            : { data: { max_running_threads_limit: 100 }, response: new Response() },
    ));
    m.patch.mockResolvedValue({ data: { ...scheduleItem, enabled: false }, response: new Response() });
    m.post.mockImplementation((path: string, init?: { body?: Record<string, unknown> }) => Promise.resolve(
        path.endsWith('/preview')
            ? { data: { next_runs: ['2026-01-05T09:00:00Z'] }, response: new Response() }
            : { data: { ...scheduleItem, id: 's2', prompt: init?.body?.prompt ?? '' }, response: new Response() },
    ));
    m.del.mockResolvedValue({ data: { ok: true }, response: new Response() });
    render(<ProjectsHostProvider host={host}><MemoryRouter><ProjectSettingsDialog project={{ ...project, id } as never} open tab="schedule" onTab={vi.fn()} onClose={vi.fn()} onChanged={vi.fn()} memoryKey={0} /></MemoryRouter></ProjectsHostProvider>);
}

it('opens remote schedules on demand but keeps the safety poll passive', async () => {
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] });
    try {
        await act(async () => openSchedule([], 'dev~p'));
        await act(async () => { await vi.advanceTimersByTimeAsync(5 * 60_000); });
        const reads = m.get.mock.calls.filter(([path]) => path.endsWith('/schedules'));
        expect(reads.map(([, init]) => init.headers)).toEqual([undefined, { 'X-Projects-Background': '1' }]);
    } finally {
        vi.useRealTimers();
    }
});

it('lists a schedule with its expression, next run, last result and an enable switch', async () => {
    openSchedule([scheduleItem]);
    expect(await screen.findByText('Daily brief')).toBeTruthy();
    expect(screen.getByText('0 9 * * *')).toBeTruthy();
    expect(screen.getByText('projectSettings.scheduleNext')).toBeTruthy();
    expect(screen.getByText('projectSettings.scheduleLastRun')).toBeTruthy();

    fireEvent.click(screen.getByRole('switch', { name: 'projectSettings.scheduleEnabledFor' }));
    await waitFor(() => expect(m.patch).toHaveBeenCalledWith('/api/v1/projects/{id}/schedules/{scheduleId}', {
        params: { path: { id: 'p', scheduleId: 's1' } }, body: { enabled: false, version: 1 },
    }));
});

it('says a paused schedule is paused once, by its chip, not again in the next-run line', async () => {
    openSchedule([{ ...scheduleItem, enabled: false, next_run_at: undefined }]);
    expect(await screen.findByText('Daily brief')).toBeTruthy();
    expect(screen.getAllByText('projectSettings.schedulePaused')).toHaveLength(1);
    expect(screen.queryByText('projectSettings.scheduleNotScheduled')).not.toBeInTheDocument();
    expect(screen.queryByText('projectSettings.scheduleNext')).not.toBeInTheDocument();
});

it('deletes a schedule after asking', async () => {
    openSchedule([scheduleItem]);
    expect(await screen.findByText('Daily brief')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'projectSettings.scheduleDelete' }));
    const confirm = await screen.findAllByRole('button', { name: 'projectSettings.scheduleDelete' });
    fireEvent.click(confirm[confirm.length - 1]);
    await waitFor(() => expect(m.del).toHaveBeenCalledWith('/api/v1/projects/{id}/schedules/{scheduleId}', {
        params: { path: { id: 'p', scheduleId: 's1' } },
    }));
});

it('creates a schedule from the editor, previewing the cron expression', async () => {
    openSchedule([]);
    expect(await screen.findByText('projectSettings.scheduleEmptyTitle')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'projectSettings.scheduleAdd' }));
    expect(await screen.findByText('projectSettings.scheduleNewTitle')).toBeTruthy();

    fireEvent.change(screen.getByRole('textbox', { name: 'projectSettings.schedulePrompt' }), { target: { value: 'Morning brief' } });
    await waitFor(() => expect(m.post).toHaveBeenCalledWith('/api/v1/projects/{id}/schedules/preview', expect.anything()));

    fireEvent.click(screen.getByRole('button', { name: 'common.save' }));
    await waitFor(() => expect(m.post).toHaveBeenCalledWith('/api/v1/projects/{id}/schedules', expect.objectContaining({
        params: { path: { id: 'p' } },
        body: expect.objectContaining({ prompt: 'Morning brief', cron: '0 9 * * *', timezone: Intl.DateTimeFormat().resolvedOptions().timeZone, enabled: true }),
    })));
});

it('reads the schedules again when the stream says one of this project changed or ran, and after a reconnect', async () => {
    openSchedule([scheduleItem]);
    expect(await screen.findByText('Daily brief')).toBeTruthy();
    const reads = () => m.get.mock.calls.filter(([path]) => String(path).endsWith('/schedules')).length;
    expect(reads()).toBe(1);

    stream.emit?.({ type: 'schedules', project_id: 'other', data: null });
    stream.emit?.({ type: 'thread', project_id: 'p', data: {} });
    expect(reads()).toBe(1);

    m.get.mockImplementation((path: string) => Promise.resolve(
        path.endsWith('/schedules')
            ? { data: { schedules: [{ ...scheduleItem, prompt: 'Ran just now' }] }, response: new Response() }
            : { data: { max_running_threads_limit: 100 }, response: new Response() },
    ));
    stream.emit?.({ type: 'schedules', project_id: 'p', data: null });
    expect(await screen.findByText('Ran just now')).toBeTruthy();
    expect(reads()).toBe(2);

    stream.reopen?.();
    await waitFor(() => expect(reads()).toBe(3));
});

it('reads the schedules each time the tab opens, so one the coordinator made while it was closed shows', async () => {
    openSchedule([]);
    expect(await screen.findByText('projectSettings.scheduleEmptyTitle')).toBeTruthy();
    const reads = () => m.get.mock.calls.filter(([path]) => String(path).endsWith('/schedules')).length;
    const dialog = (tab: string) => <ProjectsHostProvider host={host}><MemoryRouter><ProjectSettingsDialog project={project as never} open tab={tab as never} onTab={vi.fn()} onClose={vi.fn()} onChanged={vi.fn()} memoryKey={0} /></MemoryRouter></ProjectsHostProvider>;
    cleanup();
    const view = render(dialog('basic'));

    // Created by schedule_create while the tab was not open: no event reached it.
    const made = { ...scheduleItem, id: 's9', prompt: 'Report progress every 3 hours', created_by: 'web coordinator session:730a2858 source:269dc4d2' };
    m.get.mockImplementation((path: string) => Promise.resolve(
        path.endsWith('/schedules')
            ? { data: { schedules: [made] }, response: new Response() }
            : { data: { max_running_threads_limit: 100 }, response: new Response() },
    ));
    view.rerender(dialog('schedule'));
    expect(await screen.findByText('Report progress every 3 hours')).toBeTruthy();
    expect(reads()).toBe(2);
});

it('runs a schedule now, disabled while it runs, and shows its result as the last run', async () => {
    openSchedule([scheduleItem]);
    expect(await screen.findByText('Daily brief')).toBeTruthy();
    let finish: (v: unknown) => void = () => undefined;
    m.post.mockImplementation(() => new Promise((resolve) => { finish = resolve; }));
    const run = screen.getByRole('button', { name: 'projectSettings.scheduleRunNow' });
    fireEvent.click(run);
    await waitFor(() => expect(m.post).toHaveBeenCalledWith('/api/v1/projects/{id}/schedules/{scheduleId}/run', {
        params: { path: { id: 'p', scheduleId: 's1' } },
    }));
    expect(run).toBeDisabled();
    expect(screen.getByLabelText('projectSettings.scheduleRunning')).toBeTruthy();

    finish({ data: { ...scheduleItem, last_run_at: '2026-01-04T12:00:00Z', last_status: 'failed', last_error: 'project is paused' }, response: new Response() });
    expect(await screen.findByText(/project is paused/)).toBeTruthy();
    expect(screen.getByRole('button', { name: 'projectSettings.scheduleRunNow' })).not.toBeDisabled();
    // Nothing else about the entry changed: no edit was sent.
    expect(m.patch).not.toHaveBeenCalled();
});

it('reads the repository links again only when asked, without marking the form changed', async () => {
    const linked = { ...withRepos, repos: [{ ...repos[0], remote_url: 'https://github.com/acme/old' }] };
    m.post.mockResolvedValue({ data: { ...withRepos, repos: [{ ...repos[0], remote_url: 'https://github.com/acme/new' }] }, response: new Response() });
    openDirectories(linked);
    expect(m.post).not.toHaveBeenCalledWith('/api/v1/projects/{id}/directories/remotes', expect.anything());
    fireEvent.click(screen.getByRole('button', { name: 'projectSettings.refreshRemotes' }));
    await waitFor(() => expect(screen.getByRole('link', { name: 'repo.openRemote' })).toHaveAttribute('href', 'https://github.com/acme/new'));
    expect(m.post).toHaveBeenCalledWith('/api/v1/projects/{id}/directories/remotes', { params: { path: { id: 'p' } } });
    expect(save()).toBeDisabled();
});

it('drops a link whose remote is gone after a refresh', async () => {
    m.post.mockResolvedValue({ data: withRepos, response: new Response() });
    openDirectories({ ...withRepos, repos: [{ ...repos[0], remote_url: 'https://github.com/acme/old' }] });
    fireEvent.click(screen.getByRole('button', { name: 'projectSettings.refreshRemotes' }));
    await waitFor(() => expect(screen.queryByRole('link', { name: 'repo.openRemote' })).not.toBeInTheDocument());
});

it('has no refresh button without a Git directory', () => {
    openDirectories();
    expect(screen.queryByRole('button', { name: 'projectSettings.refreshRemotes' })).not.toBeInTheDocument();
});

describe('defaults mode', () => {
    const defaults = { ...project, id: '', name: '', max_running_threads: 6, github_auto: [], repos: [] };
    function openDefaults(tab: 'basic' | 'automation' | 'github' | 'skills' | 'prompt' = 'basic') {
        const styleView = (s: Style) => ({ ...s, presets: PRESETS, max_length: 30 });
        m.get.mockImplementation((url: string) => Promise.resolve({ data: url.endsWith('/coordinator-prompt') ? { prompt: BUILT_IN, custom: false, default: BUILT_IN, max_length: 40 } : url.endsWith('/output-style') ? styleView({ style: '', text: '', scope: '' }) : { max_running_threads_limit: 100, sandboxes: [] }, response: new Response() }));
        m.put.mockImplementation((url: string, o: { body: { prompt: string } & Style }) => Promise.resolve({ data: url.endsWith('/output-style') ? styleView(o.body) : { prompt: o.body.prompt || BUILT_IN, custom: o.body.prompt !== '', default: BUILT_IN, max_length: 40 }, response: new Response() }));
        m.patch.mockResolvedValue({ data: { defaults, builtin: defaults }, response: new Response() });
        const onChanged = vi.fn();
        render(<ProjectsHostProvider host={host}><MemoryRouter><ProjectSettingsDialog defaults project={defaults as never} open tab={tab} onTab={vi.fn()} onClose={vi.fn()} onChanged={onChanged} memoryKey={0} /></MemoryRouter></ProjectsHostProvider>);
        return onChanged;
    }

    it('edits the coordinator prompt new projects start with, on the defaults route', async () => {
        openDefaults('prompt');
        const box = await promptBox();
        expect(box.value).toBe(BUILT_IN);
        expect(m.get).toHaveBeenCalledWith('/api/v1/projects/defaults/coordinator-prompt');
        fireEvent.change(box, { target: { value: 'Be terse.' } });
        fireEvent.click(screen.getByRole('button', { name: 'projectDefaults.save' }));
        await waitFor(() => expect(m.put).toHaveBeenCalledWith('/api/v1/projects/defaults/coordinator-prompt', { body: { prompt: 'Be terse.' } }));
    });

    it('edits the output style new projects start with, on the defaults route', async () => {
        openDefaults('prompt');
        expect(m.get).toHaveBeenCalledWith('/api/v1/projects/defaults/output-style');
        await pick(await styleSelect(), 'projectSettings.outputStyle.preset.report');
        fireEvent.click(screen.getByRole('button', { name: 'projectDefaults.save' }));
        await waitFor(() => expect(m.put).toHaveBeenCalledWith('/api/v1/projects/defaults/output-style', { body: { style: 'report', text: '', scope: '' } }));
    });

    it('shows only the tabs of settings that carry over, and nothing of one project', () => {
        openDefaults();
        expect(screen.getByText('projectDefaults.title')).toBeInTheDocument();
        expect(screen.getAllByRole('tab').map((t) => t.textContent)).toEqual([
            'projectSettings.tabBasic', 'projectSettings.tabAutomation', 'projectSettings.tabPrompt', 'projectSettings.tabSkills', 'projectSettings.tabGithub', 'projectSettings.sandbox',
        ]);
        expect(screen.queryByRole('textbox', { name: 'project.name' })).not.toBeInTheDocument();
        expect(screen.queryByText('projectSettings.workingDir')).not.toBeInTheDocument();
        expect(screen.queryByText('projectSettings.projectManagement')).not.toBeInTheDocument();
        expect(screen.getByRole('textbox', { name: 'projectSettings.maxRunning' })).toHaveValue('6');
    });

    it('the defaults carry the notification switches, both channels, on the Automation tab', async () => {
        openDefaults('automation');
        expect((await screen.findAllByRole('switch', { name: 'projectSettings.notifications.toggle' })).length).toBe(10);
    });

    it('saves to the defaults, without a name or directories', async () => {
        const onChanged = openDefaults();
        fireEvent.change(screen.getByRole('textbox', { name: 'projectSettings.maxRunning' }), { target: { value: '8' } });
        fireEvent.click(screen.getByRole('button', { name: 'projectDefaults.save' }));
        await waitFor(() => expect(m.patch).toHaveBeenCalledWith('/api/v1/projects/defaults', { body: expect.objectContaining({ max_running_threads: 8 }) }));
        const body = m.patch.mock.calls[0][1].body;
        expect(body).not.toHaveProperty('name');
        expect(body).not.toHaveProperty('directories');
        await waitFor(() => expect(onChanged).toHaveBeenCalledWith(defaults));
    });

    it('offers the GitHub approvals without a project directory', () => {
        openDefaults('github');
        expect(screen.queryByText('projectSettings.githubNoReposTitle')).not.toBeInTheDocument();
        expect(screen.getByText('projectDefaults.githubAppliesTo')).toBeInTheDocument();
        expect(screen.getByRole('switch', { name: 'projectSettings.githubGroups.publish' })).toBeInTheDocument();
    });

    it('lists no skill sources: there is no project to read them for', () => {
        openDefaults('skills');
        expect(screen.queryByText('projectSettings.skills.sources')).not.toBeInTheDocument();
        expect(m.get).not.toHaveBeenCalledWith('/api/v1/projects/{id}/skill-sources', expect.anything());
    });

    it('restores the built-in values after a confirm', async () => {
        m.del.mockResolvedValue({ data: { defaults, builtin: defaults }, response: new Response() });
        const onChanged = openDefaults();
        fireEvent.click(screen.getByRole('button', { name: 'projectDefaults.restore' }));
        fireEvent.click(await screen.findByRole('button', { name: 'projectDefaults.restoreConfirm' }));
        await waitFor(() => expect(m.del).toHaveBeenCalledWith('/api/v1/projects/defaults', {}));
        await waitFor(() => expect(onChanged).toHaveBeenCalledWith(defaults));
    });
});

describe('reset to and save as the project defaults, per tab', () => {
    const defaults = { ...project, id: '', name: '', auto_start_requests: false, prompt_suggestions: false, decision_expiry_hours: 0, coordinator_auto_answer: '', thread_auto_answer: '', github_auto: [], repos: [] };
    function openWith(p: Record<string, unknown>, tab: 'automation' | 'notifications' | 'basic' = 'basic') {
        m.get.mockImplementation((path: string) => Promise.resolve({ data: path === '/api/v1/projects/defaults' ? { defaults, builtin: defaults } : { max_running_threads_limit: 100, sandboxes: [] }, response: new Response() }));
        m.patch.mockImplementation((path: string, init: { body: Record<string, unknown> }) => Promise.resolve({ data: path === '/api/v1/projects/defaults' ? { defaults: { ...defaults, ...init.body }, builtin: defaults } : { ...p, ...init.body }, response: new Response() }));
        render(<ProjectsHostProvider host={host}><MemoryRouter><ProjectSettingsDialog project={p as never} open tab={tab} onTab={vi.fn()} onClose={vi.fn()} onChanged={vi.fn()} memoryKey={0} /></MemoryRouter></ProjectsHostProvider>);
    }
    const autoStart = () => screen.getByRole('switch', { name: 'projectSettings.automation.autoStart' });

    it('keeps old notifications links on the Automation tab', () => {
        openWith({ ...defaults, id: 'p', name: 'P' }, 'notifications');
        expect(screen.getByRole('tab', { selected: true })).toHaveTextContent('projectSettings.tabAutomation');
        expect(autoStart()).toBeInTheDocument();
    });

    it('says so when a tab matches the defaults, and offers nothing to do', async () => {
        openWith({ ...defaults, id: 'p', name: 'P' });
        expect(await screen.findByText('projectDefaults.sameAsDefaults')).toBeInTheDocument();
        expect(screen.queryByRole('button', { name: 'projectDefaults.resetCard' })).not.toBeInTheDocument();
    });

    it('fills the card from the defaults; nothing changes until Save', async () => {
        openWith({ ...defaults, id: 'p', name: 'P', auto_start_requests: true }, 'automation');
        expect(autoStart()).toBeChecked();
        fireEvent.click(await screen.findByRole('button', { name: 'projectDefaults.resetCard' }));
        expect(autoStart()).not.toBeChecked();
        expect(m.patch).not.toHaveBeenCalled();
        fireEvent.click(save());
        await waitFor(() => expect(m.patch).toHaveBeenCalledWith('/api/v1/projects/{id}', { params: { path: { id: 'p' } }, body: expect.objectContaining({ auto_start_requests: false }) }));
    });

    it('saves the tab as the defaults after a confirm, with only this tab’s settings', async () => {
        openWith({ ...defaults, id: 'p', name: 'P', auto_start_requests: true, max_running_threads: 9 }, 'automation');
        fireEvent.click(await screen.findByRole('button', { name: 'projectDefaults.saveTabAs' }));
        expect(m.patch).not.toHaveBeenCalled();
        fireEvent.click(await screen.findByRole('button', { name: 'projectDefaults.saveAsConfirm' }));
        await waitFor(() => expect(m.patch).toHaveBeenCalledWith('/api/v1/projects/defaults', { body: expect.objectContaining({ auto_start_requests: true }) }));
        expect(m.patch.mock.calls[0][1].body).toHaveProperty('config.notifications');
        expect(m.patch.mock.calls[0][1].body).not.toHaveProperty('max_running_threads');
        expect(m.patch.mock.calls[0][1].body).not.toHaveProperty('name');
        expect(await screen.findByText('projectDefaults.sameAsDefaults')).toBeInTheDocument();
    });

    it('resets only the card whose button is pressed: an unsaved edit in the other card stays', async () => {
        openWith({ ...defaults, id: 'p', name: 'P', auto_start_requests: true }, 'automation');
        const first = () => screen.getAllByRole('switch', { name: 'projectSettings.notifications.toggle' })[0] as HTMLInputElement;
        expect(first().checked).toBe(true);
        fireEvent.click(first());
        expect(first().checked).toBe(false);
        // Only the Automation card differs from the defaults, so it alone has a reset.
        const resets = await screen.findAllByRole('button', { name: 'projectDefaults.resetCard' });
        expect(resets).toHaveLength(1);
        expect(within(screen.getByRole('region', { name: 'projectSettings.automation.title' })).getByRole('button', { name: 'projectDefaults.resetCard' })).toBe(resets[0]);
        fireEvent.click(resets[0]);
        expect(autoStart()).not.toBeChecked();
        expect(first().checked).toBe(false);
    });

    it('a notifications card that differs from the defaults has its own reset, which leaves Automation alone', async () => {
        const off = { coordinator: { browser: false, im: true } };
        openWith({ ...defaults, id: 'p', name: 'P', auto_start_requests: true, config: { notifications: off } }, 'automation');
        const resets = await screen.findAllByRole('button', { name: 'projectDefaults.resetCard' });
        expect(resets).toHaveLength(2);
        fireEvent.click(within(screen.getByRole('region', { name: 'projectSettings.notifications.title' })).getByRole('button', { name: 'projectDefaults.resetCard' }));
        expect(autoStart()).toBeChecked();
        expect(screen.getAllByRole('switch', { name: 'projectSettings.notifications.toggle' })[0]).toBeChecked();
    });

    it('resets the thread defaults on Basic, never the name or directories', async () => {
        openWith({ ...defaults, id: 'p', name: 'Mine', max_running_threads: 9 }, 'basic');
        fireEvent.click(await screen.findByRole('button', { name: 'projectDefaults.resetCard' }));
        expect(screen.getByRole('textbox', { name: 'projectSettings.maxRunning' })).toHaveValue('4');
        expect(screen.getByRole('textbox', { name: 'project.name' })).toHaveValue('Mine');
    });
});

const BUILT_IN = 'You are the project coordinator.';
const PRESETS = [{ id: 'concise', text: 'Lead with the result.' }, { id: 'detailed', text: 'Explain the reasoning.' }, { id: 'report', text: '**Outcome**' }];
type Style = { style: string; text: string; scope: string };
function openPrompt(prompt = { prompt: BUILT_IN, custom: false, default: BUILT_IN, max_length: 40 }, style: Style = { style: '', text: '', scope: '' }) {
    const styleView = (s: Style) => ({ ...s, presets: PRESETS, max_length: 30 });
    m.get.mockImplementation((url: string) => Promise.resolve({
        data: url.endsWith('/coordinator-prompt') ? prompt : url.endsWith('/output-style') ? styleView(style) : { max_running_threads_limit: 100 }, response: new Response(),
    }));
    m.put.mockImplementation((url: string, o: { body: { prompt: string } & Style }) => Promise.resolve({
        data: url.endsWith('/output-style') ? styleView(o.body) : { prompt: o.body.prompt || BUILT_IN, custom: o.body.prompt !== '', default: BUILT_IN, max_length: 40 }, response: new Response(),
    }));
    render(<ProjectsHostProvider host={host}><MemoryRouter><ProjectSettingsDialog project={project as never} open tab="prompt" onTab={vi.fn()} onClose={vi.fn()} onChanged={vi.fn()} memoryKey={0} /></MemoryRouter></ProjectsHostProvider>);
}
const promptBox = () => screen.findByRole('textbox', { name: 'projectSettings.coordinatorPrompt' }) as Promise<HTMLTextAreaElement>;

it('starts the coordinator prompt editor from the built-in prompt and saves an edit', async () => {
    openPrompt();
    const box = await promptBox();
    expect(box.value).toBe(BUILT_IN);
    expect(screen.getByText('projectSettings.promptDefault')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'projectSettings.restoreDefault' })).toBeDisabled();
    expect(save()).toBeDisabled();

    fireEvent.change(box, { target: { value: 'Be terse.' } });
    expect(screen.getByText('projectSettings.promptCustom')).toBeTruthy();
    fireEvent.click(save());
    await waitFor(() => expect(m.put).toHaveBeenCalledWith('/api/v1/projects/{id}/coordinator-prompt', { params: { path: { id: 'p' } }, body: { prompt: 'Be terse.' } }));
    await waitFor(() => expect(save()).toBeDisabled());
});

it('restoring the built-in text saves the project back to following it', async () => {
    openPrompt({ prompt: 'Be terse.', custom: true, default: BUILT_IN, max_length: 40 });
    const box = await promptBox();
    expect(screen.getByText('projectSettings.promptCustom')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'projectSettings.restoreDefault' }));
    expect(box.value).toBe(BUILT_IN);
    expect(screen.getByText('projectSettings.promptDefault')).toBeTruthy();
    fireEvent.click(save());
    await waitFor(() => expect(m.put).toHaveBeenCalledWith('/api/v1/projects/{id}/coordinator-prompt', { params: { path: { id: 'p' } }, body: { prompt: '' } }));
});

it('will not save a coordinator prompt over the server limit', async () => {
    openPrompt();
    fireEvent.change(await promptBox(), { target: { value: 'x'.repeat(41) } });
    expect(screen.getByText(/projectSettings.promptTooLong/)).toBeTruthy();
    expect(save()).toBeDisabled();
});

const styleSelect = () => screen.findByRole('combobox', { name: 'projectSettings.outputStyle.style' });
const pick = async (combo: HTMLElement, option: string) => {
    fireEvent.mouseDown(combo);
    fireEvent.click(await screen.findByRole('option', { name: option }));
};

it('starts with no output style and shows what each preset tells the agents', async () => {
    openPrompt();
    expect((await styleSelect()).textContent).toBe('projectSettings.outputStyle.off');
    expect(screen.getByText('projectSettings.outputStyle.offHint')).toBeTruthy();
    expect(screen.getByRole('combobox', { name: 'projectSettings.outputStyle.scope' })).toHaveAttribute('aria-disabled', 'true');

    await pick(await styleSelect(), 'projectSettings.outputStyle.preset.report');
    expect(screen.getByText('**Outcome**')).toBeTruthy();
    expect(save()).toBeEnabled();
    fireEvent.click(save());
    await waitFor(() => expect(m.put).toHaveBeenCalledWith('/api/v1/projects/{id}/output-style', { params: { path: { id: 'p' } }, body: { style: 'report', text: '', scope: '' } }));
    expect(m.put).not.toHaveBeenCalledWith('/api/v1/projects/{id}/coordinator-prompt', expect.anything());
    await waitFor(() => expect(save()).toBeDisabled());
});

it('customizes a preset from its text and limits it to the threads', async () => {
    openPrompt(undefined, { style: 'concise', text: '', scope: '' });
    await styleSelect();
    fireEvent.click(screen.getByRole('button', { name: 'projectSettings.outputStyle.customize' }));
    const box = screen.getByRole('textbox', { name: 'projectSettings.outputStyle.text' }) as HTMLTextAreaElement;
    expect(box.value).toBe('Lead with the result.');
    fireEvent.change(box, { target: { value: 'Answer in haiku.' } });
    await pick(screen.getByRole('combobox', { name: 'projectSettings.outputStyle.scope' }), 'projectSettings.outputStyle.scopeThreads');
    fireEvent.click(save());
    await waitFor(() => expect(m.put).toHaveBeenCalledWith('/api/v1/projects/{id}/output-style', { params: { path: { id: 'p' } }, body: { style: 'custom', text: 'Answer in haiku.', scope: 'threads' } }));
});

it('will not save an empty or too long custom style', async () => {
    openPrompt(undefined, { style: 'custom', text: 'Answer in haiku.', scope: '' });
    const box = await screen.findByRole('textbox', { name: 'projectSettings.outputStyle.text' });
    fireEvent.change(box, { target: { value: '   ' } });
    expect(save()).toBeDisabled();
    fireEvent.change(box, { target: { value: 'x'.repeat(31) } });
    expect(screen.getByText(/projectSettings.promptTooLong/)).toBeTruthy();
    expect(save()).toBeDisabled();
});

it('previews thread model reset, cancels without writing and confirms once', async () => {
    open();
    const data = { affected: 2, model: '', profile: '' };
    m.get.mockResolvedValue({ data, response: new Response() });
    const reset = screen.getByText('projectSettings.resetModels');
    fireEvent.click(reset);
    fireEvent.click(await screen.findByText('common.cancel'));
    expect(m.post).not.toHaveBeenCalled();
    await waitFor(() => expect(screen.queryByText('projectSettings.resetConfirm')).toBeNull());
    m.post.mockResolvedValue({ data, response: new Response() });
    fireEvent.click(reset);
    fireEvent.click(await screen.findByText('projectSettings.resetConfirm'));
    expect(m.post).toHaveBeenCalledWith('/api/v1/projects/{id}/thread-model-reset', { params: { path: { id: 'p' } }, body: data });
    expect(await screen.findByText('projectSettings.resetDone')).toBeTruthy();
});

it('requires saved models and recovers from a failed reset', async () => {
    open();
    const reset = screen.getByText('projectSettings.resetModels');
    m.get.mockResolvedValue({ data: { affected: 1, model: '', profile: '' }, response: new Response() });
    m.post.mockRejectedValueOnce(new Error('conflict'));
    fireEvent.click(reset);
    fireEvent.click(await screen.findByText('projectSettings.resetConfirm'));
    expect(await screen.findByText('projectSettings.resetFailed')).toBeTruthy();
    await waitFor(() => expect(screen.queryByText('projectSettings.resetConfirm')).toBeNull());
    fireEvent.change(screen.getByRole('combobox', { name: 'projectSettings.threadModel' }), { target: { value: 'new' } });
    expect(reset).toBeDisabled();
    expect(screen.getByText('projectSettings.resetSave')).toBeTruthy();
});

it('does not offer a reset for an archived project', () => {
    open({ ...project, archived_at: '2026-01-01' });
    expect(screen.queryByText('projectSettings.resetModels')).toBeNull();
});

it('discards a preview if a model was edited while loading', async () => {
    open();
    let finish!: (response: unknown) => void;
    m.get.mockReturnValueOnce(new Promise((resolve) => { finish = resolve; }));
    fireEvent.click(screen.getByText('projectSettings.resetModels'));
    const model = screen.getByRole('combobox', { name: 'projectSettings.threadModel' });
    fireEvent.change(model, { target: { value: 'new' } });
    finish({ data: { affected: 2, profile: '', model: '' }, response: new Response() });
    await waitFor(() => expect(screen.getByText('projectSettings.resetSave')).toBeTruthy());
    expect(screen.queryByText('projectSettings.resetConfirm')).toBeNull();
});


describe('the page list', () => {
    const base = (tab: string, props: Record<string, unknown> = {}) => {
        m.get.mockImplementation((path: string) => Promise.resolve(
            path.endsWith('/skill-sources') ? { data: { sources: [] }, response: new Response() } : { data: { max_running_threads_limit: 100, sandboxes: [] }, response: new Response() },
        ));
        const onTab = vi.fn();
        render(<ProjectsHostProvider host={host}><MemoryRouter><ProjectSettingsDialog project={project as never} open tab={tab as never} onTab={onTab} onClose={vi.fn()} onChanged={vi.fn()} memoryKey={0} {...props} /></MemoryRouter></ProjectsHostProvider>);
        return onTab;
    };
    const narrowScreen = () => vi.stubGlobal('matchMedia', (q: string) => ({ matches: true, media: q, addEventListener: () => undefined, removeEventListener: () => undefined, addListener: () => undefined, removeListener: () => undefined }));
    afterEach(() => { vi.unstubAllGlobals(); });

    it('lists the pages in four groups beside the page on a wide screen, and opens one on a click', () => {
        const onTab = base('basic');
        expect(screen.getByRole('tablist')).toHaveAttribute('aria-orientation', 'vertical');
        for (const g of ['project', 'agents', 'work', 'runtime']) expect(screen.getByText(`projectSettings.groups.${g}`)).toBeTruthy();
        fireEvent.click(screen.getByRole('tab', { name: 'projectSettings.tabGithub' }));
        expect(onTab).toHaveBeenCalledWith('github');
    });

    it('moves between the pages with the arrow keys, and opens the one in focus with Enter', () => {
        base('basic');
        const first = screen.getByRole('tab', { name: 'projectSettings.tabBasic' });
        first.focus();
        fireEvent.keyDown(first, { key: 'ArrowDown' });
        expect(screen.getByRole('tab', { name: 'projectSettings.tabDirectories' })).toHaveFocus();
        fireEvent.keyDown(document.activeElement as HTMLElement, { key: 'End' });
        expect(screen.getByRole('tab', { name: 'projectSettings.tabUsage' })).toHaveFocus();
        fireEvent.keyDown(document.activeElement as HTMLElement, { key: 'ArrowDown' });
        expect(screen.getByRole('tab', { name: 'projectSettings.tabBasic' })).toHaveFocus();
    });

    it('shows only the pages that carry over in the project defaults', () => {
        base('basic', { defaults: true });
        expect(screen.getAllByRole('tab').map((el) => el.textContent)).toEqual([
            'projectSettings.tabBasic', 'projectSettings.tabAutomation', 'projectSettings.tabPrompt', 'projectSettings.tabSkills', 'projectSettings.tabGithub', 'projectSettings.sandbox',
        ]);
        expect(screen.queryByText('projectSettings.groups.work')).toBeTruthy();
    });

    it('on a narrow screen opens on the list when the gear opened Basic, and on the page for a link', () => {
        narrowScreen();
        base('basic');
        expect(screen.queryByRole('tab')).not.toBeInTheDocument();
        expect(screen.getByRole('button', { name: 'projectSettings.tabGithub' })).toBeTruthy();
        expect(screen.queryByRole('textbox', { name: 'project.name' })).not.toBeInTheDocument();
        cleanup();
        base('memory');
        expect(screen.getByRole('button', { name: 'projectSettings.back' })).toBeTruthy();
        expect(screen.getByText('projectSettings.instructions')).toBeTruthy();
    });

    it('on a narrow screen a pick from the list asks for that page', () => {
        narrowScreen();
        const onTab = base('basic');
        fireEvent.click(screen.getByRole('button', { name: 'projectSettings.tabGithub' }));
        expect(onTab).toHaveBeenCalledWith('github');
    });

    it('on a narrow screen lists Files under Work and opens it', () => {
        narrowScreen();
        const onTab = base('basic');
        fireEvent.click(screen.getByRole('button', { name: 'projectSettings.tabFiles' }));
        expect(onTab).toHaveBeenCalledWith('files');
    });

    it('back returns to the list; with unsaved edits it asks first and keeps them on Cancel', async () => {
        narrowScreen();
        base('automation');
        fireEvent.click(screen.getByRole('button', { name: 'projectSettings.back' }));
        expect(screen.getByRole('button', { name: 'projectSettings.tabGithub' })).toBeTruthy();
        cleanup();

        base('automation');
        fireEvent.click(screen.getByRole('switch', { name: 'projectSettings.automation.autoStart' }));
        fireEvent.click(screen.getByRole('button', { name: 'projectSettings.back' }));
        expect(screen.getByText('projectSettings.discardTitle')).toBeTruthy();
        fireEvent.click(screen.getByRole('button', { name: 'common.cancel' }));
        await waitFor(() => expect(screen.queryByText('projectSettings.discardTitle')).not.toBeInTheDocument());
        expect(screen.getByRole('switch', { name: 'projectSettings.automation.autoStart' })).toBeChecked();
        fireEvent.click(screen.getByRole('button', { name: 'projectSettings.back' }));
        fireEvent.click(await screen.findByRole('button', { name: 'projectSettings.discardConfirm' }));
        expect(await screen.findByRole('button', { name: 'projectSettings.tabGithub' })).toBeTruthy();
    });
});

describe('the Files page', () => {
    const file = { thread_id: 't1', thread_seq: 3, thread_title: 'Draft', path: 'out/report.md', name: 'report.md', size: 10, created_at: new Date().toISOString() };
    const openFiles = (files: unknown[], props: Record<string, unknown> = {}) => {
        m.get.mockImplementation((path: string) => Promise.resolve(
            path === '/api/v1/projects/{id}/files' ? { data: { files }, response: new Response() } : { data: { max_running_threads_limit: 100, sandboxes: [] }, response: new Response() },
        ));
        const onClose = vi.fn();
        render(<ProjectsHostProvider host={host}><MemoryRouter><ProjectSettingsDialog project={project as never} open tab="files" onTab={vi.fn()} onClose={onClose} onChanged={vi.fn()} memoryKey={0} {...props} /></MemoryRouter></ProjectsHostProvider>);
        return onClose;
    };

    it('lists the files the project sent, read from the project route', async () => {
        openFiles([file]);
        expect(await screen.findByText('report.md')).toBeTruthy();
        expect(m.get).toHaveBeenCalledWith('/api/v1/projects/{id}/files', { params: { path: { id: 'p' } } });
        expect(screen.getByRole('tab', { selected: true })).toHaveTextContent('projectSettings.tabFiles');
        expect(screen.queryByRole('button', { name: 'common.save' })).not.toBeInTheDocument();
    });

    it('closes the settings and shows the message that carried a file', async () => {
        const onShowFile = vi.fn();
        const onClose = openFiles([file], { onShowFile });
        fireEvent.click(await screen.findByRole('button', { name: 'sentFiles.jump' }));
        expect(onClose).toHaveBeenCalled();
        expect(onShowFile).toHaveBeenCalledWith(expect.objectContaining({ path: 'out/report.md' }));
    });

    it('says so when nothing was sent', async () => {
        openFiles([]);
        expect(await screen.findByText('sentFiles.empty')).toBeTruthy();
    });

    it('is not a page of the project defaults', () => {
        m.get.mockResolvedValue({ data: { max_running_threads_limit: 100, sandboxes: [] }, response: new Response() });
        render(<ProjectsHostProvider host={host}><MemoryRouter><ProjectSettingsDialog defaults project={project as never} open tab="files" onTab={vi.fn()} onClose={vi.fn()} onChanged={vi.fn()} memoryKey={0} /></MemoryRouter></ProjectsHostProvider>);
        expect(screen.queryByRole('tab', { name: 'projectSettings.tabFiles' })).not.toBeInTheDocument();
        expect(m.get).not.toHaveBeenCalledWith('/api/v1/projects/{id}/files', expect.anything());
    });
});
