import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import type { ThreadEvent } from '../../client';
import { HeldMessages, heldMessages } from './HeldMessages';

vi.mock('react-i18next', () => ({
    useTranslation: () => ({ t: (key: string) => ({
        'queue.edit': 'Edit', 'queue.remove': 'Remove', 'queue.heading': 'Sends after this turn',
        'queue.insertNow': 'Insert now', 'queue.insertNowHint': 'Send into this turn now',
        'queue.insertFailed': 'Could not insert the message. Try again.',
    })[key] ?? key }),
}));

const ev = (id: string, kind: string, content: string, payload?: string): ThreadEvent => ({
    id, thread_id: 't', kind, content, payload, created_at: '2026-10-24T00:00:00Z', updated_at: '2026-10-24T00:00:00Z',
});

describe('heldMessages', () => {
    it('keeps only chips that are still held', () => {
        const events = [
            ev('1', 'queued', 'later', '{"state":"held"}'),
            ev('2', 'queued', 'gone', '{"state":"removed"}'),
            ev('3', 'queued', 'sent', '{"state":"sent"}'),
            ev('4', 'user', 'plain', '{}'),
            ev('5', 'queued', 'broken', 'not json'),
        ];
        expect(heldMessages(events).map((e) => e.id)).toEqual(['1']);
        expect(heldMessages(null)).toEqual([]);
    });
});

describe('HeldMessages', () => {
    it('shows nothing without held messages', () => {
        const { container } = render(<HeldMessages held={[]} onEdit={vi.fn()} onRemove={vi.fn()} />);
        expect(container).toBeEmptyDOMElement();
    });

    it('offers edit and remove for each held message', () => {
        const held = [ev('1', 'queued', 'run the tests after this'), ev('2', 'queued', '')];
        const onEdit = vi.fn();
        const onRemove = vi.fn();
        render(<HeldMessages held={held} onEdit={onEdit} onRemove={onRemove} />);
        expect(screen.getAllByRole('listitem')).toHaveLength(2);
        expect(screen.getByText('run the tests after this')).toBeInTheDocument();
        fireEvent.click(screen.getAllByLabelText('Edit')[0]);
        fireEvent.click(screen.getAllByLabelText('Remove')[1]);
        expect(onEdit).toHaveBeenCalledWith(held[0]);
        expect(onRemove).toHaveBeenCalledWith(held[1]);
    });

    it('only offers Insert now while the running turn can take it', () => {
        const held = [ev('1', 'queued', 'run the tests after this')];
        const { rerender } = render(<HeldMessages held={held} onEdit={vi.fn()} onRemove={vi.fn()} />);
        expect(screen.queryByLabelText('Insert now')).not.toBeInTheDocument();
        rerender(<HeldMessages held={held} canInsert onInsert={vi.fn()} onEdit={vi.fn()} onRemove={vi.fn()} />);
        expect(screen.getByLabelText('Insert now')).toBeInTheDocument();
    });

    it('offers only Insert now when Edit and Remove do not apply (the coordinator queue)', () => {
        const held = [ev('1', 'user', 'a message waiting behind the turn')];
        render(<HeldMessages held={held} canInsert onInsert={vi.fn()} />);
        expect(screen.getByLabelText('Insert now')).toBeInTheDocument();
        expect(screen.queryByLabelText('Edit')).not.toBeInTheDocument();
        expect(screen.queryByLabelText('Remove')).not.toBeInTheDocument();
        expect(screen.getByText('a message waiting behind the turn')).toBeInTheDocument();
    });

    it('adds the held message to the running turn and shows a failure to retry', async () => {
        const held = [ev('1', 'queued', 'run the tests after this')];
        const onInsert = vi.fn()
            .mockRejectedValueOnce(new Error('the running turn cannot take a message now'))
            .mockResolvedValueOnce(undefined);
        render(<HeldMessages held={held} canInsert onInsert={onInsert} onEdit={vi.fn()} onRemove={vi.fn()} />);
        const button = screen.getByLabelText('Insert now');

        fireEvent.click(button);
        expect(await screen.findByRole('alert')).toHaveTextContent('the running turn cannot take a message now');
        expect(onInsert).toHaveBeenCalledWith(held[0]);
        expect(button).toBeInTheDocument();

        fireEvent.click(button);
        expect(onInsert).toHaveBeenCalledTimes(2);
        await waitFor(() => expect(screen.queryByRole('alert')).not.toBeInTheDocument());
    });
});
