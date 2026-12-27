import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { MemoryRouter } from 'react-router-dom';
import { ProjectSettingsDialog } from './ProjectSettingsDialog';
import { ProjectsHostProvider } from '../../../host/ProjectsHost';

const m = vi.hoisted(() => ({ get: vi.fn(), patch: vi.fn(), bindings: [] as unknown[] }));
vi.mock('react-i18next', () => ({
    useTranslation: () => ({ t: (key: string, o?: Record<string, unknown>) => (o ? `${key} ${Object.values(o).join(' ')}` : key), i18n: { language: 'en' } }),
}));
vi.mock('../../../client', async (actual) => ({ ...await actual<typeof import('../../../client')>(), api: { GET: m.get, PATCH: m.patch } }));
vi.mock('../../../hooks/useModels', () => ({ useModels: () => ({ models: [] }) }));
// The bindings only say whether this project has an IM chat; the settings card
// asks that to show or hide the IM column.
vi.mock('../../im/useImBindings', () => ({
    useChannelBindings: () => ({ bindings: m.bindings, byChat: new Map(), error: null, bind: async () => undefined, unbind: async () => undefined }),
}));

const paths = { list: '/projects', project: (id: string) => `/projects/${id}`, folder: () => '/folders', im: '/im' };
const withIM = { paths, im: { listBots: async () => [], listChats: async () => [] } };
const project = {
    id: 'p', type: 'project', name: 'P', goal: '', instructions: '', repos: [], coordinator_model: '', thread_model: '',
    max_running_threads: 4, thread_permission_mode: 'auto', coordinator_effort: '', thread_effort: '',
};

afterEach(() => { cleanup(); vi.clearAllMocks(); m.bindings = []; });

function open(p: Record<string, unknown> = project, host: Record<string, unknown> = { paths }) {
    m.get.mockImplementation((url: string) => Promise.resolve({
        data: url.endsWith('/skill-sources') ? { sources: [] } : { max_running_threads_limit: 100 },
        response: new Response(),
    }));
    m.patch.mockImplementation((_url: string, opts: { body: Record<string, unknown> }) => Promise.resolve({ data: { ...p, ...opts.body }, response: new Response() }));
    render(<ProjectsHostProvider host={host as never}><MemoryRouter><ProjectSettingsDialog project={p as never} open tab="automation" onTab={vi.fn()} onClose={vi.fn()} onChanged={vi.fn()} memoryKey={0} /></MemoryRouter></ProjectsHostProvider>);
}

const switchFor = (kind: string, channel: string) =>
    screen.getByRole('switch', { name: new RegExp(`kind\\.${kind}\\b.*channel\\.${channel}$`) }) as HTMLInputElement;
const save = () => screen.getByRole('button', { name: 'common.save' });

it('sits on the Automation tab, with one browser switch per kind and no IM column when no chat is bound', () => {
    open();
    expect(screen.getByRole('tab', { name: 'projectSettings.tabAutomation' })).toHaveAttribute('aria-selected', 'true');
    for (const kind of ['coordinator', 'threads', 'needs_you', 'permissions', 'failures']) {
        expect(switchFor(kind, 'browser').checked).toBe(true);
    }
    expect(screen.queryByRole('switch', { name: /channel\.im$/ })).toBeNull();
    expect(screen.getByText('projectSettings.notifications.footNoIM')).toBeTruthy();
});

it('adds the IM column when a chat is bound to the project, and saves the switch it changes', async () => {
    m.bindings = [{ id: 'b1', platform: 'telegram', chat_id: 'c', project_id: 'p' }];
    open(project, withIM);
    expect(switchFor('failures', 'im').checked).toBe(true);
    fireEvent.click(switchFor('failures', 'im'));
    expect(switchFor('failures', 'browser').checked).toBe(true);
    fireEvent.click(save());
    await waitFor(() => expect(m.patch).toHaveBeenCalledWith('/api/v1/projects/{id}', {
        params: { path: { id: 'p' } },
        body: expect.objectContaining({
            config: { notifications: expect.objectContaining({ failures: { browser: true, im: false }, coordinator: { browser: true, im: true } }) },
        }),
    }));
});

it('shows a saved switch as off, and leaves the other kinds alone', () => {
    const saved = {
        ...project,
        config: {
            notifications: {
                coordinator: { browser: true, im: true }, threads: { browser: true, im: true }, needs_you: { browser: true, im: true },
                permissions: { browser: true, im: true }, failures: { browser: false, im: true },
            },
        },
    };
    open(saved);
    expect(switchFor('failures', 'browser').checked).toBe(false);
    expect(switchFor('coordinator', 'browser').checked).toBe(true);
    expect(save()).toBeDisabled();
});
