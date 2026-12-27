import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { MemoryRouter } from 'react-router-dom';
import { ProjectSettingsDialog } from './ProjectSettingsDialog';
import { ProjectsHostProvider } from '../../../host/ProjectsHost';

const m = vi.hoisted(() => ({ get: vi.fn(), patch: vi.fn() }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string, o?: { count?: number }) => (o?.count != null ? `${key}:${o.count}` : key), i18n: { language: 'en' } }) }));
vi.mock('../../../client', async (actual) => ({ ...await actual<typeof import('../../../client')>(), api: { GET: m.get, PATCH: m.patch } }));
vi.mock('../../../hooks/useModels', () => ({ useModels: () => ({ models: [] }) }));

const host = { paths: { list: '/projects', project: (id: string) => `/projects/${id}`, folder: () => '/folders' } };
const project = { id: 'p', type: 'project', name: 'P', goal: '', instructions: '', repos: [], coordinator_model: '', thread_model: '', max_running_threads: 4 };
const sources = [
    { scope: 'project', kind: 'skills', path: '/data/p/.agents/skills', enabled: true, count: 1 },
    { scope: 'repo', kind: 'skills', path: '/code/p/.claude/skills', enabled: true, count: 2 },
    { scope: 'user', kind: 'skills', path: '/home/me/.claude/skills', enabled: true, count: 3 },
];
afterEach(() => { cleanup(); vi.clearAllMocks(); });

function open(p: Record<string, unknown> = project) {
    m.get.mockImplementation((url: string) => Promise.resolve(url.endsWith('/skill-sources')
        ? { data: { sources }, response: new Response() }
        : { data: { max_running_threads_limit: 100 }, response: new Response() }));
    m.patch.mockResolvedValue({ data: { ...p }, response: new Response() });
    render(<ProjectsHostProvider host={host}><MemoryRouter><ProjectSettingsDialog project={p as never} open tab="skills" onTab={vi.fn()} onClose={vi.fn()} onChanged={vi.fn()} memoryKey={0} /></MemoryRouter></ProjectsHostProvider>);
}
const repo = () => screen.getByRole('switch', { name: 'projectSettings.skills.repo' }) as HTMLInputElement;
const home = () => screen.getByRole('switch', { name: 'projectSettings.skills.home' }) as HTMLInputElement;
const save = () => screen.getByRole('button', { name: 'common.save' });
const patched = (body: Record<string, unknown>) => waitFor(() => expect(m.patch).toHaveBeenCalledWith('/api/v1/projects/{id}', { params: { path: { id: 'p' } }, body: expect.objectContaining(body) }));

it('has its own tab, both switches are on for a new project, and the sources are listed with their counts', async () => {
    open();
    expect(screen.getByRole('tab', { name: 'projectSettings.tabSkills' })).toHaveAttribute('aria-selected', 'true');
    expect(repo().checked).toBe(true);
    expect(home().checked).toBe(true);
    expect(save()).toBeDisabled();
    const rows = await screen.findAllByTestId('skill-source');
    expect(rows).toHaveLength(3);
    expect(rows[1]).toHaveTextContent('/code/p/.claude/skills');
    expect(rows[1]).toHaveTextContent('projectSettings.skills.count:2');
});

it('turning a switch off saves it and greys its sources before the save', async () => {
    open();
    const rows = await screen.findAllByTestId('skill-source');
    fireEvent.click(home());
    expect(rows[2]).toHaveTextContent('projectSettings.skills.off');
    expect(rows[1]).toHaveTextContent('projectSettings.skills.count:2');
    fireEvent.click(save());
    await patched({ skills_repo_off: false, skills_home_off: true });
});

it('shows a saved off switch as off', async () => {
    open({ ...project, skills_repo_off: true });
    await screen.findAllByTestId('skill-source');
    expect(repo().checked).toBe(false);
    expect(home().checked).toBe(true);
});
