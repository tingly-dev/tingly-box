import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { afterEach, expect, it, vi } from 'vitest';
import UserUsagePage from './UserUsagePage';

vi.mock('react-i18next', async (original) => ({
    ...(await original<Record<string, unknown>>()),
    useTranslation: () => ({ t: (key: string) => key }),
}));
vi.mock('@/contexts/TeamContext', () => {
    const teams = [{ id: 'a', name: 'Alpha' }, { id: 'b', name: 'Beta' }];
    return { useTeamContext: () => ({ teams, loading: false }), useLocalTeams: () => teams };
});
// Member usage and the key roster are Team's (T6); the test keeps one
// stats function, called with the Team the path names as team_id.
const mocked = vi.hoisted(() => ({ listTeamKeys: vi.fn(), getUsageStats: vi.fn() }));
vi.mock('@/services/api', () => ({ default: { listTeamKeys: (_team: unknown, params: unknown) => mocked.listTeamKeys(params) } }));
vi.mock('@/services/teamApi', () => ({ teamApi: { memberUsageStats: (team_id: string | undefined, query: object) => mocked.getUsageStats({ ...query, team_id }) } }));
const api = { listTeamKeys: mocked.listTeamKeys, getUsageStats: mocked.getUsageStats };
afterEach(cleanup);

it('switches dimensions without changing totals, then drills into just the selected team', async () => {
    const tokens = ['a', 'b'].map(id => ({ user_id: id, team_id: id, display_name: 'Alex', enabled: true }));
    vi.mocked(api.listTeamKeys).mockResolvedValue({ success: true, data: { tokens } });
    vi.mocked(api.getUsageStats).mockImplementation(async ({ group_by, team_id } = {}) => ({
        data: group_by === 'team_user' ? tokens.filter(t => !team_id || t.team_id === team_id).map(t => ({
            key: t.team_id, user_id: t.user_id, request_count: 1, total_input_tokens: 10, total_output_tokens: 5,
        })) : [],
    }));
    render(<MemoryRouter initialEntries={['/dashboard/users?range=7d']}>
        <Routes><Route path="/dashboard/users/:teamId?" element={<UserUsagePage />} /></Routes>
    </MemoryRouter>);
    const table = () => within(screen.getAllByRole('table')[0]);
    const toggle = (mode: string) => screen.getByRole('button', { name: `dashboard.userUsage.by${mode}` });
    await screen.findAllByText('Alex · Alpha');
    expect(toggle('Account')).toHaveAttribute('aria-pressed', 'true');
    expect(screen.getByText('30')).toBeInTheDocument();
    fireEvent.click(toggle('Team'));
    expect(table().getAllByText('50.0%')).toHaveLength(2);
    expect(screen.getByText('30')).toBeInTheDocument();
    fireEvent.click(toggle('Account'));
    expect(table().getByText('Alex · Beta')).toBeInTheDocument();
    fireEvent.click(toggle('Team'));
    fireEvent.click(table().getByText('Beta'));
    await screen.findAllByText('Alex · Beta');
    expect(table().queryByText('Alex · Alpha')).toBeNull();
    expect(screen.queryByText('dashboard.userUsage.byTeam')).toBeNull();
    expect(screen.getByRole('link', {name: /viewRequests/})).toHaveAttribute('href', '/dashboard/7d?user=team%3Ab%3Ab&view=requests');
    expect(api.getUsageStats).toHaveBeenCalledWith(expect.objectContaining({team_id: 'b', user_id: 'b', group_by: 'model'}));
});
