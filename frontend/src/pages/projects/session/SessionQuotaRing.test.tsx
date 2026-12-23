import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { ThemeProvider } from '@mui/material/styles';
import createAppTheme from '@tingly/ui/theme';
import type { Thread } from '@tingly/projects';
import SessionQuotaRing from './SessionQuotaRing';

const getRoute = vi.hoisted(() => vi.fn());
vi.mock('@tingly/projects', async (actual) => ({ ...await actual<object>(), launchProfiles: { route: getRoute } }));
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

    // Regression: the ring's hover once stayed up over the popover after a click
    // (a bare Tooltip with disableHoverListener lost its mouse-leave).
    describe('its hover', () => {
        const tip = () => document.querySelector('[role="tooltip"]');
        const hovered = async () => {
            getRoute.mockResolvedValue(route([{ type: 'session', balance: false, text: '58% left', used_percent: 42, limit_reached: false }]));
            show();
            const ring = await screen.findByRole('button', { name: /session 58% left/ });
            fireEvent.mouseOver(ring);
            await waitFor(() => expect(tip()).toHaveTextContent('Click for session status'));
            return ring;
        };
        const stillHidden = async () => {
            await act(async () => { await new Promise((r) => setTimeout(r, 400)); });
            expect(tip()).not.toBeInTheDocument();
        };

        it('closes on a click and stays closed while the status popover is open', async () => {
            const ring = await hovered();
            fireEvent.mouseDown(ring);
            fireEvent.click(ring);
            expect(await screen.findByText('Session status')).toBeInTheDocument();
            await waitFor(() => expect(tip()).not.toBeInTheDocument());
            fireEvent.mouseOver(ring);
            await stillHidden();
        });

        it('closes when the pointer leaves', async () => {
            const ring = await hovered();
            fireEvent.mouseLeave(ring);
            await waitFor(() => expect(tip()).not.toBeInTheDocument());
        });

        it('closes on Escape', async () => {
            await hovered();
            fireEvent.keyDown(document, { key: 'Escape' });
            await waitFor(() => expect(tip()).not.toBeInTheDocument());
        });
    });
});
