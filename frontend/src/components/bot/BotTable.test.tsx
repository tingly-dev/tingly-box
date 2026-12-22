import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import BotTable from './BotTable';
import type { BotSettings } from '@/types/bot';

vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (_: string, o?: Record<string, string>) => (o?.defaultValue ?? _).replace(/{{(\w+)}}/g, (m, k) => o?.[k] ?? m) }) }));

describe('BotTable capabilities', () => {
    it('opens the selected bot and capability from desktop and mobile rows', () => {
        const onCapabilityClick = vi.fn();
        const bot = { uuid: 'b1', name: 'Bot', platform: 'telegram', enabled: true } as BotSettings;
        render(<BotTable bots={[bot]} onEdit={vi.fn()} onDelete={vi.fn()} onBotToggle={vi.fn()} onRestart={vi.fn()} onCapabilityClick={onCapabilityClick} />);
        fireEvent.click(screen.getAllByText('Remote')[0]);
        fireEvent.click(screen.getAllByText('Notify')[1]);
        expect(onCapabilityClick).toHaveBeenNthCalledWith(1, bot, 'remote_control');
        expect(onCapabilityClick).toHaveBeenNthCalledWith(2, bot, 'notify');
    });
});

describe('BotTable runtime status', () => {
    it('says when a paused bot retries, and nothing for a healthy one', () => {
        const pausedUntil = Math.floor(new Date(2026, 0, 1, 15, 4).getTime() / 1000);
        const bots = [
            { uuid: 'ok', name: 'Fine', platform: 'telegram', enabled: true, runtime: { running: true } },
            { uuid: 'wx', name: 'Weixin', platform: 'weixin', enabled: true, runtime: { running: true, error: 'session expired', paused_until: pausedUntil } },
        ] as BotSettings[];
        render(<BotTable bots={bots} onEdit={vi.fn()} onDelete={vi.fn()} onBotToggle={vi.fn()} onRestart={vi.fn()} onCapabilityClick={vi.fn()} />);
        // One notice in the desktop row and one in the mobile card, both for the paused bot.
        const notices = screen.getAllByText(/^Session expired · retrying at /);
        expect(notices).toHaveLength(2);
        expect(notices[0].textContent).toMatch(/04/);
    });
});
