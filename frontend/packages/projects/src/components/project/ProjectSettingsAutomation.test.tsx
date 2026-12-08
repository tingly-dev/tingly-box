import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { MemoryRouter } from 'react-router-dom';
import { ProjectSettingsDialog } from './ProjectSettingsDialog';
import { ProjectsHostProvider } from '../../host/ProjectsHost';

const m = vi.hoisted(() => ({ get: vi.fn(), patch: vi.fn() }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string, o?: { max?: number; minutes?: number }) => (o?.max != null ? `${key}:${o.max}` : o?.minutes != null ? `${key}:${o.minutes}` : key), i18n: { language: 'en' } }) }));
vi.mock('../../client', async (actual) => ({ ...await actual<typeof import('../../client')>(), api: { GET: m.get, PATCH: m.patch } }));
vi.mock('../../hooks/useModels', () => ({ useModels: () => ({ models: [] }) }));

const host = { paths: { list: '/projects', project: (id: string) => `/projects/${id}`, folder: () => '/folders' } };
const project = { id: 'p', type: 'project', name: 'P', goal: '', instructions: '', repos: [], coordinator_model: '', thread_model: '', max_running_threads: 4 };
afterEach(() => { cleanup(); vi.clearAllMocks(); });

function open(p: Record<string, unknown> = project) {
    m.get.mockResolvedValue({ data: { max_running_threads_limit: 100 }, response: new Response() });
    m.patch.mockResolvedValue({ data: { ...p }, response: new Response() });
    render(<ProjectsHostProvider host={host}><MemoryRouter><ProjectSettingsDialog project={p as never} open tab="automation" onTab={vi.fn()} onClose={vi.fn()} onChanged={vi.fn()} memoryKey={0} /></MemoryRouter></ProjectsHostProvider>);
    return screen.getByRole('region', { name: 'projectSettings.automation.title' });
}
const save = () => screen.getByRole('button', { name: 'common.save' });
const autoStart = () => screen.getByRole('switch', { name: 'projectSettings.automation.autoStart' }) as HTMLInputElement;
const patched = (body: Record<string, unknown>) => waitFor(() => expect(m.patch).toHaveBeenCalledWith('/api/v1/projects/{id}', { params: { path: { id: 'p' } }, body: expect.objectContaining(body) }));

function pick(name: string, option: string) {
    fireEvent.mouseDown(screen.getByRole('combobox', { name }));
    fireEvent.click(within(screen.getByRole('listbox')).getByRole('option', { name: option }));
}

it('has its own tab, and everything in it is off for a new project', () => {
    open();
    expect(screen.getByRole('tab', { name: 'projectSettings.tabAutomation' })).toHaveAttribute('aria-selected', 'true');
    expect(autoStart().checked).toBe(false);
    expect(screen.queryByRole('textbox', { name: 'projectSettings.automation.autoStartLimit' })).not.toBeInTheDocument();
    expect(screen.getByRole('combobox', { name: 'projectSettings.automation.coordinatorAnswer' })).toHaveTextContent('autoAnswer.off');
    expect(screen.getByRole('combobox', { name: 'projectSettings.automation.threadAnswer' })).toHaveTextContent('projectSettings.automation.threadDefault');
    expect((screen.getByRole('textbox', { name: 'projectSettings.decisionExpiry' }) as HTMLInputElement).value).toBe('0');
    expect(save()).toBeDisabled();
});

it('turns auto-start on with a daily limit of 3 and saves it', async () => {
    open();
    fireEvent.click(autoStart());
    const limit = screen.getByRole('textbox', { name: 'projectSettings.automation.autoStartLimit' }) as HTMLInputElement;
    expect(limit.value).toBe('3');
    fireEvent.change(limit, { target: { value: '5' } });
    fireEvent.click(save());
    await patched({ auto_start_per_day: 5 });
});

it('refuses a daily limit outside 1 to 20', () => {
    open({ ...project, auto_start_per_day: 2 });
    expect(autoStart().checked).toBe(true);
    const limit = screen.getByRole('textbox', { name: 'projectSettings.automation.autoStartLimit' });
    for (const bad of ['0', '21', 'x', '']) {
        fireEvent.change(limit, { target: { value: bad } });
        expect(save(), bad).toBeDisabled();
        expect(screen.getByText('projectSettings.automation.autoStartLimitInvalid:20'), bad).toBeTruthy();
    }
});

it('turning auto-start off saves 0', async () => {
    open({ ...project, auto_start_per_day: 2 });
    fireEvent.click(autoStart());
    fireEvent.click(save());
    await patched({ auto_start_per_day: 0 });
});

it('saves both auto-answer settings and the decision expiry', async () => {
    open();
    pick('projectSettings.automation.coordinatorAnswer', 'autoAnswer.delay');
    pick('projectSettings.automation.threadAnswer', 'autoAnswer.off');
    fireEvent.change(screen.getByRole('textbox', { name: 'projectSettings.decisionExpiry' }), { target: { value: '24' } });
    fireEvent.click(save());
    await patched({ coordinator_auto_answer: 'delay', thread_auto_answer: 'off', decision_expiry_hours: 24 });
});

it('keeps a custom wait the composer set as a choice', () => {
    open({ ...project, coordinator_auto_answer: 'delay:7' });
    expect(screen.getByRole('combobox', { name: 'projectSettings.automation.coordinatorAnswer' })).toHaveTextContent('projectSettings.automation.afterMinutes:7');
});
