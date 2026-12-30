import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import DashboardFilterBar from './DashboardFilterBar';
import type { UsageIdentity } from './useDashboardData';

vi.mock('@/contexts/TeamContext', () => {
    const teams = [{ id: 'team-p', name: 'Platform' }, { id: 'team-d', name: 'Design' }];
    return { useTeamContext: () => ({ teams }), useLocalTeams: () => teams };
});
vi.mock('react-i18next', async (importOriginal) => ({
    ...(await importOriginal<typeof import('react-i18next')>()),
    useTranslation: () => ({
        t: (key: string, options?: Record<string, unknown>) =>
            key === 'dashboard.overview.scopeTeam' ? `Whole team · ${options?.team}` : String(options?.defaultValue ?? key),
    }),
}));

afterEach(cleanup);

const identities: UsageIdentity[] = [
    { userId: 'admin', label: 'Main account', type: 'owner', enabled: true },
    { userId: 'user-ci', label: 'Platform CI', type: 'sharing_key', enabled: true, teamId: 'team-p' },
];

const renderBar = (props: Partial<React.ComponentProps<typeof DashboardFilterBar>> = {}) => render(
    <DashboardFilterBar
        providerGroups={[]}
        modelOptions={[]}
        usageIdentities={identities}
        selectedProvider="all"
        onProviderChange={() => {}}
        selectedModel="all"
        onModelChange={() => {}}
        selectedUser="all"
        onUserChange={() => {}}
        selectedIdentityLabel="All"
        scenarioOptions={[]}
        selectedScenario="all"
        onScenarioChange={() => {}}
        hasActiveFilters={false}
        onClearFilters={() => {}}
        autoRefresh={false}
        onAutoRefreshChange={() => {}}
        refreshing={false}
        onRefresh={() => {}}
        timeRange="today"
        onTimeRangeChange={() => {}}
        {...props}
    />,
);

describe('DashboardFilterBar', () => {
    it('offers a whole Team as a scope above its keys', () => {
        const onUserChange = vi.fn();
        renderBar({ onUserChange });
        fireEvent.mouseDown(screen.getAllByRole('combobox')[3]);
        const menu = within(screen.getByRole('listbox'));
        // Only Teams that have keys get an entry.
        expect(menu.queryByText('Whole team · Design')).toBeNull();
        fireEvent.click(menu.getByText('Whole team · Platform'));
        expect(onUserChange).toHaveBeenCalledWith('team:team-p');
    });

    it('picks the time range from segments, not a menu', () => {
        const onTimeRangeChange = vi.fn();
        renderBar({ onTimeRangeChange });
        fireEvent.click(screen.getByRole('button', { name: 'dashboard.overview.rangeShort.7d' }));
        expect(onTimeRangeChange).toHaveBeenCalledWith('7d');
    });

    it('shows today, yesterday and 7 days as segments; the rest sit behind More', () => {
        const onTimeRangeChange = vi.fn();
        renderBar({ onTimeRangeChange });
        for (const key of ['range.today', 'range.yesterday', 'rangeShort.7d']) {
            expect(screen.getByRole('button', { name: `dashboard.overview.${key}` })).toBeTruthy();
        }
        expect(screen.queryByRole('button', { name: 'dashboard.overview.rangeShort.30d' })).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: /More/ }));
        const menu = within(screen.getByRole('menu'));
        expect(menu.getAllByRole('menuitem').map((item) => item.textContent)).toEqual([
            'dashboard.overview.rangeShort.3d',
            'dashboard.overview.rangeShort.30d',
            'dashboard.overview.rangeShort.90d',
        ]);
        fireEvent.click(menu.getByText('dashboard.overview.rangeShort.30d'));
        expect(onTimeRangeChange).toHaveBeenCalledWith('30d');
    });

    it('labels More with the chosen range when it is not a segment', () => {
        renderBar({ timeRange: '90d' });
        const moreButton = screen.getByRole('button', { name: 'dashboard.overview.rangeShort.90d' });
        expect(moreButton.getAttribute('aria-haspopup')).toBe('menu');
        expect(moreButton.getAttribute('aria-pressed')).toBe('true');
        for (const key of ['range.today', 'range.yesterday', 'rangeShort.7d']) {
            expect(screen.getByRole('button', { name: `dashboard.overview.${key}` }).getAttribute('aria-pressed')).toBe('false');
        }
    });
});

it('keeps the recorded team when drilling down to one of its keys', () => {
    const onUserChange = vi.fn();
    renderBar({ selectedUser: 'team:team-p', onUserChange });
    fireEvent.mouseDown(screen.getAllByRole('combobox')[3]);
    fireEvent.click(within(screen.getByRole('listbox')).getByText('Platform CI · Platform'));
    expect(onUserChange).toHaveBeenCalledWith('team:team-p:user-ci');
});

it('retains the selected team when it no longer has a key', () => {
    renderBar({ selectedUser: 'team:team-d', selectedIdentityLabel: 'Whole team · Design' });
    fireEvent.mouseDown(screen.getAllByRole('combobox')[3]);
    expect(within(screen.getByRole('listbox')).getByText('Whole team · Design')).toHaveAttribute('aria-selected', 'true');
});
