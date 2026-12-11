import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Project, Thread, ThreadEvent } from '../../client';
import { NeedsYouView, needsYouCount } from './NeedsYouView';

vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key, i18n: { language: 'en' } }) }));

afterEach(() => {
    cleanup();
    localStorage.clear();
});

const project = { id: 'p', name: 'Pay', coordinator_model: 'sonnet' } as Project;
const th = (id: string, title: string, status: string, updated_at: string, o: Partial<Thread> = {}): Thread =>
    ({ id, title, status, updated_at, created_at: updated_at, seq: 0, running_tasks: 0, ...o } as Thread);
/** A decision event as ProjectPage derives it from the transcript. */
const decision = (over: { id?: string } & Record<string, unknown> = {}): ThreadEvent => {
    const { id = 'd1', ...payload } = over;
    return {
        id, kind: 'decision', content: '', created_at: '', updated_at: '',
        payload: JSON.stringify({ question: 'Merge?', options: [{ label: 'Merge main and push' }, { label: "I'll handle it" }], recommended: 0, ...payload }),
    } as ThreadEvent;
};
const base = {
    project, decisions: [] as ThreadEvent[], threads: [] as Thread[], threadMap: new Map<string, Thread>(),
    onOpen: vi.fn(), onChooseDecision: vi.fn(async () => {}), onShowDecision: vi.fn(),
};

describe('NeedsYouView', () => {
    it('counts the open decisions and the threads that wait or failed, not archived ones', () => {
        const threads = [
            th('a', 'A', 'waiting', '2026-01-01T00:02:00Z'), th('b', 'B', 'failed', '2026-01-01T00:01:00Z'),
            th('c', 'C', 'working', '2026-01-01T00:00:00Z'), th('d', 'D', 'waiting', '2026-01-01T00:00:00Z', { archived_at: '2026-01-02T00:00:00Z' }),
        ];
        expect(needsYouCount([decision()], threads)).toBe(3);
    });

    it('lists the decision cards first, then the waiting threads, the one waiting longest first', () => {
        const onOpen = vi.fn();
        render(<NeedsYouView {...base} onOpen={onOpen} decisions={[decision({ question: 'Tag 2.4?' })]}
            threads={[th('late', 'Late', 'waiting', '2026-01-01T00:05:00Z'), th('early', 'Early', 'failed', '2026-01-01T00:01:00Z'), th('busy', 'Busy', 'working', '2026-01-01T00:00:00Z')]} />);
        expect(screen.getByText('needsYou.count')).toBeInTheDocument();
        const decisions = screen.getByRole('region', { name: 'needsYou.decisions' });
        expect(within(decisions).getByText('Tag 2.4?')).toBeInTheDocument();
        const threads = within(screen.getByRole('region', { name: 'needsYou.threads' }));
        const titles = threads.getAllByText(/^(Early|Late|Busy)$/).map((e) => e.textContent);
        expect(titles).toEqual(['Early', 'Late']);
        fireEvent.click(threads.getByText('Late'));
        expect(onOpen).toHaveBeenCalledWith('late');
    });

    it('answers a card through the same handler as the conversation, and links back to it', () => {
        const onChooseDecision = vi.fn(async () => {});
        const onShowDecision = vi.fn();
        const onOpen = vi.fn();
        render(<NeedsYouView {...base} onChooseDecision={onChooseDecision} onShowDecision={onShowDecision} onOpen={onOpen}
            decisions={[decision({ id: 'd1', question: 'Merge the PR?', thread_id: 't1', thread_seq: 12, thread_title: 'Fix login', number: 2728, link_kind: 'pr' })]} />);
        const card = within(screen.getByTestId('decision-card'));
        fireEvent.click(card.getAllByRole('button', { name: 'conversation.choose' })[0]);
        expect(onChooseDecision).toHaveBeenCalledWith('d1', 0);
        fireEvent.click(card.getByRole('button', { name: 'conversation.showInConversation' }));
        expect(onShowDecision).toHaveBeenCalledWith('d1');
        fireEvent.click(card.getByRole('button', { name: '#12 Fix login' }));
        expect(onOpen).toHaveBeenCalledWith('t1');
    });

    it('closes every card but the newest after a confirmation, and offers it only with more than one', async () => {
        const onDismissDecisions = vi.fn(async () => {});
        const { unmount } = render(<NeedsYouView {...base} onDismissDecisions={onDismissDecisions} decisions={[decision({ id: 'only' })]} />);
        expect(screen.queryByRole('button', { name: 'conversation.decisionDismissOlder' })).not.toBeInTheDocument();
        unmount();
        render(<NeedsYouView {...base} onDismissDecisions={onDismissDecisions}
            decisions={[decision({ id: 'new' }), decision({ id: 'mid' }), decision({ id: 'old' })]} />);
        fireEvent.click(screen.getByRole('button', { name: 'conversation.decisionDismissOlder' }));
        const dialog = await screen.findByRole('dialog');
        fireEvent.click(within(dialog).getByRole('button', { name: 'conversation.decisionDismissOlder' }));
        expect(onDismissDecisions).toHaveBeenLastCalledWith(['mid', 'old'], 'dismissed');
    });

    it('disables choosing while the coordinator cannot take an answer', () => {
        render(<NeedsYouView {...base} disabled decisions={[decision()]} />);
        for (const b of within(screen.getByTestId('decision-card')).getAllByRole('button', { name: 'conversation.choose' })) expect(b).toBeDisabled();
    });

    it('says so when nothing waits', () => {
        render(<NeedsYouView {...base} threads={[th('w', 'W', 'working', '2026-01-01T00:00:00Z')]} />);
        expect(screen.getByText('needsYou.empty')).toBeInTheDocument();
        expect(screen.queryByRole('region', { name: 'needsYou.threads' })).not.toBeInTheDocument();
    });
});
