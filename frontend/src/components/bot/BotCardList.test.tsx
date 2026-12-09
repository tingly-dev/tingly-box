import { fireEvent, render, screen, within } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import BotCardList from './BotCardList';
import type { BotSettings } from '@/types/bot';

vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (_: string, o?: Record<string, string>) => (o?.defaultValue ?? _).replace(/{{(\w+)}}/g, (m, k) => o?.[k] ?? m) }) }));

const bots = [
    { uuid: 'b1', name: 'Alpha', platform: 'telegram', enabled: true },
    { uuid: 'b2', name: 'Beta', platform: 'feishu', enabled: false },
] as BotSettings[];
const base = { bots, onEdit: vi.fn(), onDelete: vi.fn(), onBotToggle: vi.fn(), onRestart: vi.fn(), onCapabilityClick: vi.fn() };

describe('BotCardList', () => {
    it('puts each bot\'s chats under its own header, with its access control', () => {
        const onAccess = vi.fn();
        render(<BotCardList {...base} onAccess={onAccess} renderChats={(bot) => <div>chats of {bot.uuid}</div>} />);
        const [alpha, beta] = screen.getAllByRole('region');
        expect(within(alpha).getByText('chats of b1')).toBeInTheDocument();
        expect(within(beta).getByText('chats of b2')).toBeInTheDocument();
        fireEvent.click(within(beta).getByRole('button', { name: 'Access' }));
        expect(onAccess).toHaveBeenCalledWith(bots[1]);
    });

    it('is just the bots when there are no chats to show (Workspace off)', () => {
        render(<BotCardList {...base} />);
        expect(screen.getAllByRole('region')).toHaveLength(2);
        expect(screen.queryByRole('button', { name: 'Access' })).not.toBeInTheDocument();
    });

    it('keeps the bot\'s switch, capabilities and actions in the header', () => {
        const onCapabilityClick = vi.fn();
        const onBotToggle = vi.fn();
        render(<BotCardList {...base} onCapabilityClick={onCapabilityClick} onBotToggle={onBotToggle} />);
        const alpha = screen.getAllByRole('region')[0];
        fireEvent.click(within(alpha).getByText('Remote'));
        expect(onCapabilityClick).toHaveBeenCalledWith(bots[0], 'remote_control', expect.anything());
        fireEvent.click(within(alpha).getByRole('switch'));
        expect(onBotToggle).toHaveBeenCalledWith('b1', false);
        expect(within(alpha).getByRole('button', { name: 'Restart Bot' })).toBeEnabled();
        // A switched-off bot cannot be restarted.
        expect(within(screen.getAllByRole('region')[1]).getByRole('button', { name: 'Restart Bot' })).toBeDisabled();
    });
});
