import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import DashboardFilterBar from './DashboardFilterBar';
import type { UsageIdentity } from '@/hooks/useDashboardData';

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
});
