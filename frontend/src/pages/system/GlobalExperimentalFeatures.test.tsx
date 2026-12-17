// The gear's Power-ups menu and this page render one registry from one
// FeatureFlagsContext state: a switch in either shows in the other at once.
import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { MemoryRouter } from 'react-router-dom';

const { getScenarioFlag, setScenarioFlag } = vi.hoisted(() => ({ getScenarioFlag: vi.fn(), setScenarioFlag: vi.fn() }));
vi.mock('react-i18next', () => ({
    useTranslation: () => ({ t: (key: string) => key, i18n: { language: 'en' } }),
}));
vi.mock('@/services/api', () => ({ api: { getScenarioFlag, setScenarioFlag } }));
vi.mock('@/contexts/AuthContext', () => ({
    // No boot flags: the provider reads each flag through the mocked api.
    useAuth: () => ({ isLoading: false, bootFlags: null }),
}));
vi.mock('@/layout/useBotPlatformSummary', () => ({ useBotPlatformSummary: () => ({}) }));

import { POWER_UPS } from '@/features/powerUps/registry';
import { FeatureFlagsProvider } from '@/contexts/FeatureFlagsContext';
import { PowerUpsMenu } from '@/layout/PowerUpsMenu';
import GlobalExperimentalFeatures from './GlobalExperimentalFeatures';
import { useRemoteHostsFlag } from '@/features/remoteHosts/useRemoteHosts';

describe('gear and Experimental page share the switches', () => {
    let server: Record<string, boolean>;
    beforeEach(() => {
        server = { projects: true, remote_hosts: false, design: false, guardrails: false, skill_ide: false };
        getScenarioFlag.mockImplementation(async (_s: string, flag: string) => ({ success: true, data: { value: server[flag] === true } }));
        setScenarioFlag.mockImplementation(async (_s: string, flag: string, value: boolean) => {
            server[flag] = value;
            return { success: true };
        });
    });
    afterEach(() => {
        cleanup();
        getScenarioFlag.mockReset();
        setScenarioFlag.mockReset();
    });

    const RemoteNav = () => {
        const on = useRemoteHostsFlag();
        return <output data-testid="remote-nav">{String(on)}</output>;
    };

    const renderBoth = async () => {
        render(
            <MemoryRouter>
                <FeatureFlagsProvider>
                    <PowerUpsMenu anchorEl={document.body} onClose={vi.fn()} />
                    <section aria-label="page"><GlobalExperimentalFeatures /></section>
                    <RemoteNav />
                </FeatureFlagsProvider>
            </MemoryRouter>,
        );
        await screen.findByText(/^system\.experimentalFeatures\.remoteHosts$/, { selector: 'section *' });
    };
    const gearSwitch = () => screen.getByRole('switch', { name: 'system.experimentalFeatures.remoteHosts' });
    const pageChip = () => within(document.getElementById('experimental-feature-remote_hosts')!).getByRole('button');

    it('lists Remote in the gear, next to every other flag', async () => {
        await renderBoth();
        for (const p of POWER_UPS) {
            expect(screen.getByRole('switch', { name: p.nameKey ?? p.name })).toBeInTheDocument();
        }
        expect(gearSwitch()).not.toBeChecked();
        expect(pageChip()).toHaveTextContent('common.off');
    });

    it('a page toggle shows in the gear and the nav at once', async () => {
        await renderBoth();
        expect(screen.getByTestId('remote-nav')).toHaveTextContent('false');
        await act(async () => { fireEvent.click(pageChip()); });
        expect(setScenarioFlag).toHaveBeenCalledWith('_global', 'remote_hosts', true);
        expect(gearSwitch()).toBeChecked();
        expect(screen.getByTestId('remote-nav')).toHaveTextContent('true');
    });

    it('a gear toggle shows on the page at once, with no reload', async () => {
        await renderBoth();
        const reads = getScenarioFlag.mock.calls.length;
        await act(async () => { fireEvent.click(gearSwitch()); });
        expect(pageChip()).toHaveTextContent('common.on');
        await act(async () => { fireEvent.click(gearSwitch()); });
        expect(pageChip()).toHaveTextContent('common.off');
        expect(server.remote_hosts).toBe(false);
        expect(getScenarioFlag.mock.calls.length).toBe(reads);
    });

    it('a rejected write puts the switch back in both places', async () => {
        await renderBoth();
        setScenarioFlag.mockResolvedValueOnce({ success: false });
        vi.spyOn(console, 'error').mockImplementation(() => {});
        await act(async () => { fireEvent.click(gearSwitch()); });
        expect(gearSwitch()).not.toBeChecked();
        expect(pageChip()).toHaveTextContent('common.off');
    });
});
