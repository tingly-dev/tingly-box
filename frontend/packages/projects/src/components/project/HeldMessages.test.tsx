import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import type { ThreadEvent } from '../../client';
import { HeldMessages, heldMessages } from './HeldMessages';

vi.mock('react-i18next', () => ({
    useTranslation: () => ({ t: (key: string) => ({
        'queue.edit': 'Edit', 'queue.remove': 'Remove', 'queue.heading': 'Sends after this turn',
        'queue.insertNow': 'Join this turn', 'queue.insertNowHint': 'Add it to the running turn',
        'queue.insertFailed': 'Could not insert the message. Try again.',
        'queue.interruptNow': 'Interrupt and respond', 'queue.interruptNowHint': 'Stop the current turn',
        'queue.interruptTitle': 'Interrupt the current turn?', 'queue.interruptBody': 'Stop it and answer now.',
        'queue.interruptConfirm': 'Interrupt and respond', 'queue.interruptFailed': 'Could not interrupt the turn. Try again.',
        'common.cancel': 'Cancel',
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

    it('only offers Join this turn while the running turn can take it', () => {
        const held = [ev('1', 'queued', 'run the tests after this')];
        const { rerender } = render(<HeldMessages held={held} onEdit={vi.fn()} onRemove={vi.fn()} />);
        expect(screen.queryByLabelText('Join this turn')).not.toBeInTheDocument();
        rerender(<HeldMessages held={held} canInsert onInsert={vi.fn()} onEdit={vi.fn()} onRemove={vi.fn()} />);
        expect(screen.getByLabelText('Join this turn')).toBeInTheDocument();
    });

    it('offers only Join this turn when Edit and Remove do not apply (the coordinator queue)', () => {
        const held = [ev('1', 'user', 'a message waiting behind the turn')];
        render(<HeldMessages held={held} canInsert onInsert={vi.fn()} />);
        expect(screen.getByLabelText('Join this turn')).toBeInTheDocument();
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
        const button = screen.getByLabelText('Join this turn');

        fireEvent.click(button);
        expect(await screen.findByRole('alert')).toHaveTextContent('the running turn cannot take a message now');
        expect(onInsert).toHaveBeenCalledWith(held[0]);
        expect(button).toBeInTheDocument();

        fireEvent.click(button);
        expect(onInsert).toHaveBeenCalledTimes(2);
        await waitFor(() => expect(screen.queryByRole('alert')).not.toBeInTheDocument());
    });

    it('interrupts only after one confirmation', async () => {
        const held = [ev('1', 'queued', 'do this instead')];
        const onInterrupt = vi.fn().mockResolvedValue(undefined);
        render(<HeldMessages held={held} canInterrupt onInterrupt={onInterrupt} />);

        fireEvent.click(screen.getByLabelText('Interrupt and respond'));
        expect(onInterrupt).not.toHaveBeenCalled();
        expect(screen.getByText('Interrupt the current turn?')).toBeInTheDocument();

        fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Interrupt and respond' }));
        await waitFor(() => expect(onInterrupt).toHaveBeenCalledWith(held[0]));
        await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    });

    it('keeps a failed interrupt on the chip to try again', async () => {
        const held = [ev('1', 'queued', 'do this instead')];
        const onInterrupt = vi.fn()
            .mockRejectedValueOnce(new Error('the message was already sent'))
            .mockResolvedValueOnce(undefined);
        render(<HeldMessages held={held} canInterrupt onInterrupt={onInterrupt} />);

        fireEvent.click(screen.getByLabelText('Interrupt and respond'));
        fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Interrupt and respond' }));
        expect(await screen.findByRole('alert')).toHaveTextContent('the message was already sent');

        fireEvent.click(screen.getByLabelText('Interrupt and respond'));
        fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Interrupt and respond' }));
        await waitFor(() => expect(onInterrupt).toHaveBeenCalledTimes(2));
        await waitFor(() => expect(screen.queryByRole('alert')).not.toBeInTheDocument());
    });

    it('offers the interrupt even when the turn cannot take a message mid-turn', () => {
        const held = [ev('1', 'queued', 'do this instead')];
        render(<HeldMessages held={held} canInterrupt onInterrupt={vi.fn()} />);
        expect(screen.getByLabelText('Interrupt and respond')).toBeInTheDocument();
        expect(screen.queryByLabelText('Join this turn')).not.toBeInTheDocument();
    });
});
