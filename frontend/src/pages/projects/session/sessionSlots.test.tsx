// Every place that switches a project's launch profile and model uses the same
// menu: browse another profile, and only picking a model saves, once.
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { afterEach, expect, it, vi } from 'vitest';
import ProjectPage, { forgetProjectDetails } from '../../../../packages/projects/src/pages/ProjectPage';
import { ProjectSettingsDialog } from '../../../../packages/projects/src/components/project/ProjectSettingsDialog';
import { ProjectsHostProvider } from '../../../../packages/projects/src/host/ProjectsHost';
import { sessionSlots } from './sessionSlots';

const m = vi.hoisted(() => ({ get: vi.fn(), patch: vi.fn() }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string, o?: { defaultValue?: string }) => o?.defaultValue ?? key, i18n: { language: 'en' } }) }));
vi.mock('../../../../packages/projects/src/client', async (actual) => ({ ...await actual<object>(), api: { GET: m.get, PATCH: m.patch } }));
vi.mock('../../../../packages/projects/src/hooks/useModels', () => ({ useModels: () => ({ models: [] }) }));
vi.mock('../../../../packages/projects/src/hooks/useProjectEvents', () => ({ useProjectEvents: vi.fn() }));
vi.mock('../../../../packages/projects/src/hooks/useProjectList', () => ({ useProjectList: () => ({ all: [] }) }));
vi.mock('../../../../packages/projects/src/hooks/useTranscript', () => ({ useTranscript: () => ({ events: [], apply: vi.fn(), edit: vi.fn(), catchUp: vi.fn(async () => undefined), subagents: {} }) }));
// The coordinator's message box, reduced to the two places a picker sits.
vi.mock('../../../../packages/projects/src/components/project/ConversationPane', () => ({
    ConversationPane: ({ modelControl, composerContext }: { modelControl: React.ReactNode; composerContext: React.ReactNode }) => (
        <><div data-testid="coordinator">{modelControl}</div><div data-testid="defaults">{composerContext}</div></>
    ),
}));
vi.mock('../../../../packages/projects/src/components/project/OverviewPane', () => ({ OverviewPane: () => null }));
vi.mock('../../../../packages/projects/src/components/workspace/WorkspaceLayout', () => ({ useWorkspacePane: () => ({ narrow: false, reveal: vi.fn() }), WorkspaceLayout: ({ main }: { main: React.ReactNode }) => <>{main}</> }));
vi.mock('./QuotaCard', () => ({ default: () => null }));
vi.mock('./SessionQuotaRing', () => ({ default: () => null }));
vi.mock('@/contexts/ProfileContext', () => ({ useProfileContext: () => ({ getProfiles: () => [{ id: 'p1', name: 'Profile one' }] }) }));
vi.mock('@/services/profileApi', () => ({
    profileApi: {
        getClaudeCodeModels: async (profile: string) => ({
            unified: false,
            tiers: [{ alias: '', model: 'cc', provider_name: 'A', provider_model: `${profile || 'main'}-default` },
                ...(profile ? [{ alias: 'opus', model: 'opus', provider_name: 'B', provider_model: 'glm' }] : [])],
        }),
    },
}));

const host = { paths: { list: '/projects', project: (id: string) => `/projects/${id}`, folder: () => '/folders' }, session: sessionSlots };
const project = { id: 'p', type: 'project', main_thread_id: 'main', name: 'P', goal: '', instructions: '', repos: [], coordinator_model: '', thread_model: '', coordinator_profile: '', thread_profile: '', max_running_threads: 4 };
const respond = () => {
    m.get.mockImplementation(async (url: string) => ({ data: url === '/api/v1/projects/{id}' ? { project, threads: [], coordinator_busy: false }
        : url.endsWith('permission-modes') ? { modes: [] } : { max_running_threads_limit: 100 }, response: new Response() }));
    m.patch.mockResolvedValue({ data: project, response: new Response() });
};
afterEach(() => { forgetProjectDetails(); cleanup(); localStorage.clear(); vi.clearAllMocks(); });

async function pickOpusOfProfileOne(trigger: HTMLElement) {
    fireEvent.click(trigger);
    fireEvent.click(screen.getByRole('menuitem', { name: /Configuration profile/ }));
    fireEvent.click(screen.getByRole('menuitem', { name: /Profile one/ }));
    // Browsing keeps the menu open beside the current tiers, and saves nothing.
    await screen.findByText('Opus');
    expect(screen.getAllByRole('menu')).toHaveLength(3);
    expect(m.patch).not.toHaveBeenCalled();
    fireEvent.click(screen.getByText('Opus'));
    await waitFor(() => expect(screen.queryByRole('menu')).not.toBeInTheDocument());
}

it.each([
    ['coordinator composer', 'coordinator', { coordinator_profile: 'p1', coordinator_model: 'opus' }],
    ['thread defaults above the composer', 'defaults', { thread_profile: 'p1', thread_model: 'opus' }],
])('switches profile and model in one menu: %s', async (_, place, body) => {
    respond();
    render(<MemoryRouter initialEntries={['/projects/p']}><ProjectsHostProvider host={host}><Routes><Route path="/projects/:id" element={<ProjectPage />} /></Routes></ProjectsHostProvider></MemoryRouter>);
    const area = await screen.findByTestId(place);
    await pickOpusOfProfileOne(await within(area).findByRole('button', { name: /main-default/ }));
    expect(m.patch).toHaveBeenCalledExactlyOnceWith('/api/v1/projects/{id}', expect.objectContaining({ body }));
});

it.each([
    ['coordinator model', 0, { coordinator_profile: 'p1', coordinator_model: 'opus', thread_profile: '', thread_model: '' }],
    ['default thread model', 1, { coordinator_profile: '', coordinator_model: '', thread_profile: 'p1', thread_model: 'opus' }],
])('uses the same menu in project settings and keeps the Save step: %s', async (_, index, body) => {
    respond();
    render(<MemoryRouter><ProjectsHostProvider host={host}><ProjectSettingsDialog project={project as never} open tab="basic" onTab={vi.fn()} onClose={vi.fn()} onChanged={vi.fn()} memoryKey={0} /></ProjectsHostProvider></MemoryRouter>);
    const triggers = await screen.findAllByRole('button', { name: /main-default/ });
    expect(triggers).toHaveLength(2);
    await pickOpusOfProfileOne(triggers[index]);
    expect(m.patch).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: /common\.save/ }));
    await waitFor(() => expect(m.patch).toHaveBeenCalledExactlyOnceWith('/api/v1/projects/{id}', expect.objectContaining({ body: expect.objectContaining(body) })));
});
