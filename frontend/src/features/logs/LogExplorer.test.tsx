import {cleanup, fireEvent, render, screen, waitFor} from '@testing-library/react';
import {MemoryRouter} from 'react-router-dom';
import {afterEach, expect, it, vi} from 'vitest';
import {TeamScopeProvider} from '@/services/scopeApi';
import LogExplorer from './LogExplorer';

const {get, stats} = vi.hoisted(() => ({get: vi.fn(), stats: vi.fn()}));
vi.mock('@/services/openapi', () => ({
    controlApi: (fn: (client: unknown) => unknown) => fn({GET: get}),
    getControlApiClient: async () => ({GET: get}),
    getControlApiHeaders: async () => ({}),
}));
vi.mock('@/services/api', () => ({api: {getUsageStats: stats}}));
vi.mock('react-i18next', async (original) => ({
    ...(await original<typeof import('react-i18next')>()),
    useTranslation: () => ({t: (key: string, options?: {defaultValue?: string}) => options?.defaultValue ?? key}),
}));

afterEach(cleanup);

it('keeps the team across requests, HTTP logs, usage and the dashboard link', async () => {
    get.mockImplementation(async (path: string) => path.endsWith('/usage/stats') ? {data: []}
        : path.endsWith('/http-logs') ? {logs: []} : {response: {ok: true}, data: {requests: []}});
    stats.mockResolvedValue({data: []});
    render(<MemoryRouter><TeamScopeProvider teamId="a" scenario="team"><LogExplorer scenario="team" /></TeamScopeProvider></MemoryRouter>);
    await waitFor(() => expect(get).toHaveBeenCalledTimes(1));
    expect(get.mock.calls[0][0]).toBe('/api/v2/teams/{team_id}/requests');
    expect(get.mock.calls[0][1].params.path.team_id).toBe('a');
    fireEvent.click(screen.getByRole('tab', {name: 'HTTP requests'}));
    await waitFor(() => expect(get).toHaveBeenCalledTimes(2));
    expect(get.mock.calls[1][0]).toBe('/api/v2/teams/{team_id}/http-logs');
    expect(get.mock.calls[1][1].params.path.team_id).toBe('a');
    fireEvent.click(screen.getByRole('tab', {name: 'Usage'}));
    expect(await screen.findByRole('link', {name: 'Open in Dashboard'})).toHaveAttribute('href', '/dashboard/today?user=team%3Aa');
    expect(get.mock.calls[2][0]).toBe('/api/v2/teams/{team_id}/usage/stats');
    expect(get.mock.calls[2][1].params.path.team_id).toBe('a');
    expect(get.mock.calls[2][1].params.query).not.toHaveProperty('scenario');
    expect(stats).not.toHaveBeenCalled();
});
