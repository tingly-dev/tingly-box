import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Thread } from '../../../client';
import { DecisionCard } from './DecisionCard';

vi.mock('react-i18next', () => ({
    useTranslation: () => ({ t: (key: string, o?: Record<string, unknown>) => (o ? `${key} ${JSON.stringify(o)}` : key), i18n: { language: 'en' } }),
}));

afterEach(cleanup);

const options = [{ label: 'Merge base and push' }, { label: "I'll handle it" }];
const message = (payload: object) => ({ id: 'd1', payload: JSON.stringify({ question: 'Merge?', options, recommended: 0, ...payload }) });
const base = { threads: new Map<string, Thread>(), onChoose: vi.fn(async () => {}), onDismiss: vi.fn(async () => {}), onOpen: vi.fn(), disabled: false };

describe('DecisionCard', () => {
    it("leads with who asks and what about, and when the coordinator's setting answers it", () => {
        const threads = new Map<string, Thread>([['t1', { id: 't1', seq: 66, title: 'Fix login' } as Thread]]);
        render(<DecisionCard {...base} threads={threads} auto={{ setting: 'delay:10' }}
            message={{ ...message({ thread_id: 't1', number: 214, link_kind: 'pr' }), created_at: '2026-12-10T10:00:00Z' }} />);
        const card = screen.getByTestId('decision-card');
        expect(within(card).getByTestId('card-header')).toHaveTextContent('conversation.decisionWho·conversation.decisionKind');
        // Away from the thread, its name opens it; the line leads the card from outside its frame.
        const source = screen.getByRole('button', { name: '#66 Fix login' });
        expect(card).not.toContainElement(source);
        expect(source.compareDocumentPosition(card) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
        const auto = within(card).getByTestId('card-auto');
        expect(auto).toHaveTextContent('conversation.decisionAutoAt');
        expect(auto).toHaveAttribute('title', 'conversation.decisionAutoBy');
    });

    it('says when it was asked, from a conversation entry\'s timestamp too', () => {
        render(<DecisionCard {...base} message={{ ...message({}), timestamp: '2026-12-10T10:00:00Z' }} />);
        const time = within(screen.getByTestId('card-header')).getByTestId('card-time');
        expect(time).toHaveAttribute('dateTime', '2026-12-10T10:00:00Z');
        expect(time.getAttribute('title')).toMatch(/2026/);
    });

    it('says an auto-answered card was answered by the coordinator', () => {
        render(<DecisionCard {...base} message={message({ chosen: 0, auto: true })} />);
        expect(screen.getByLabelText('conversation.autoAnswered')).toBeInTheDocument();
    });

    it('shows a closed card with its reason and nothing to answer', () => {
        render(<DecisionCard {...base} message={message({ number: 12, link_kind: 'pr', closed: 'resolved', resolved_by: 'pr_merged' })} />);
        const card = screen.getByTestId('decision-card');
        expect(within(card).getByTestId('decision-closed')).toHaveTextContent('conversation.decisionClosedLabel');
        expect(within(card).getByTestId('decision-closed')).toHaveTextContent('conversation.decisionClosed.merged {"number":12}');
        expect(within(card).queryByRole('button', { name: 'conversation.choose' })).not.toBeInTheDocument();
        expect(within(card).queryByRole('button', { name: 'conversation.customOption' })).not.toBeInTheDocument();
        expect(within(card).queryByRole('button', { name: 'conversation.decisionCloseMenu' })).not.toBeInTheDocument();
        expect(within(card).queryByText('conversation.recommended')).not.toBeInTheDocument();
        // The options, never picked, fold behind a toggle and stay for the record.
        expect(within(card).queryByText('Merge base and push')).not.toBeInTheDocument();
        const toggle = within(card).getByRole('button', { name: 'conversation.decisionOptions {"count":2}' });
        expect(toggle).toHaveAttribute('aria-expanded', 'false');
        fireEvent.click(toggle);
        expect(toggle).toHaveAttribute('aria-expanded', 'true');
        expect(within(card).getByText('Merge base and push')).toBeInTheDocument();
        expect(within(card).queryByRole('button', { name: 'conversation.choose' })).not.toBeInTheDocument();
    });

    it('keeps an answered card without a close menu, its options in view', () => {
        render(<DecisionCard {...base} message={message({ chosen: 1 })} />);
        expect(screen.getByText("I'll handle it")).toBeInTheDocument();
        expect(screen.queryByRole('button', { name: /conversation.decisionOptions/ })).not.toBeInTheDocument();
        expect(screen.queryByRole('button', { name: 'conversation.decisionCloseMenu' })).not.toBeInTheDocument();
        expect(screen.queryByTestId('decision-closed')).not.toBeInTheDocument();
    });

    it('has a close menu on a waiting card only when it can be dismissed', () => {
        const { rerender } = render(<DecisionCard {...base} message={message({})} />);
        expect(screen.getByRole('button', { name: 'conversation.decisionCloseMenu' })).toBeInTheDocument();
        rerender(<DecisionCard {...base} onDismiss={undefined} message={message({})} />);
        expect(screen.queryByRole('button', { name: 'conversation.decisionCloseMenu' })).not.toBeInTheDocument();
    });
});
