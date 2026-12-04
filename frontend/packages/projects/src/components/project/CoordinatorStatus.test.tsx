import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Project, Thread } from '../../client';
import { CoordinatorStatus } from './CoordinatorStatus';
import type { PendingDecision } from './decision';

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
const decision = (o: Partial<PendingDecision>): PendingDecision => ({ id: 'd1', question: 'Merge?', about: '', ...o });

describe('CoordinatorStatus', () => {
    it('is one line while folded: the state, the context fill, the turns, the model and the usage', () => {
        render(<CoordinatorStatus {...props} coordinator={coordinator({ status: 'working' })} />);
        const line = strip();
        expect(within(line).getByText('thread.status.working')).toBeInTheDocument();
        expect(within(line).getByText('29%')).toBeInTheDocument();
        expect(within(line).getByText('4')).toBeInTheDocument();
        expect(within(line).getByText('sonnet')).toBeInTheDocument();
        expect(within(line).getByText('96k')).toBeInTheDocument();
        // The cards wait behind the fold.
        expect(screen.queryByRole('region', { name: 'rail.status' })).not.toBeInTheDocument();
    });

    it('opens into the same Status card a thread has, and remembers it per browser', () => {
        render(<CoordinatorStatus {...props} coordinator={coordinator({ status: 'working' })} queued={2} />);
        open();
        expect(localStorage.getItem('tingly-project.coordinator.status')).toBe('1');
        const status = screen.getByRole('region', { name: 'rail.status' });
        expect(within(status).getByText('57.5k / 200k · 29%')).toBeInTheDocument();
        expect(within(status).getByRole('progressbar', { name: 'rail.context' })).toHaveAttribute('aria-valuenow', '29');
        expect(within(status).getByText('4.2s')).toBeInTheDocument();
        expect(within(status).getByText('2')).toBeInTheDocument();
        // A fresh mount reads the fold back.
        cleanup();
        render(<CoordinatorStatus {...props} coordinator={coordinator()} />);
        expect(screen.getByRole('region', { name: 'rail.status' })).toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', { name: 'rail.coordinatorStatusHide' }));
        expect(localStorage.getItem('tingly-project.coordinator.status')).toBe('0');
    });

    it('shows a recovery decision as waiting on you, and hides an empty queue', () => {
        render(<CoordinatorStatus {...props} coordinator={coordinator({ status: 'waiting' })} />);
        expect(within(strip()).getByText('thread.status.waiting')).toBeInTheDocument();
        open();
        expect(screen.queryByText('rail.queued')).not.toBeInTheDocument();
    });

    it('carries its model and its usage with the cache hit rate', () => {
        render(<CoordinatorStatus {...props} coordinator={coordinator()} />);
        open();
        const model = screen.getByRole('region', { name: 'rail.model' });
        expect(within(model).getByText('sonnet')).toBeInTheDocument();
        expect(within(model).getByText('sonnet-4')).toBeInTheDocument();
        expect(within(model).getByText('1c9d5e7a')).toBeInTheDocument();
        const usage = screen.getByRole('region', { name: 'rail.usage' });
        expect(within(usage).getByText('90k / 6k')).toBeInTheDocument();
        expect(within(usage).getByText('72k / 3k')).toBeInTheDocument();
        expect(within(usage).getByText('80%')).toBeInTheDocument();
    });

    it('still renders before the first turn, with nothing to count yet', () => {
        render(<CoordinatorStatus {...props} coordinator={coordinator({ turns: 0, input_tokens: 0, output_tokens: 0, context_tokens: 0, last_turn_ms: 0, last_turn_at: undefined, reported_model: undefined, session_id: undefined })} />);
        expect(within(strip()).getByText('thread.status.idle')).toBeInTheDocument();
        expect(within(strip()).queryByText('rail.usage')).not.toBeInTheDocument();
        open();
        expect(screen.getByText('rail.contextEmpty')).toBeInTheDocument();
        expect(screen.queryByRole('region', { name: 'rail.usage' })).not.toBeInTheDocument();
    });

    it('shows nothing until the coordinator is known', () => {
        render(<CoordinatorStatus {...props} />);
        expect(screen.queryByRole('region', { name: 'rail.coordinatorStatus' })).not.toBeInTheDocument();
    });

    it("shows the host's extra cards after Usage", () => {
        render(<CoordinatorStatus {...props} coordinator={coordinator()} extra={<section aria-label="host card" />} />);
        open();
        const usage = screen.getByRole('region', { name: 'rail.usage' });
        expect(usage.compareDocumentPosition(screen.getByRole('region', { name: 'host card' })) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    });

    it('shows the waiting count on the folded line as one more fact, and keeps the cards behind the fold', () => {
        const onOpenDecision = vi.fn();
        render(<CoordinatorStatus {...props} coordinator={coordinator()} decisions={[decision({ id: 'd1' })]} onOpenDecision={onOpenDecision} />);
        const segment = screen.getByTestId('decision-status');
        // Part of the line, not a separate control: the row itself opens.
        expect(segment.tagName).toBe('SPAN');
        expect(within(segment).getByText('conversation.decisionPending')).toBeInTheDocument();
        expect(within(segment).getByTestId('decision-count')).toHaveTextContent('1');
        expect(screen.getByTestId('decision-separator')).toBeInTheDocument();
        expect(strip().contains(segment)).toBe(true);
        expect(screen.queryByRole('button', { name: 'conversation.decisionPending' })).not.toBeInTheDocument();
        expect(screen.queryByRole('region', { name: 'conversation.decisionInbox' })).not.toBeInTheDocument();
    });

    it('lists the waiting decisions in the status expansion, with source, recommended option and context', () => {
        const onOpenDecision = vi.fn();
        render(<CoordinatorStatus {...props} coordinator={coordinator()}
            decisions={[decision({ id: 'd1', question: 'Merge the PR?', about: '#12 Fix login · PR #2728', context: 'The PR has conflicts.', recommended: 'Merge main and push' }), decision({ id: 'd2', question: 'Pick a phase' })]}
            onOpenDecision={onOpenDecision} />);
        open();
        const card = screen.getByRole('region', { name: 'conversation.decisionInbox' });
        expect(within(card).getByText('Merge the PR?')).toBeInTheDocument();
        expect(within(card).getByText('#12 Fix login · PR #2728')).toBeInTheDocument();
        expect(within(card).getByText('The PR has conflicts.')).toBeInTheDocument();
        expect(within(card).getByText('conversation.recommended: Merge main and push')).toBeInTheDocument();
        expect(within(card).getByText('Pick a phase')).toBeInTheDocument();
        fireEvent.click(within(card).getByText('Pick a phase'));
        expect(onOpenDecision).toHaveBeenCalledWith('d2');
    });

    it('shows no decision segment and no expansion section when nothing waits', () => {
        render(<CoordinatorStatus {...props} coordinator={coordinator()} decisions={[]} />);
        expect(screen.queryByTestId('decision-status')).not.toBeInTheDocument();
        expect(screen.queryByTestId('decision-separator')).not.toBeInTheDocument();
        open();
        expect(screen.queryByRole('region', { name: 'conversation.decisionInbox' })).not.toBeInTheDocument();
    });

    it('has no separator when no fact precedes the decision segment', () => {
        render(<CoordinatorStatus {...props} project={{ ...project, coordinator_model: '' }} coordinator={coordinator({ turns: 0, input_tokens: 0, output_tokens: 0, context_tokens: 0, context_window: 0, reported_model: undefined })}
            decisions={[decision({ id: 'd1' })]} onOpenDecision={vi.fn()} />);
        expect(screen.getByTestId('decision-status')).toBeInTheDocument();
        expect(screen.queryByTestId('decision-separator')).not.toBeInTheDocument();
    });
});
