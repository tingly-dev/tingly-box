import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import type { ThreadEvent } from '../../../client';
import { HeldMessages, heldMessages } from './HeldMessages';

// The interrupt-and-send controls are hidden by default; these tests cover them.
vi.mock('../../../features', () => ({ ENABLE_INTERRUPT_SEND: true }));
vi.mock('react-i18next', () => ({
    useTranslation: () => ({ t: (key: string) => ({
        'queue.edit': 'Edit', 'queue.remove': 'Remove', 'queue.heading': 'Waiting (sends after this turn)',
        'queue.insertNow': 'Insert into this turn', 'queue.insertNowHint': 'Write it into the running turn',
        'queue.insertFailed': 'Could not insert the message. Try again.',
        'queue.interruptNow': 'Stop the current turn and send in a new turn', 'queue.interruptNowHint': 'Stop the running turn',
        'queue.interruptFailed': 'Could not stop the turn. Try again.',
        'queue.clear': 'Clear', 'queue.clearHint': 'Take every waiting message back',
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

    it('only offers Insert into this turn while the running turn can take it', () => {
        const held = [ev('1', 'queued', 'run the tests after this')];
        const { rerender } = render(<HeldMessages held={held} onEdit={vi.fn()} onRemove={vi.fn()} />);
        expect(screen.queryByLabelText('Insert into this turn')).not.toBeInTheDocument();
        rerender(<HeldMessages held={held} canInsert onInsert={vi.fn()} onEdit={vi.fn()} onRemove={vi.fn()} />);
        expect(screen.getByLabelText('Insert into this turn')).toBeInTheDocument();
    });

    it('offers only the two actions when Edit and Remove do not apply (the coordinator queue)', () => {
        const held = [ev('1', 'user', 'a message waiting behind the turn')];
        render(<HeldMessages held={held} canInsert canInterrupt onInsert={vi.fn()} onInterrupt={vi.fn()} />);
        expect(screen.getByLabelText('Insert into this turn')).toBeInTheDocument();
        expect(screen.getByLabelText('Stop the current turn and send in a new turn')).toBeInTheDocument();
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
        const button = screen.getByLabelText('Insert into this turn');

        fireEvent.click(button);
        expect(await screen.findByRole('alert')).toHaveTextContent('the running turn cannot take a message now');
        expect(onInsert).toHaveBeenCalledWith(held[0]);
        expect(button).toBeInTheDocument();

        fireEvent.click(button);
        expect(onInsert).toHaveBeenCalledTimes(2);
        await waitFor(() => expect(screen.queryByRole('alert')).not.toBeInTheDocument());
    });

    it('stops the turn and sends on a single click', async () => {
        const held = [ev('1', 'queued', 'do this instead')];
        const onInterrupt = vi.fn().mockResolvedValue(undefined);
        render(<HeldMessages held={held} canInterrupt onInterrupt={onInterrupt} />);

        fireEvent.click(screen.getByLabelText('Stop the current turn and send in a new turn'));
        await waitFor(() => expect(onInterrupt).toHaveBeenCalledWith(held[0]));
        expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    });

    it('keeps a failed stop on the chip to try again', async () => {
        const held = [ev('1', 'queued', 'do this instead')];
        const onInterrupt = vi.fn()
            .mockRejectedValueOnce(new Error('the message was already sent'))
            .mockResolvedValueOnce(undefined);
        render(<HeldMessages held={held} canInterrupt onInterrupt={onInterrupt} />);

        fireEvent.click(screen.getByLabelText('Stop the current turn and send in a new turn'));
        expect(await screen.findByRole('alert')).toHaveTextContent('the message was already sent');

        fireEvent.click(screen.getByLabelText('Stop the current turn and send in a new turn'));
        await waitFor(() => expect(onInterrupt).toHaveBeenCalledTimes(2));
        await waitFor(() => expect(screen.queryByRole('alert')).not.toBeInTheDocument());
    });

    it('does not offer Insert for a held /compact, which runs as its own turn', () => {
        const held = [
            ev('1', 'queued', '/compact', '{"state":"held","compact":true}'),
            ev('2', 'queued', 'a message'),
        ];
        render(<HeldMessages held={held} canInsert canInterrupt onInsert={vi.fn()} onInterrupt={vi.fn()} />);
        expect(screen.getAllByLabelText('Insert into this turn')).toHaveLength(1);
        expect(within(screen.getByTestId('held-1')).queryByLabelText('Insert into this turn')).not.toBeInTheDocument();
        expect(screen.getAllByLabelText('Stop the current turn and send in a new turn')).toHaveLength(2);
    });

    it('offers stopping the turn even when it cannot take a message mid-turn', () => {
        const held = [ev('1', 'queued', 'do this instead')];
        render(<HeldMessages held={held} canInterrupt onInterrupt={vi.fn()} />);
        expect(screen.getByLabelText('Stop the current turn and send in a new turn')).toBeInTheDocument();
        expect(screen.queryByLabelText('Insert into this turn')).not.toBeInTheDocument();
    });

    it('offers Clear only when the surface can take messages back, and waits for it', async () => {
        const held = [ev('1', 'queued', 'one', '{"state":"held"}'), ev('2', 'queued', 'two', '{"state":"held"}')];
        const { rerender } = render(<HeldMessages held={held} />);
        expect(screen.queryByRole('button', { name: 'Clear' })).not.toBeInTheDocument();
        let finish!: () => void;
        const onClear = vi.fn(() => new Promise<void>((r) => { finish = r; }));
        rerender(<HeldMessages held={held} onClear={onClear} />);
        fireEvent.click(screen.getByRole('button', { name: 'Clear' }));
        expect(onClear).toHaveBeenCalledTimes(1);
        expect(screen.getByRole('button', { name: 'Clear' })).toBeDisabled();
        finish();
        await waitFor(() => expect(screen.getByRole('button', { name: 'Clear' })).toBeEnabled());
    });
});

describe('HeldMessages layout', () => {
    it('keeps each waiting message and its actions on one line, with no heading line', () => {
        const held = [ev('1', 'queued', 'a long message that a phone has to cut short', '{"state":"held"}')];
        render(<HeldMessages held={held} canInsert onInsert={vi.fn()} onEdit={vi.fn()} onRemove={vi.fn()} onClear={vi.fn()} />);
        const row = screen.getByRole('listitem');
        // The actions live in the message's own row.
        for (const name of ['Insert into this turn', 'Edit', 'Remove']) {
            expect(within(row).getByRole('button', { name })).toBeInTheDocument();
        }
        // No heading text above it, and no Clear repeating the row's own take-back.
        expect(screen.queryByText('Waiting (sends after this turn)')).not.toBeInTheDocument();
        expect(screen.queryByRole('button', { name: 'Clear' })).not.toBeInTheDocument();
    });

    it('ends the last line with Clear when there is more than one, or no Edit (the coordinator queue)', () => {
        const held = [ev('1', 'queued', 'one', '{"state":"held"}'), ev('2', 'queued', 'two', '{"state":"held"}')];
        const { rerender } = render(<HeldMessages held={held} onEdit={vi.fn()} onRemove={vi.fn()} onClear={vi.fn()} />);
        expect(within(screen.getByTestId('held-2')).getByRole('button', { name: 'Clear' })).toBeInTheDocument();
        expect(within(screen.getByTestId('held-1')).queryByRole('button', { name: 'Clear' })).not.toBeInTheDocument();
        rerender(<HeldMessages held={[held[0]]} onClear={vi.fn()} />);
        expect(within(screen.getByTestId('held-1')).getByRole('button', { name: 'Clear' })).toBeInTheDocument();
    });
});
