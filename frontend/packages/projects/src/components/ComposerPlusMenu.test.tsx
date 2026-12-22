import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { Composer, type ComposerProps } from './Composer';

vi.mock('@mui/material', async (original) => ({ ...await original<typeof import('@mui/material')>(), useMediaQuery: () => false }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key }) }));
afterEach(cleanup);

/** Every composer surface, by the props its host passes (see the inventory in .design/composer-plus.md). */
const surfaces: Record<string, Partial<ComposerProps>> = {
    // NewSessionView: files, no commands, the pickers under the box.
    newSession: { attach: vi.fn().mockResolvedValue([]), keysHint: true, compactToolbar: true, leftSlot: <span /> },
    // ConversationPane / ThreadPanel (main, rail, float, split): ThreadComposer turns slashCommands on.
    thread: { attach: vi.fn().mockResolvedValue([]), slashCommands: true, modelSlot: <span /> },
    // ThreadPanel on a phone: one inline row with the settings icon.
    phone: { attach: vi.fn().mockResolvedValue([]), slashCommands: true, modelSlot: <span />, inlineRow: true, leftSlot: <button type="button">settings</button> },
    // A thread layout that takes files but runs no commands.
    threadFilesOnly: { attach: vi.fn().mockResolvedValue([]), modelSlot: <span /> },
};

const plus = () => screen.getByRole('button', { name: 'composer.add' });

describe('the composer + entry', () => {
    it.each(Object.entries(surfaces))('%s: one + button, no separate paperclip, opening a menu', (_name, props) => {
        render(<Composer placeholder="Reply" onSend={vi.fn()} {...props} />);
        expect(screen.getAllByRole('button', { name: 'composer.add' })).toHaveLength(1);
        expect(screen.queryByRole('button', { name: 'composer.attach' })).not.toBeInTheDocument();
        expect(plus()).toHaveAttribute('aria-haspopup', 'menu');
        fireEvent.click(plus());
        expect(within(screen.getByRole('menu')).getByRole('menuitem', { name: /composer\.attach/ })).toBeInTheDocument();
    });

    it('lists only what the host offers: files alone means one item, no commands', () => {
        const click = vi.spyOn(HTMLInputElement.prototype, 'click');
        render(<Composer placeholder="Reply" onSend={vi.fn()} {...surfaces.newSession} />);
        fireEvent.click(plus());
        const items = screen.getAllByRole('menuitem');
        expect(items).toHaveLength(1);
        expect(items[0]).toHaveTextContent('composer.attach');
        fireEvent.click(items[0]);
        expect(click).toHaveBeenCalled();
        expect(screen.queryByRole('menu')).not.toBeInTheDocument();
        click.mockRestore();
    });

    it('is a focusable button whose menu takes focus and closes with Escape', async () => {
        render(<Composer placeholder="Reply" onSend={vi.fn()} {...surfaces.newSession} />);
        plus().focus();
        expect(plus()).toHaveFocus();
        fireEvent.click(plus());
        expect(screen.getByTestId('composer-plus')).toHaveAttribute('aria-expanded', 'true');
        fireEvent.keyDown(screen.getByRole('menu'), { key: 'Escape' });
        await waitFor(() => expect(screen.queryByRole('menu')).not.toBeInTheDocument());
    });

    it('is disabled, with the reason, when files are blocked and there is nothing else', () => {
        render(<Composer placeholder="Reply" onSend={vi.fn()} {...surfaces.newSession} attachBlocked="Choose a folder first" />);
        expect(plus()).toBeDisabled();
        expect(plus().closest('span')).toHaveAttribute('aria-label', 'Choose a folder first');
    });

    it('stays open for commands when files are blocked, and says why on the attach row', () => {
        render(<Composer placeholder="Reply" onSend={vi.fn()} {...surfaces.thread} attachBlocked="Not here" />);
        expect(plus()).toBeEnabled();
        fireEvent.click(plus());
        const attach = screen.getByRole('menuitem', { name: /composer\.attach/ });
        expect(attach).toHaveAttribute('aria-disabled', 'true');
        expect(attach).toHaveTextContent('Not here');
    });

    it('adds no + where the host takes neither files nor commands (standalone chat, Projects home)', () => {
        render(<Composer placeholder="Reply" onSend={vi.fn()} model="" onModelChange={vi.fn()} />);
        expect(screen.queryByRole('button', { name: 'composer.add' })).not.toBeInTheDocument();
        expect(screen.queryByTestId('composer-file-input')).not.toBeInTheDocument();
    });

    it('is disabled with the whole composer', () => {
        render(<Composer placeholder="Reply" onSend={vi.fn()} {...surfaces.thread} disabled />);
        expect(plus()).toBeDisabled();
    });
});
