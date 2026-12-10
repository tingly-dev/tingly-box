import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { Composer } from './Composer';

const { mobile } = vi.hoisted(() => ({ mobile: { value: false } }));
vi.mock('@mui/material', async (original) => ({ ...await original<typeof import('@mui/material')>(), useMediaQuery: () => mobile.value }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string, o?: Record<string, string>) => (o?.text ? `${key}:${o.text}` : key) }) }));
beforeEach(() => { mobile.value = false; });
afterEach(cleanup);

const box = () => screen.getByLabelText('Reply');

describe('Composer next-prompt suggestion', () => {
    it('shows the suggestion as ghost text in the empty box, and Tab puts it in without sending', () => {
        const send = vi.fn();
        render(<Composer placeholder="Reply" suggestion="run the tests" onSend={send} />);
        expect(box()).toHaveAttribute('placeholder', 'run the tests');
        expect(screen.getByText('composer.suggestionKey')).toBeInTheDocument();
        const ev = fireEvent.keyDown(box(), { key: 'Tab' });
        expect(ev).toBe(false); // handled: focus stays in the box
        expect(box()).toHaveValue('run the tests');
        expect(send).not.toHaveBeenCalled();
        // Accepted: the box holds it, the ghost is gone.
        expect(screen.queryByText('composer.suggestionKey')).not.toBeInTheDocument();
    });

    it('accepts with the right arrow too', () => {
        render(<Composer placeholder="Reply" suggestion="push it" onSend={vi.fn()} />);
        fireEvent.keyDown(box(), { key: 'ArrowRight' });
        expect(box()).toHaveValue('push it');
    });

    it('leaves Tab alone when no ghost text shows', () => {
        render(<Composer placeholder="Reply" suggestion="run the tests" onSend={vi.fn()} />);
        fireEvent.change(box(), { target: { value: 'something else' } });
        expect(fireEvent.keyDown(box(), { key: 'Tab' })).toBe(true);
        expect(box()).toHaveValue('something else');
        cleanup();
        render(<Composer placeholder="Reply" onSend={vi.fn()} />);
        expect(fireEvent.keyDown(box(), { key: 'Tab' })).toBe(true);
        expect(box()).toHaveValue('');
    });

    it('Enter on the empty box never sends the suggestion', async () => {
        const send = vi.fn();
        render(<Composer placeholder="Reply" suggestion="run the tests" onSend={send} />);
        await act(async () => fireEvent.keyDown(box(), { key: 'Enter' }));
        expect(send).not.toHaveBeenCalled();
        expect(box()).toHaveValue('');
    });

    it('hides while the + menu is open, while a turn runs, and when disabled', () => {
        render(<Composer placeholder="Reply" slashCommands suggestion="run the tests" onSend={vi.fn()} />);
        fireEvent.click(screen.getByRole('button', { name: 'composer.add' }));
        expect(box()).toHaveAttribute('placeholder', 'Reply');
        expect(fireEvent.keyDown(box(), { key: 'Tab' })).toBe(true);
        cleanup();
        const { rerender } = render(<Composer placeholder="Reply" streaming suggestion="run the tests" onSend={vi.fn()} />);
        expect(box()).toHaveAttribute('placeholder', 'Reply');
        rerender(<Composer placeholder="Reply" disabled suggestion="run the tests" onSend={vi.fn()} />);
        expect(box()).toHaveAttribute('placeholder', 'Reply');
    });

    it('hides while the / menu is open', () => {
        render(<Composer placeholder="Reply" slashCommands suggestion="run the tests" onSend={vi.fn()} />);
        fireEvent.change(box(), { target: { value: '/' } });
        expect(screen.getByRole('listbox')).toBeInTheDocument();
        expect(screen.queryByText('composer.suggestionKey')).not.toBeInTheDocument();
    });

    it('offers a chip to tap on a touch screen, which fills the box', () => {
        mobile.value = true;
        const send = vi.fn();
        render(<Composer placeholder="Reply" suggestion="run the tests" onSend={send} />);
        fireEvent.click(screen.getByRole('button', { name: 'composer.suggestionUse:run the tests' }));
        expect(box()).toHaveValue('run the tests');
        expect(send).not.toHaveBeenCalled();
        expect(screen.queryByRole('button', { name: 'composer.suggestionUse:run the tests' })).not.toBeInTheDocument();
    });

    it('hides while Up recalls an earlier message, and Tab then leaves the recalled text alone', () => {
        render(<Composer placeholder="Reply" suggestion="run the tests" history={['earlier message']} onSend={vi.fn()} />);
        expect(screen.getByText('composer.suggestionKey')).toBeInTheDocument();
        fireEvent.keyDown(box(), { key: 'ArrowUp' });
        expect(box()).toHaveValue('earlier message');
        expect(screen.queryByText('composer.suggestionKey')).not.toBeInTheDocument();
        expect(box()).toHaveAttribute('placeholder', 'Reply');
        const ev = fireEvent.keyDown(box(), { key: 'Tab' });
        expect(ev).toBe(true); // not taken: the ghost is not on screen
        expect(box()).toHaveValue('earlier message');
        // Down past the newest entry brings back the empty draft, and the ghost with it.
        fireEvent.keyDown(box(), { key: 'ArrowDown' });
        expect(box()).toHaveValue('');
        expect(screen.getByText('composer.suggestionKey')).toBeInTheDocument();
    });
});
