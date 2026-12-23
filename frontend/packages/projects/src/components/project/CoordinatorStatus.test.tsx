import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Project, Thread } from '../../client';
import { CoordinatorStatus } from './CoordinatorStatus';

const get = vi.hoisted(() => vi.fn());
vi.mock('../../client', async (actual) => ({ ...await actual<typeof import('../../client')>(), api: { GET: get } }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key, i18n: { language: 'en' } }) }));
const phone = vi.hoisted(() => ({ on: false }));
vi.mock('@tingly/ui/hooks/usePhoneShell', () => ({ usePhoneShell: () => phone.on }));

afterEach(() => {
    cleanup();
    localStorage.clear();
    phone.on = false;
    vi.clearAllMocks();
});

const project = { id: 'p', name: 'Pay', coordinator_model: 'sonnet', coordinator_effort: 'high' } as Project;
const coordinator = (o: Partial<Thread> = {}): Thread => ({
    id: 'main', status: 'idle', turns: 4, input_tokens: 90000, output_tokens: 6000, cache_read_tokens: 72000, cache_write_tokens: 3000,
    context_tokens: 57500, context_window: 200000, last_turn_ms: 4200, last_turn_at: new Date().toISOString(), reported_model: 'sonnet-4', session_id: '1c9d5e7a-0000-4000-8000-000000000000', ...o,
} as Thread);
const props = () => ({ project, queued: 0, onFiles: vi.fn(), onSchedules: vi.fn(), onSettings: vi.fn(), trailing: <button>Detail controls</button> });
const contextPill = () => screen.getByRole('button', { name: /^rail\.context / });

describe('CoordinatorStatus', () => {
    it('is one row of pills beside the row controls: context, sent files, schedules and the settings gear', () => {
        render(<CoordinatorStatus {...props()} coordinator={coordinator({ status: 'working' })} />);
        const row = screen.getByTestId('composer-strip');
        expect(row).toHaveAttribute('data-shape', 'pills');
        expect(within(row).getByRole('button', { name: 'rail.context 29%' })).toHaveAttribute('aria-expanded', 'false');
        for (const name of ['sentFiles.sentTitle', 'projectSettings.scheduleTitle', 'projectSettings.title']) {
            expect(within(row).getByRole('button', { name })).toHaveAttribute('aria-haspopup', 'dialog');
        }
        expect(within(row).getByRole('button', { name: 'Detail controls' })).toBeInTheDocument();
        // No run state, turns, model or session on the row: the composer and the details have them.
        expect(within(row).queryByText(/^thread\.status\./)).not.toBeInTheDocument();
        expect(within(row).queryByText('sonnet')).not.toBeInTheDocument();
        expect(within(row).queryByText('1c9d5e7a')).not.toBeInTheDocument();
        // The pills read nothing: files and schedules are listed where they open.
        expect(get).not.toHaveBeenCalled();
    });

    it('hands files, schedules and the gear to the project dialogs', () => {
        const p = props();
        render(<CoordinatorStatus {...p} coordinator={coordinator()} />);
        fireEvent.click(screen.getByRole('button', { name: 'sentFiles.sentTitle' }));
        fireEvent.click(screen.getByRole('button', { name: 'projectSettings.scheduleTitle' }));
        fireEvent.click(screen.getByRole('button', { name: 'projectSettings.title' }));
        expect(p.onFiles).toHaveBeenCalledOnce();
        expect(p.onSchedules).toHaveBeenCalledOnce();
        expect(p.onSettings).toHaveBeenCalledOnce();
    });

    it('opens Status and Usage under the row from the context pill, and remembers it per browser', () => {
        render(<CoordinatorStatus {...props()} coordinator={coordinator({ status: 'working' })} queued={2} />);
        expect(screen.queryByRole('region', { name: 'rail.status' })).not.toBeInTheDocument();
        fireEvent.click(contextPill());
        expect(contextPill()).toHaveAttribute('aria-expanded', 'true');
        expect(localStorage.getItem('tingly-project.coordinator.status')).toBe('1');
        const status = screen.getByRole('region', { name: 'rail.status' });
        expect(within(status).queryByText('rail.state')).not.toBeInTheDocument();
        expect(within(status).getByText('57.5k / 200k · 29%')).toBeInTheDocument();
        expect(within(status).getByRole('progressbar', { name: 'rail.context' })).toHaveAttribute('aria-valuenow', '29');
        expect(within(status).getByText('4.2s')).toBeInTheDocument();
        expect(within(status).getByText('2')).toBeInTheDocument();
        expect(within(status).getByText('rail.lastModel')).toBeInTheDocument();
        expect(within(status).getByText('1c9d5e7a')).toBeInTheDocument();
        const usage = screen.getByRole('region', { name: 'rail.usage' });
        expect(within(usage).getByText('96k')).toBeInTheDocument();
        expect(within(usage).getByText('90k / 6k')).toBeInTheDocument();
        expect(within(usage).getByText('80%')).toBeInTheDocument();
        // A fresh mount reads the fold back.
        cleanup();
        render(<CoordinatorStatus {...props()} coordinator={coordinator()} />);
        expect(screen.getByRole('region', { name: 'rail.status' })).toBeInTheDocument();
        fireEvent.click(contextPill());
        expect(screen.queryByRole('region', { name: 'rail.status' })).not.toBeInTheDocument();
        expect(localStorage.getItem('tingly-project.coordinator.status')).toBe('0');
    });

    it('does not repeat the reported model when it is the one in use, and hides an empty queue', () => {
        render(<CoordinatorStatus {...props()} project={{ ...project, coordinator_model: '' }} coordinator={coordinator()} />);
        fireEvent.click(contextPill());
        const status = screen.getByRole('region', { name: 'rail.status' });
        expect(within(status).queryByText('rail.lastModel')).not.toBeInTheDocument();
        expect(within(status).queryByText('rail.queued')).not.toBeInTheDocument();
    });

    it('still renders before the first turn, with nothing to count yet', () => {
        render(<CoordinatorStatus {...props()} coordinator={coordinator({ turns: 0, input_tokens: 0, output_tokens: 0, context_tokens: 0, last_turn_ms: 0, last_turn_at: undefined, reported_model: undefined, session_id: undefined })} />);
        expect(screen.getByRole('button', { name: 'rail.context rail.contextEmpty' })).toBeInTheDocument();
        fireEvent.click(contextPill());
        expect(screen.getByText('rail.contextEmpty')).toBeInTheDocument();
        expect(screen.queryByRole('region', { name: 'rail.usage' })).not.toBeInTheDocument();
    });

    it('opens the details in a sheet on a phone, and never remembers it there', () => {
        phone.on = true;
        localStorage.setItem('tingly-project.coordinator.status', '1');
        render(<CoordinatorStatus {...props()} coordinator={coordinator()} />);
        expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
        fireEvent.click(contextPill());
        const sheet = screen.getByRole('dialog', { name: 'rail.coordinatorStatus' });
        expect(within(sheet).getByRole('region', { name: 'rail.status' })).toBeInTheDocument();
        expect(localStorage.getItem('tingly-project.coordinator.status')).toBe('1');
    });

    it('keeps the row controls before the coordinator is known', () => {
        render(<CoordinatorStatus {...props()} />);
        expect(screen.getByRole('button', { name: 'Detail controls' })).toBeInTheDocument();
        expect(screen.queryByRole('button', { name: /^rail\.context/ })).not.toBeInTheDocument();
    });
});
