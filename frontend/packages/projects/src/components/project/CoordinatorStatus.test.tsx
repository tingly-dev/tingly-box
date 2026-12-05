import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Project, Thread, ThreadEvent } from '../../client';
import { CoordinatorStatus } from './CoordinatorStatus';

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
const props = {
    project, queued: 0,
    threads: new Map<string, Thread>(),
    onChooseDecision: vi.fn(async () => {}),
    onOpenThread: vi.fn(),
    onShowDecision: vi.fn(),
};
const strip = () => screen.getByRole('region', { name: 'rail.coordinatorStatus' });
const open = () => fireEvent.click(screen.getByRole('button', { name: 'rail.coordinatorStatusShow' }));
/** A decision event as ProjectPage derives it from the transcript. */
const decision = (over: { id?: string } & Record<string, unknown> = {}): ThreadEvent => {
    const { id = 'd1', ...payload } = over;
    return {
        id, kind: 'decision', content: '', created_at: '', updated_at: '',
        payload: JSON.stringify({ question: 'Merge?', options: [{ label: 'Merge main and push' }, { label: "I'll handle it" }], recommended: 0, ...payload }),
    } as ThreadEvent;
};

describe('CoordinatorStatus', () => {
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

    it('shows the waiting count on the folded line as one more fact, and keeps the cards behind the fold', () => {
        render(<CoordinatorStatus {...props} coordinator={coordinator()} decisions={[decision({ id: 'd1' })]} />);
        const segment = screen.getByTestId('decision-status');
        // Part of the line, not a separate control: the row itself opens.
        expect(segment.tagName).toBe('SPAN');
        expect(within(segment).getByText('conversation.decisionPending')).toBeInTheDocument();
        expect(within(segment).getByTestId('decision-count')).toHaveTextContent('1');
        expect(screen.getByTestId('decision-separator')).toBeInTheDocument();
        expect(screen.queryByTestId('decision-card')).not.toBeInTheDocument();
    });

    it('renders the full waiting cards in the status expansion, answering through the same handler', () => {
        const onChooseDecision = vi.fn(async () => {});
        const onShowDecision = vi.fn();
        const onOpenThread = vi.fn();
        render(<CoordinatorStatus {...props} coordinator={coordinator()} onChooseDecision={onChooseDecision} onShowDecision={onShowDecision} onOpenThread={onOpenThread}
            decisions={[
                decision({ id: 'd1', question: 'Merge the PR?', context: 'The PR has conflicts.', thread_id: 't1', thread_seq: 12, thread_title: 'Fix login', number: 2728, link_kind: 'pr' }),
                decision({ id: 'd2', question: 'Pick a phase' }),
            ]} />);
        open();
        expect(screen.getByText('conversation.decisionInbox')).toBeInTheDocument();
        const cards = screen.getAllByTestId('decision-card');
        expect(cards).toHaveLength(2);
        const first = within(cards[0]);
        expect(first.getByText('Merge the PR?')).toBeInTheDocument();
        expect(first.getByText('The PR has conflicts.')).toBeInTheDocument();
        expect(first.getByText('#12 Fix login')).toBeInTheDocument();
        expect(first.getByText('conversation.decisionPR')).toBeInTheDocument();
        fireEvent.click(first.getAllByRole('button', { name: 'conversation.choose' })[0]);
        expect(onChooseDecision).toHaveBeenCalledWith('d1', 0);
        fireEvent.click(first.getByRole('button', { name: 'conversation.showInConversation' }));
        expect(onShowDecision).toHaveBeenCalledWith('d1');
        fireEvent.click(first.getByRole('button', { name: '#12 Fix login' }));
        expect(onOpenThread).toHaveBeenCalledWith('t1');
        expect(within(cards[1]).getByText('Pick a phase')).toBeInTheDocument();
    });

    it('closes one card from its menu, and every card but the newest after a confirmation', async () => {
        const onDismissDecisions = vi.fn(async () => {});
        render(<CoordinatorStatus {...props} coordinator={coordinator()} onDismissDecisions={onDismissDecisions}
            decisions={[decision({ id: 'new', question: 'Newest?' }), decision({ id: 'mid', question: 'Middle?' }), decision({ id: 'old', question: 'Oldest?' })]} />);
        open();
        const cards = screen.getAllByTestId('decision-card');
        expect(cards.map((c) => c.getAttribute('data-event-id'))).toEqual(['new', 'mid', 'old']); // listed as given: newest first

        fireEvent.click(within(cards[1]).getByRole('button', { name: 'conversation.decisionCloseMenu' }));
        fireEvent.click(await screen.findByRole('menuitem', { name: 'conversation.decisionMarkHandled' }));
        expect(onDismissDecisions).toHaveBeenCalledWith(['mid'], 'handled');

        fireEvent.click(screen.getByRole('button', { name: 'conversation.decisionDismissOlder' }));
        const dialog = await screen.findByRole('dialog');
        expect(within(dialog).getByText('conversation.decisionDismissOlderConfirm')).toBeInTheDocument();
        fireEvent.click(within(dialog).getByRole('button', { name: 'conversation.decisionDismissOlder' }));
        expect(onDismissDecisions).toHaveBeenLastCalledWith(['mid', 'old'], 'dismissed');
    });

    it('offers no "dismiss older" with a single card', () => {
        render(<CoordinatorStatus {...props} coordinator={coordinator()} onDismissDecisions={vi.fn(async () => {})} decisions={[decision({ id: 'd1' })]} />);
        open();
        expect(screen.queryByRole('button', { name: 'conversation.decisionDismissOlder' })).not.toBeInTheDocument();
        expect(screen.getByRole('button', { name: 'conversation.decisionCloseMenu' })).toBeInTheDocument();
    });

    it('disables choosing while the conversation cannot take an answer', () => {
        render(<CoordinatorStatus {...props} coordinator={coordinator()} disabled decisions={[decision({ id: 'd1' })]} />);
        open();
        for (const b of within(screen.getByTestId('decision-card')).getAllByRole('button', { name: 'conversation.choose' })) expect(b).toBeDisabled();
    });

    it('shows no decision segment and no card when nothing waits', () => {
        render(<CoordinatorStatus {...props} coordinator={coordinator()} decisions={[]} />);
        expect(screen.queryByTestId('decision-status')).not.toBeInTheDocument();
        expect(screen.queryByTestId('decision-separator')).not.toBeInTheDocument();
        open();
        expect(screen.queryByText('conversation.decisionInbox')).not.toBeInTheDocument();
        expect(screen.queryByTestId('decision-card')).not.toBeInTheDocument();
    });

    it('has no separator when no fact precedes the decision segment', () => {
        render(<CoordinatorStatus {...props} project={{ ...project, coordinator_model: '' }} coordinator={coordinator({ turns: 0, input_tokens: 0, output_tokens: 0, context_tokens: 0, context_window: 0, reported_model: undefined, session_id: undefined })}
            decisions={[decision({ id: 'd1' })]} />);
        expect(screen.getByTestId('decision-status')).toBeInTheDocument();
        expect(screen.queryByTestId('decision-separator')).not.toBeInTheDocument();
    });
});
