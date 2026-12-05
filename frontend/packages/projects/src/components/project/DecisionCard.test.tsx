import { cleanup, render, screen, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Thread } from '../../client';
import { DecisionCard } from './DecisionCard';

vi.mock('react-i18next', () => ({
    useTranslation: () => ({ t: (key: string, o?: Record<string, unknown>) => (o ? `${key} ${JSON.stringify(o)}` : key), i18n: { language: 'en' } }),
}));

afterEach(cleanup);

const options = [{ label: 'Merge base and push' }, { label: "I'll handle it" }];
const message = (payload: object) => ({ id: 'd1', payload: JSON.stringify({ question: 'Merge?', options, recommended: 0, ...payload }) });
const base = { threads: new Map<string, Thread>(), onChoose: vi.fn(async () => {}), onDismiss: vi.fn(async () => {}), onOpen: vi.fn(), disabled: false };

describe('DecisionCard', () => {
    it('shows a closed card with its reason and nothing to answer', () => {
        render(<DecisionCard {...base} message={message({ number: 12, link_kind: 'pr', closed: 'resolved', resolved_by: 'pr_merged' })} />);
        const card = screen.getByTestId('decision-card');
        expect(within(card).getByTestId('decision-closed')).toHaveTextContent('conversation.decisionClosedLabel');
        expect(within(card).getByTestId('decision-closed')).toHaveTextContent('conversation.decisionClosed.merged {"number":12}');
        expect(within(card).queryByRole('button', { name: 'conversation.choose' })).not.toBeInTheDocument();
        expect(within(card).queryByRole('button', { name: 'conversation.customOption' })).not.toBeInTheDocument();
        expect(within(card).queryByRole('button', { name: 'conversation.decisionCloseMenu' })).not.toBeInTheDocument();
        expect(within(card).queryByText('conversation.recommended')).not.toBeInTheDocument();
        expect(within(card).getByText('Merge base and push')).toBeInTheDocument(); // the options stay, for the record
    });

    it('keeps an answered card without a close menu', () => {
        render(<DecisionCard {...base} message={message({ chosen: 1 })} />);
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
