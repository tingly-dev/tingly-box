import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { ThemeProvider } from '@mui/material/styles';
import createAppTheme from '@tingly/ui/theme';
import type { Thread } from '@tingly/projects';
import SessionQuotaRing from './SessionQuotaRing';

const getRoute = vi.hoisted(() => vi.fn());
vi.mock('@/services/profileApi', () => ({ profileApi: { getClaudeCodeRoute: getRoute } }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string, opts?: { defaultValue?: string; value?: number }) => (opts?.defaultValue ?? key).replace('{{value}}', String(opts?.value ?? '')) }) }));

afterEach(() => {
    cleanup();
    getRoute.mockReset();
});

const thread = { id: 't', profile: 'p', model: 'sonnet', reported_model: 'deepseek-v4p1-flash-1017' } as Thread;
const route = (quotas: unknown[]) => ({ scenario: 'claude_code', requested_model: 'deepseek-v4p1-flash-1017', quota: quotas });

const show = () => render(
    <ThemeProvider theme={createAppTheme('light')}>
        <SessionQuotaRing session={thread} events={[]} />
    </ThemeProvider>,
);

describe('the composer quota ring', () => {
    it('is the tightest window’s remaining share and opens the status line detail', async () => {
        getRoute.mockResolvedValue(route([
            { type: 'session', balance: false, text: '58% left', used_percent: 42, resets_at: undefined, limit_reached: false },
            { type: 'weekly', balance: false, text: '71% left', used_percent: 29, resets_at: undefined, limit_reached: false },
        ]));
        show();
        const ring = await screen.findByRole('button', { name: /session 58% left/ });
        fireEvent.click(ring);
        expect(await screen.findByText('Session status')).toBeInTheDocument();
        expect(screen.getByText(/weekly 71% left/)).toBeInTheDocument();
    });

    it('renders nothing when the provider reports no comparable quota', async () => {
        getRoute.mockResolvedValue(route([{ type: 'balance', balance: true, text: '$12.40', used_percent: 0, limit_reached: false }]));
        const view = show();
        await vi.waitFor(() => expect(getRoute).toHaveBeenCalled());
        expect(view.container.querySelector('button')).toBeNull();
    });
});
