import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Project, Thread } from '../../client';
import { CoordinatorStatus } from './CoordinatorStatus';

const get = vi.hoisted(() => vi.fn(async (path: string) => ({ response: new Response(), data: path.endsWith('/files')
    ? { files: Array.from({ length: 6 }, (_, i) => ({ event_id: String(i), thread_id: 'main', main: true, name: `report${i}.txt`, path: `uploads/${i}`, size: 12, created_at: new Date().toISOString() })) }
    : { schedules: [{ id: 's', cron: '0 9 * * *', timezone: 'UTC', prompt: 'Review changes', enabled: true, next_run_at: '2027-01-01T09:00:00Z' }] } })));
vi.mock('../../client', async (actual) => ({ ...await actual<typeof import('../../client')>(), api: { GET: get } }));
vi.mock('../../hooks/projectListStore', () => ({ subscribeProjectList: () => () => undefined }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key, i18n: { language: 'en' } }) }));

afterEach(() => {
    cleanup();
    localStorage.clear();
});

const project = { id: 'p', name: 'Pay', coordinator_model: 'sonnet', coordinator_effort: 'high' } as Project;
const coordinator = (o: Partial<Thread> = {}): Thread => ({
    id: 'main', status: 'idle', turns: 4, input_tokens: 90000, output_tokens: 6000, cache_read_tokens: 72000, cache_write_tokens: 3000,
    context_tokens: 57500, context_window: 200000, last_turn_ms: 4200, last_turn_at: new Date().toISOString(), reported_model: 'sonnet-4', session_id: '1c9d5e7a-0000-4000-8000-000000000000', ...o,
} as Thread);
const props = { project, queued: 0 };
const strip = () => screen.getByRole('region', { name: 'rail.coordinatorStatus' });
const open = () => fireEvent.click(screen.getByRole('button', { name: 'rail.coordinatorStatusShow' }));
describe('CoordinatorStatus', () => {
    it('loads only coordinator files and project schedules behind the panel, with independent remembered folds', async () => {
        get.mockClear();
        const view = <CoordinatorStatus {...props} coordinator={coordinator()} />;
        render(view);
        expect(get).not.toHaveBeenCalled();
        open();
        const files = await screen.findByRole('button', { name: /sentFiles.sentTitle.*sentFiles.count/ });
        const schedules = await screen.findByRole('button', { name: /scheduleTitle.*scheduleCount/ });
        expect(get).toHaveBeenCalledWith('/api/v1/projects/threads/{id}/files', expect.objectContaining({ params: { path: { id: 'main' } } }));
        expect(get).toHaveBeenCalledWith('/api/v1/projects/{id}/schedules', expect.objectContaining({ params: { path: { id: 'p' } } }));
        expect(files).toHaveAttribute('aria-expanded', 'false');
        expect(schedules).toHaveAttribute('aria-expanded', 'false');
        fireEvent.click(files);
        expect(screen.getAllByTestId('file-name')).toHaveLength(5);
        fireEvent.click(screen.getByText('rail.showAll'));
        expect(screen.getAllByTestId('file-name')).toHaveLength(6);
        cleanup();
        render(view);
        expect(await screen.findByRole('button', { name: /sentFiles.sentTitle/ })).toHaveAttribute('aria-expanded', 'true');
        fireEvent.click(screen.getByRole('button', { name: /scheduleTitle/ }));
        expect(await screen.findByText('Review changes')).toBeVisible();
        fireEvent.click(screen.getByLabelText('projectSettings.scheduleDelete'));
        expect(await screen.findByText('projectSettings.scheduleDeleteTitle')).toBeVisible();
    });

    it('is one line while folded: the context fill, the turns, the model, the session and the usage', () => {
        render(<CoordinatorStatus {...props} coordinator={coordinator({ status: 'working' })} />);
        const line = strip();
        // The run state is already in the composer and the thread list; the
        // line starts with facts and leaves no placeholder where it was.
        expect(within(line).queryByText(/^thread\.status\./)).not.toBeInTheDocument();
        expect(within(line).getByText('29%')).toBeInTheDocument();
        expect(within(line).getByText('4')).toBeInTheDocument();
        expect(within(line).getByText('sonnet')).toBeInTheDocument();
        expect(within(line).getByText('1c9d5e7a')).toBeInTheDocument();
        expect(within(line).getByText('96k')).toBeInTheDocument();
        // The cards wait behind the fold.
        expect(screen.queryByRole('region', { name: 'rail.status' })).not.toBeInTheDocument();
    });

    it('opens into the Status card (without the run state) and the usage details, and remembers the fold per browser', () => {
        render(<CoordinatorStatus {...props} coordinator={coordinator({ status: 'working' })} queued={2} />);
        open();
        expect(localStorage.getItem('tingly-project.coordinator.status')).toBe('1');
        const status = screen.getByRole('region', { name: 'rail.status' });
        expect(within(status).queryByText('rail.state')).not.toBeInTheDocument();
        expect(within(status).queryByText(/^thread\.status\./)).not.toBeInTheDocument();
        expect(within(status).getByText('57.5k / 200k · 29%')).toBeInTheDocument();
        expect(within(status).getByRole('progressbar', { name: 'rail.context' })).toHaveAttribute('aria-valuenow', '29');
        expect(within(status).getByText('4.2s')).toBeInTheDocument();
        expect(within(status).getByText('2')).toBeInTheDocument();
        expect(within(screen.getByRole('region', { name: 'rail.usage' })).getByText('90k / 6k')).toBeInTheDocument();
        // A fresh mount reads the fold back.
        cleanup();
        render(<CoordinatorStatus {...props} coordinator={coordinator()} />);
        expect(screen.getByRole('region', { name: 'rail.status' })).toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', { name: 'rail.coordinatorStatusHide' }));
        expect(localStorage.getItem('tingly-project.coordinator.status')).toBe('0');
    });

    it('does not repeat the run state, and hides an empty queue', () => {
        render(<CoordinatorStatus {...props} coordinator={coordinator({ status: 'waiting' })} />);
        expect(within(strip()).queryByText(/^thread\.status\./)).not.toBeInTheDocument();
        open();
        expect(within(screen.getByRole('region', { name: 'rail.status' })).queryByText('rail.state')).not.toBeInTheDocument();
        expect(screen.queryByText('rail.queued')).not.toBeInTheDocument();
    });

    it('carries model and session on the line, and opens the Status and Usage cards', () => {
        render(<CoordinatorStatus {...props} coordinator={coordinator()} />);
        expect(within(strip()).getByText('sonnet')).toBeInTheDocument();
        expect(within(strip()).getByText('1c9d5e7a')).toBeInTheDocument();
        open();
        // The model card and the host's quota card are gone: the composer and
        // the line already have them. The Status card is back, minus the run
        // state the composer already shows.
        expect(screen.queryByRole('region', { name: 'rail.model' })).not.toBeInTheDocument();
        const status = screen.getByRole('region', { name: 'rail.status' });
        expect(within(status).queryByText('rail.state')).not.toBeInTheDocument();
        expect(within(status).getByText('57.5k / 200k · 29%')).toBeInTheDocument();
        expect(within(status).getByText('rail.lastModel')).toBeInTheDocument();
        expect(within(status).getByText('sonnet-4')).toBeInTheDocument();
        const usage = screen.getByRole('region', { name: 'rail.usage' });
        expect(within(usage).getByText('90k / 6k')).toBeInTheDocument();
        expect(within(usage).getByText('72k / 3k')).toBeInTheDocument();
        expect(within(usage).getByText('80%')).toBeInTheDocument();
    });

    it('does not repeat the reported model when it is the one already on the line', () => {
        render(<CoordinatorStatus {...props} project={{ ...project, coordinator_model: '' }} coordinator={coordinator()} />);
        expect(within(strip()).getByText('sonnet-4')).toBeInTheDocument();
        open();
        expect(within(screen.getByRole('region', { name: 'rail.status' })).queryByText('rail.lastModel')).not.toBeInTheDocument();
    });

    it('still renders before the first turn, with nothing to count yet', () => {
        render(<CoordinatorStatus {...props} coordinator={coordinator({ turns: 0, input_tokens: 0, output_tokens: 0, context_tokens: 0, last_turn_ms: 0, last_turn_at: undefined, reported_model: undefined, session_id: undefined })} />);
        expect(strip()).toBeInTheDocument();
        expect(within(strip()).queryByText(/^thread\.status\./)).not.toBeInTheDocument();
        expect(within(strip()).queryByText('rail.usage')).not.toBeInTheDocument();
        open();
        expect(screen.getByText('rail.contextEmpty')).toBeInTheDocument();
        expect(screen.queryByRole('region', { name: 'rail.usage' })).not.toBeInTheDocument();
    });

    it('shows nothing until the coordinator is known', () => {
        render(<CoordinatorStatus {...props} />);
        expect(screen.queryByRole('region', { name: 'rail.coordinatorStatus' })).not.toBeInTheDocument();
    });
});
