import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { MemoryRouter } from 'react-router-dom';
import { ProjectSettingsDialog } from './ProjectSettingsDialog';
import { ProjectsHostProvider } from '../../../host/ProjectsHost';

const m = vi.hoisted(() => ({ get: vi.fn(), patch: vi.fn() }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string, o?: { max?: number; minutes?: number }) => (o?.max != null ? `${key}:${o.max}` : o?.minutes != null ? `${key}:${o.minutes}` : key), i18n: { language: 'en' } }) }));
vi.mock('../../../client', async (actual) => ({ ...await actual<typeof import('../../../client')>(), api: { GET: m.get, PATCH: m.patch } }));
vi.mock('../../../hooks/useModels', () => ({ useModels: () => ({ models: [] }) }));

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

it('is on the Automation tab and everything is off for a new project', () => {
    open();
    expect(screen.getByRole('tab', { name: 'projectSettings.tabAutomation' })).toHaveAttribute('aria-selected', 'true');
    expect(autoStart().checked).toBe(false);
    expect(screen.getByRole('combobox', { name: 'projectSettings.automation.coordinatorAnswer' })).toHaveTextContent('autoAnswer.off');
    expect(screen.getByRole('combobox', { name: 'projectSettings.automation.threadAnswer' })).toHaveTextContent('projectSettings.automation.threadDefault');
    expect((screen.getByRole('textbox', { name: 'projectSettings.decisionExpiry' }) as HTMLInputElement).value).toBe('0');
    expect(save()).toBeDisabled();
});

it('auto-start is the switch alone, explained behind its info icon, and saves', async () => {
    open();
    expect(screen.getByRole('button', { name: 'projectSettings.automation.autoStartHelp' })).toBeInTheDocument();
    fireEvent.click(autoStart());
    expect(screen.queryByRole('textbox', { name: /autoStartLimit/ })).not.toBeInTheDocument();
    fireEvent.click(save());
    await patched({ auto_start_requests: true });
});

it('turning auto-start off saves it off', async () => {
    open({ ...project, auto_start_requests: true });
    expect(autoStart().checked).toBe(true);
    fireEvent.click(autoStart());
    fireEvent.click(save());
    await patched({ auto_start_requests: false });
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

const suggest = () => screen.getByRole('switch', { name: 'projectSettings.automation.suggestNext' }) as HTMLInputElement;

it('next-prompt suggestions are off for a new project, and the switch saves them on', async () => {
    open();
    expect(suggest().checked).toBe(false);
    expect(screen.getByRole('button', { name: 'projectSettings.automation.suggestNextHelp' })).toBeInTheDocument();
    fireEvent.click(suggest());
    fireEvent.click(save());
    await patched({ prompt_suggestions: true });
});

it('turning suggestions off saves them off', async () => {
    open({ ...project, prompt_suggestions: true });
    expect(suggest().checked).toBe(true);
    fireEvent.click(suggest());
    fireEvent.click(save());
    await patched({ prompt_suggestions: false });
});

it('validates, discards and saves automation edits', async () => {
    open();
    const expiry = screen.getByRole('textbox', { name: 'projectSettings.decisionExpiry' });
    fireEvent.change(expiry, { target: { value: '-1' } });
    expect(save()).toBeDisabled();
    fireEvent.click(screen.getByRole('button', { name: 'projectSettings.discard' }));
    expect(expiry).toHaveValue('0');
    fireEvent.change(expiry, { target: { value: '12' } });
    fireEvent.click(save());
    await patched({ decision_expiry_hours: 12 });
    expect(m.patch).toHaveBeenCalledTimes(1);
});

it('saves an automation edit and a notification switch together, under one save bar', async () => {
    open();
    fireEvent.click(autoStart());
    fireEvent.click(screen.getAllByRole('switch', { name: 'projectSettings.notifications.toggle' })[0]);
    expect(screen.getAllByRole('button', { name: 'common.save' })).toHaveLength(1);
    fireEvent.click(save());
    await patched({
        auto_start_requests: true,
        config: { notifications: expect.objectContaining({ coordinator: { browser: false, im: true } }) },
    });
    expect(m.patch).toHaveBeenCalledTimes(1);
});

it('leaving with only a notification switch changed counts as unsaved changes', () => {
    open();
    expect(save()).toBeDisabled();
    fireEvent.click(screen.getAllByRole('switch', { name: 'projectSettings.notifications.toggle' })[0]);
    expect(save()).not.toBeDisabled();
    fireEvent.click(screen.getByRole('button', { name: 'projectSettings.discard' }));
    expect(save()).toBeDisabled();
    expect(screen.getAllByRole('switch', { name: 'projectSettings.notifications.toggle' })[0]).toBeChecked();
});

it('lets a project reopen resolved threads without asking', async () => {
    const autoReopen = () => screen.getByRole('switch', { name: 'projectSettings.automation.autoReopen' }) as HTMLInputElement;
    open();
    expect(autoReopen().checked).toBe(false);
    expect(screen.getByRole('button', { name: 'projectSettings.automation.autoReopenHelp' })).toBeInTheDocument();
    fireEvent.click(autoReopen());
    fireEvent.click(save());
    await patched({ auto_reopen: true });

    open({ ...project, auto_reopen: true });
    expect(autoReopen().checked).toBe(true);
    fireEvent.click(autoReopen());
    fireEvent.click(save());
    await patched({ auto_reopen: false });
});
