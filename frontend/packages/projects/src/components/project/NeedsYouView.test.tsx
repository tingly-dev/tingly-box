import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import type { ReactNode } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Project, Thread, ThreadEvent } from '../../client';
import { pendingRequestOf, ThreadRequestsProvider, type PendingRequest, type ThreadRequests } from '../../hooks/threadRequests';
import { NeedsYouView, needsYouCount } from './NeedsYouView';

vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key, i18n: { language: 'en' } }) }));

afterEach(() => {
    cleanup();
    localStorage.clear();
});

const project = { id: 'p', name: 'Pay', coordinator_model: 'sonnet' } as Project;
const th = (id: string, title: string, status: string, o: Partial<Thread> = {}): Thread =>
    ({ id, title, status, updated_at: '2026-01-01T00:00:00Z', created_at: '2026-01-01T00:00:00Z', seq: 0, running_tasks: 0, ...o } as Thread);
/** A decision event as ProjectPage derives it from the transcript. */
const decision = (over: { id?: string } & Record<string, unknown> = {}): ThreadEvent => {
    const { id = 'd1', ...payload } = over;
    return {
        id, kind: 'decision', content: '', created_at: '', updated_at: '',
        payload: JSON.stringify({ question: 'Merge?', options: [{ label: 'Merge main and push' }, { label: "I'll handle it" }], recommended: 0, ...payload }),
    } as ThreadEvent;
};
const approval = (id: string, threadId: string, command: string): PendingRequest => pendingRequestOf({
    id: `e-${id}`, thread_id: threadId, kind: 'approval', content: command,
    payload: JSON.stringify({ request_id: id, tool: 'Bash', input: { command }, state: 'pending' }), created_at: '2026-11-13T10:00:00Z',
} as ThreadEvent)!;
const proposal = (id: string, suggestions: Record<string, unknown>[]): ThreadEvent =>
    ({ id, kind: 'suggestions', content: '', created_at: '', updated_at: '', payload: JSON.stringify({ suggestions }) } as ThreadEvent);

const base = {
    project, decisions: [] as ThreadEvent[], proposals: [] as ThreadEvent[], threads: [] as Thread[], threadMap: new Map<string, Thread>(),
    onOpen: vi.fn(), onChooseDecision: vi.fn(async () => {}), onShowDecision: vi.fn(), onCardAction: vi.fn(async () => {}),
};
const withRequests = (byThread: Record<string, PendingRequest[]>, ui: ReactNode) =>
    render(<ThreadRequestsProvider value={{ byThread, respond: vi.fn(async () => 'sent') } as unknown as ThreadRequests}>{ui}</ThreadRequestsProvider>);

describe('NeedsYouView', () => {
    it('counts the cards to decide, not the threads that wait or failed', () => {
        const threads = [th('a', 'A', 'waiting'), th('b', 'B', 'failed'), th('c', 'C', 'waiting', { archived_at: '2026-01-02T00:00:00Z' })];
        const byThread = { a: [approval('r1', 'a', 'ls'), approval('r2', 'a', 'pwd')], c: [approval('r3', 'c', 'rm')] };
        const proposals = [proposal('s1', [{ title: 'Open', task: 'x' }, { title: 'Started', task: 'y', thread_id: 't9' }, { title: 'Old', task: 'z', superseded: true }, { title: 'No', task: 'w', dismissed: true }])];
        // One decision, two pending requests (the archived thread's aside), one proposal still to start; B failed but asks nothing.
        expect(needsYouCount([decision()], proposals, threads, byThread)).toBe(4);
        expect(needsYouCount([], [], threads, {})).toBe(0);
    });

    it('lists decisions, the threads\' requests under the thread they come from, and proposals to start; never a thread on its own', () => {
        const onOpen = vi.fn();
        const threads = [th('a', 'Tune the pool', 'waiting'), th('b', 'Flaky test', 'failed')];
        withRequests({ a: [approval('r1', 'a', 'go test ./...')] },
            <NeedsYouView {...base} onOpen={onOpen} threads={threads} decisions={[decision({ question: 'Tag 2.4?' })]}
                proposals={[proposal('s1', [{ title: 'Backfill the cache', task: 'warm it' }])]} />);
        expect(within(screen.getByRole('region', { name: 'needsYou.decisions' })).getByText('Tag 2.4?')).toBeInTheDocument();
        const requests = screen.getByRole('region', { name: 'needsYou.requests' });
        expect(within(requests).getByText('go test ./...')).toBeInTheDocument();
        expect(within(requests).getAllByText('Tune the pool').length).toBeGreaterThan(0);
        // The same link back a decision card has, into the thread the request comes from.
        fireEvent.click(within(requests).getByRole('button', { name: 'thread.requests.openThread' }));
        expect(onOpen).toHaveBeenCalledWith('a');
        expect(within(screen.getByRole('region', { name: 'needsYou.proposals' })).getByText('Backfill the cache')).toBeInTheDocument();
        // The failed thread asks nothing: it stays in the Threads tab only.
        expect(screen.queryByText('Flaky test')).not.toBeInTheDocument();
    });

    it('says when each card was asked, with the full time on hover', () => {
        vi.useFakeTimers({ now: new Date('2026-11-13T10:30:00Z'), toFake: ['Date'] });
        try {
            const at = { created_at: '2026-11-13T10:25:00Z' };
            withRequests({ a: [approval('r1', 'a', 'go test ./...')] },
                <NeedsYouView {...base} threads={[th('a', 'Tune the pool', 'waiting')]} decisions={[{ ...decision(), ...at }]}
                    proposals={[{ ...proposal('s1', [{ title: 'Backfill the cache', task: 'warm it' }]), ...at }]} />);
            const times = screen.getAllByTestId('card-time');
            // The decision, the request (asked 10:00) and the proposal, each in its own header line.
            expect(times.map((el) => el.textContent)).toEqual(['5 minutes ago', '30 minutes ago', '5 minutes ago']);
            expect(within(screen.getByTestId('decision-card')).getByTestId('card-header')).toContainElement(times[0]);
            expect(times[1]).toHaveAttribute('dateTime', '2026-11-13T10:00:00Z');
            expect(times[1].getAttribute('title')).toMatch(/November 13, 2026/);
        } finally {
            vi.useRealTimers();
        }
    });

    it('starts a proposal through the same action as the conversation, and links back to it there', () => {
        const onCardAction = vi.fn(async () => {});
        const onShowDecision = vi.fn();
        withRequests({}, <NeedsYouView {...base} onCardAction={onCardAction} onShowDecision={onShowDecision} proposals={[proposal('s1', [{ title: 'Backfill the cache', task: 'warm it' }])]} />);
        fireEvent.click(screen.getByRole('button', { name: 'conversation.start: Backfill the cache' }));
        expect(onCardAction).toHaveBeenCalledWith('s1', 'start', [0]);
        fireEvent.click(within(screen.getByTestId('suggestions-card')).getByRole('button', { name: 'conversation.showInConversation' }));
        expect(onShowDecision).toHaveBeenCalledWith('s1');
    });

    it('answers a card through the same handler as the conversation, and links back to it', () => {
        const onChooseDecision = vi.fn(async () => {});
        const onShowDecision = vi.fn();
        const onOpen = vi.fn();
        withRequests({}, <NeedsYouView {...base} onChooseDecision={onChooseDecision} onShowDecision={onShowDecision} onOpen={onOpen}
            decisions={[decision({ id: 'd1', question: 'Merge the PR?', thread_id: 't1', thread_seq: 12, thread_title: 'Fix login', number: 2728, link_kind: 'pr' })]} />);
        const card = within(screen.getByTestId('decision-card'));
        fireEvent.click(card.getAllByRole('button', { name: 'conversation.choose' })[0]);
        expect(onChooseDecision).toHaveBeenCalledWith('d1', 0);
        fireEvent.click(card.getByRole('button', { name: 'conversation.showInConversation' }));
        expect(onShowDecision).toHaveBeenCalledWith('d1');
        // What the card is about leads it from outside the frame.
        fireEvent.click(screen.getByRole('button', { name: '#12 Fix login' }));
        expect(onOpen).toHaveBeenCalledWith('t1');
    });

    it('closes every card but the newest after a confirmation, and offers it only with more than one', async () => {
        const onDismissDecisions = vi.fn(async () => {});
        const { unmount } = withRequests({}, <NeedsYouView {...base} onDismissDecisions={onDismissDecisions} decisions={[decision({ id: 'only' })]} />);
        expect(screen.queryByRole('button', { name: 'conversation.decisionDismissOlder' })).not.toBeInTheDocument();
        unmount();
        withRequests({}, <NeedsYouView {...base} onDismissDecisions={onDismissDecisions}
            decisions={[decision({ id: 'new' }), decision({ id: 'mid' }), decision({ id: 'old' })]} />);
        fireEvent.click(screen.getByRole('button', { name: 'conversation.decisionDismissOlder' }));
        const dialog = await screen.findByRole('dialog');
        fireEvent.click(within(dialog).getByRole('button', { name: 'conversation.decisionDismissOlder' }));
        expect(onDismissDecisions).toHaveBeenLastCalledWith(['mid', 'old'], 'dismissed');
    });

    it('disables choosing while the coordinator cannot take an answer', () => {
        withRequests({}, <NeedsYouView {...base} disabled decisions={[decision()]} />);
        for (const b of within(screen.getByTestId('decision-card')).getAllByRole('button', { name: 'conversation.choose' })) expect(b).toBeDisabled();
    });

    it('says so when no card waits, even with threads waiting', () => {
        withRequests({}, <NeedsYouView {...base} threads={[th('w', 'W', 'waiting'), th('f', 'F', 'failed')]} />);
        expect(screen.getByText('needsYou.empty')).toBeInTheDocument();
        expect(screen.queryByText('W')).not.toBeInTheDocument();
    });
});
