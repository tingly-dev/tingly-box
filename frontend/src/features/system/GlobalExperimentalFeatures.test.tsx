// The gear's Power-ups popover (canonical) and System → Experimental (the same
// PowerUpsList, inline) share one registry and one FeatureFlagsContext state:
// a switch in either shows in the other at once.
import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom';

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
import ExperimentalPage from './ExperimentalPage';
import { useRemoteHostsFlag } from '@/features/remoteHosts/useRemoteHosts';

const REMOTE = 'system.experimentalFeatures.remoteHosts';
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
    vi.restoreAllMocks();
});

const RemoteNav = () => <output data-testid="remote-nav">{String(useRemoteHostsFlag())}</output>;
const Location = () => {
    const { pathname, search } = useLocation();
    return <output data-testid="location">{pathname + search}</output>;
};

const renderApp = async (url = '/system/experimental', menu = true) => {
    render(
        <MemoryRouter initialEntries={[url]}>
            <FeatureFlagsProvider>
                {menu && <PowerUpsMenu anchorEl={document.body} onClose={vi.fn()} />}
                <Routes>
                    <Route path="/system/experimental" element={<main><ExperimentalPage /></main>} />
                    <Route path="*" element={null} />
                </Routes>
                <RemoteNav />
                <Location />
            </FeatureFlagsProvider>
        </MemoryRouter>,
    );
    await screen.findAllByRole('switch', { name: REMOTE });
};
const popover = () => screen.getByRole('tooltip');
const page = () => screen.getByRole('main');
const gearSwitch = () => within(popover()).getByRole('switch', { name: REMOTE });
const pageSwitch = () => within(page()).getByRole('switch', { name: REMOTE });

describe('gear popover and Experimental page share the switches', () => {
    it('lists Remote in the gear, next to every other flag', async () => {
        await renderApp();
        for (const p of POWER_UPS) {
            expect(within(popover()).getByRole('switch', { name: p.nameKey ?? p.name })).toBeInTheDocument();
        }
        expect(gearSwitch()).not.toBeChecked();
        expect(pageSwitch()).not.toBeChecked();
    });

    it('a page toggle shows in the gear and the nav at once', async () => {
        await renderApp();
        expect(screen.getByTestId('remote-nav')).toHaveTextContent('false');
        await act(async () => { fireEvent.click(pageSwitch()); });
        expect(setScenarioFlag).toHaveBeenCalledWith('_global', 'remote_hosts', true);
        expect(gearSwitch()).toBeChecked();
        expect(screen.getByTestId('remote-nav')).toHaveTextContent('true');
    });

    it('a gear toggle shows on the page at once, with no reload', async () => {
        await renderApp();
        const reads = getScenarioFlag.mock.calls.length;
        await act(async () => { fireEvent.click(gearSwitch()); });
        expect(pageSwitch()).toBeChecked();
        await act(async () => { fireEvent.click(gearSwitch()); });
        expect(pageSwitch()).not.toBeChecked();
        expect(server.remote_hosts).toBe(false);
        expect(getScenarioFlag.mock.calls.length).toBe(reads);
    });

    it('a rejected write puts the switch back in both places', async () => {
        await renderApp();
        setScenarioFlag.mockResolvedValueOnce({ success: false });
        vi.spyOn(console, 'error').mockImplementation(() => {});
        await act(async () => { fireEvent.click(gearSwitch()); });
        expect(gearSwitch()).not.toBeChecked();
        expect(pageSwitch()).not.toBeChecked();
    });

    it('the popover links to the settings page', async () => {
        await renderApp('/dashboard');
        fireEvent.click(within(popover()).getByRole('button', { name: 'scenarioOverview.powerUps.openSettings' }));
        expect(screen.getByTestId('location')).toHaveTextContent('/system/experimental');
    });
});

describe('Experimental settings page', () => {
    it('is the gear list inline, says where the switches live, and has no other toggles', async () => {
        await renderApp('/system/experimental', false);
        expect(within(page()).getByRole('heading', { name: 'scenarioOverview.powerUps.title' })).toBeInTheDocument();
        expect(within(page()).getByText('system.experimentalFeatures.gearNote')).toBeInTheDocument();
        // One switch per row (VModel + the registry), and no On/Off chips.
        expect(within(page()).getAllByRole('switch')).toHaveLength(POWER_UPS.length + 1);
        expect(within(page()).queryByText('common.on')).toBeNull();
    });

    it('marks the row a gated page asked for and goes back once it is on', async () => {
        await renderApp('/system/experimental?feature=guardrails&returnTo=%2Fguardrails', false);
        expect(within(page()).getByText('system.experimentalFeatures.requiredMessage')).toBeInTheDocument();
        const row = document.getElementById('experimental-feature-guardrails')!;
        expect(getComputedStyle(row).borderLeftColor).not.toBe('transparent');
        await act(async () => {
            fireEvent.click(within(row).getByRole('switch', { name: 'system.experimentalFeatures.guardrails' }));
        });
        expect(server.guardrails).toBe(true);
        expect(screen.getByTestId('location')).toHaveTextContent('/guardrails');
    });
});
