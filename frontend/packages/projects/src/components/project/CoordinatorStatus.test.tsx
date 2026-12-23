import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Project, Thread } from '../../client';
import { CoordinatorStatus } from './CoordinatorStatus';

const get = vi.hoisted(() => vi.fn());
vi.mock('../../client', async (actual) => ({ ...await actual<typeof import('../../client')>(), api: { GET: get } }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string, o?: Record<string, string>) => (o ? `${key}: ${Object.values(o).join(', ')}` : key), i18n: { language: 'en' } }) }));
const phone = vi.hoisted(() => ({ on: false }));
vi.mock('@tingly/ui/hooks/usePhoneShell', () => ({ usePhoneShell: () => phone.on }));

afterEach(() => {
    cleanup();
    localStorage.clear();
    phone.on = false;
    vi.clearAllMocks();
    vi.restoreAllMocks();
});

const project = { id: 'p', name: 'Pay', coordinator_model: 'sonnet', coordinator_effort: 'high', thread_model: 'claude-haiku-4-5' } as Project;
const THREADS = 'strip.threadModel: claude-haiku-4-5 strip.threadDefaultsOpen';
const coordinator = (o: Partial<Thread> = {}): Thread => ({
    id: 'main', status: 'idle', turns: 4, input_tokens: 90000, output_tokens: 6000, cache_read_tokens: 72000, cache_write_tokens: 3000,
    context_tokens: 57500, context_window: 200000, last_turn_ms: 4200, last_turn_at: new Date().toISOString(), reported_model: 'sonnet-4', session_id: '1c9d5e7a-0000-4000-8000-000000000000', ...o,
} as Thread);
const props = () => ({ project, queued: 0, onFiles: vi.fn(), onSchedules: vi.fn(), onSettings: vi.fn(), trailing: <button>Detail controls</button> });
const coordinatorPill = () => screen.getByRole('button', { name: /^thread\.backCoordinator/ });

describe('CoordinatorStatus', () => {
    it('is one row of text pills beside the row controls: the coordinator with its context, the threads\' model, files, schedules and the settings gear', () => {
        render(<CoordinatorStatus {...props()} coordinator={coordinator({ status: 'working' })} />);
        const row = screen.getByTestId('composer-strip');
        expect(within(row).getByRole('button', { name: 'thread.backCoordinator 29%' })).toHaveAttribute('aria-expanded', 'false');
        for (const name of [THREADS, 'sentFiles.title', 'projectSettings.scheduleTitle', 'projectSettings.title']) {
            expect(within(row).getByRole('button', { name })).toHaveAttribute('aria-haspopup', 'dialog');
        }
        // In this order: the threads' model right after the coordinator, so it is the last to fold into ⋯.
        expect(within(row).getAllByRole('button').map((b) => b.getAttribute('aria-label') ?? b.textContent).slice(0, 5))
            .toEqual(['thread.backCoordinator 29%', THREADS, 'sentFiles.title', 'projectSettings.scheduleTitle', 'projectSettings.title']);
        // Only the gear carries an icon.
        expect(within(row).getAllByRole('button').filter((b) => b.querySelector('svg')).map((b) => b.getAttribute('aria-label'))).toEqual(['projectSettings.title']);
        // The thread pill says it is the threads' model, short; the full id is in its name.
        expect(within(row).getByRole('button', { name: THREADS })).toHaveTextContent(/^strip\.threads ·haiku-4-5$/);
        expect(within(row).getByRole('button', { name: 'Detail controls' })).toBeInTheDocument();
        expect(within(row).queryByText(/^thread\.status\./)).not.toBeInTheDocument();
        // The pills read nothing: files and schedules are listed where they open.
        expect(get).not.toHaveBeenCalled();
    });

    it('hands files, schedules, the threads\' model and the gear to the project dialogs', () => {
        const p = props();
        render(<CoordinatorStatus {...p} coordinator={coordinator()} />);
        fireEvent.click(screen.getByRole('button', { name: 'sentFiles.title' }));
        fireEvent.click(screen.getByRole('button', { name: 'projectSettings.scheduleTitle' }));
        fireEvent.click(screen.getByRole('button', { name: THREADS }));
        fireEvent.click(screen.getByRole('button', { name: 'projectSettings.title' }));
        expect(p.onFiles).toHaveBeenCalledOnce();
        expect(p.onSchedules).toHaveBeenCalledOnce();
        // Both open the Basic page, where the thread defaults are.
        expect(p.onSettings).toHaveBeenCalledTimes(2);
    });

    it('shortens a long id to its telling part, names the profile in the title, and says default without a thread model', () => {
        // A long provider-prefixed, dated id keeps its family, version and suffix in the pill; the full id is in the title.
        const long = render(<CoordinatorStatus {...props()} project={{ ...project, thread_model: 'anthropic/claude-sonnet-4-5-20250929-custom' }} coordinator={coordinator()} />);
        expect(screen.getByRole('button', { name: /^strip\.threadModel: anthropic\/claude-sonnet-4-5-20250929-custom / })).toHaveTextContent(/·sonnet-4-5-custom$/);
        long.unmount();
        render(<CoordinatorStatus {...props()} project={{ ...project, thread_profile: 'work' }} coordinator={coordinator()} />);
        expect(screen.getByRole('button', { name: 'strip.threadModel: claude-haiku-4-5 strip.threadProfile: work strip.threadDefaultsOpen' })).toHaveTextContent(/haiku-4-5$/);
        cleanup();
        render(<CoordinatorStatus {...props()} project={{ ...project, thread_model: '' }} coordinator={coordinator()} />);
        expect(screen.getByRole('button', { name: 'strip.threadModel: projectDefaults.connectionModel strip.threadDefaultsOpen' })).toHaveTextContent('strip.threadModelAuto');
    });

    it('opens the coordinator status and usage in a popup from its pill', () => {
        render(<CoordinatorStatus {...props()} coordinator={coordinator({ status: 'working' })} queued={2} />);
        expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
        fireEvent.click(coordinatorPill());
        const popup = screen.getByRole('dialog', { name: 'rail.coordinatorStatus' });
        const status = within(popup).getByRole('region', { name: 'rail.status' });
        expect(within(status).queryByText('rail.state')).not.toBeInTheDocument();
        expect(within(status).getByText('sonnet')).toBeInTheDocument();
        expect(within(status).getByText('57.5k / 200k · 29%')).toBeInTheDocument();
        expect(within(status).getByRole('progressbar', { name: 'rail.context' })).toHaveAttribute('aria-valuenow', '29');
        expect(within(status).getByText('4.2s')).toBeInTheDocument();
        expect(within(status).getByText('2')).toBeInTheDocument();
        expect(within(status).getByText('rail.lastModel')).toBeInTheDocument();
        expect(within(status).getByText('1c9d5e7a')).toBeInTheDocument();
        const usage = within(popup).getByRole('region', { name: 'rail.usage' });
        expect(within(usage).getByText('96k')).toBeInTheDocument();
        expect(within(usage).getByText('90k / 6k')).toBeInTheDocument();
        expect(within(usage).getByText('80%')).toBeInTheDocument();
    });

    it('does not repeat the reported model when it is the one in use, and hides an empty queue', () => {
        render(<CoordinatorStatus {...props()} project={{ ...project, coordinator_model: '' }} coordinator={coordinator()} />);
        fireEvent.click(coordinatorPill());
        const status = screen.getByRole('region', { name: 'rail.status' });
        expect(within(status).queryByText('rail.lastModel')).not.toBeInTheDocument();
        expect(within(status).queryByText('rail.queued')).not.toBeInTheDocument();
    });

    it('still renders before the first turn, with nothing to count yet', () => {
        render(<CoordinatorStatus {...props()} coordinator={coordinator({ turns: 0, input_tokens: 0, output_tokens: 0, context_tokens: 0, last_turn_ms: 0, last_turn_at: undefined, reported_model: undefined, session_id: undefined })} />);
        expect(screen.getByRole('button', { name: 'thread.backCoordinator' })).toBeInTheDocument();
        fireEvent.click(coordinatorPill());
        expect(screen.getByText('rail.contextEmpty')).toBeInTheDocument();
        expect(screen.queryByRole('region', { name: 'rail.usage' })).not.toBeInTheDocument();
    });

    it('folds the row controls into a ⋯ pill after the others where they do not fit (a phone), and opens the status in a sheet on a phone', () => {
        phone.on = true;
        // jsdom has no layout: a phone-wide row, 60 px pills and 220 px of controls.
        vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockImplementation(function (this: HTMLElement) {
            return this.dataset.testid === 'composer-strip' ? 360 : 0;
        });
        vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
            const width = this.dataset.measure === 'controls' ? 220 : this.dataset.measure ? 60 : 0;
            return { width, height: 22, x: 0, y: 0, top: 0, left: 0, right: width, bottom: 22, toJSON: () => ({}) } as DOMRect;
        });
        render(<CoordinatorStatus {...props()} coordinator={coordinator()} />);
        const row = screen.getByTestId('composer-strip');
        expect(within(row).queryByRole('button', { name: 'Detail controls' })).not.toBeInTheDocument();
        const buttons = within(row).getAllByRole('button');
        expect(buttons.at(-1)).toHaveAccessibleName('composer.more');
        fireEvent.click(buttons.at(-1)!);
        expect(screen.getByRole('button', { name: 'Detail controls' })).toBeInTheDocument();
        fireEvent.keyDown(screen.getByRole('presentation'), { key: 'Escape' });
        fireEvent.click(coordinatorPill());
        expect(within(screen.getByRole('dialog', { name: 'rail.coordinatorStatus' })).getByRole('region', { name: 'rail.status' })).toBeInTheDocument();
    });

    it('keeps the row before the coordinator is known, without its pill', () => {
        render(<CoordinatorStatus {...props()} />);
        expect(screen.getByRole('button', { name: 'Detail controls' })).toBeInTheDocument();
        expect(screen.getByRole('button', { name: 'sentFiles.title' })).toBeInTheDocument();
        expect(screen.queryByRole('button', { name: /^thread\.backCoordinator/ })).not.toBeInTheDocument();
    });
});
