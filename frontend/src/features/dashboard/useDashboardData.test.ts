import { act, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { useDashboardData, type TimeRange } from './useDashboardData';

const { stats, timeSeries, scenarios, providers } = vi.hoisted(() => ({
    stats: vi.fn(), timeSeries: vi.fn(), scenarios: vi.fn(), providers: vi.fn(),
}));
vi.mock('./usageScope', () => ({ scopedUsage: { stats, timeSeries } }));
vi.mock('./usageTokens', () => ({ loadUsageTokens: async () => [] }));
vi.mock('@/services/api', () => ({ default: { getProviders: providers, getUsageStats: scenarios } }));
vi.mock('@/contexts/TeamContext', () => ({ useLocalTeams: () => [] }));

const rows = [
    { provider_uuid: 'a', model: 'first', total_input_tokens: 5 },
    { provider_uuid: 'b', model: 'second', total_input_tokens: 10 },
];

beforeEach(() => {
    vi.useFakeTimers();
    stats.mockResolvedValue({ data: rows });
    timeSeries.mockResolvedValue({ data: [] });
    scenarios.mockResolvedValue({ data: [] });
    providers.mockResolvedValue({ success: true, data: [{ uuid: 'a', name: 'A' }, { uuid: 'b', name: 'B' }] });
});
afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
    vi.clearAllMocks();
});

it('retains sibling options and queries a new range once with the original account and agent', async () => {
    const { result, rerender } = renderHook((timeRange: TimeRange) => useDashboardData({
        timeRange, initialUser: 'team:west:key', initialScenario: 'codex',
    }), { initialProps: 'today' as TimeRange });
    await act(async () => {});
    stats.mockResolvedValueOnce({ data: [rows[0]] });
    await act(async () => {
        result.current.setSelectedModel('first');
        result.current.setSelectedProvider('a');
    });
    expect(result.current.modelOptions).toEqual(['second', 'first']);
    expect(result.current.groupedProviderOptions[0].providers.map(p => p.uuid)).toEqual(['a', 'b']);
    stats.mockClear();
    await act(async () => { rerender('7d'); });
    expect(stats).toHaveBeenCalledOnce();
    const [query] = stats.mock.calls[0];
    expect(query).toMatchObject({ team_id: 'west', user_id: 'key', scenario: 'codex' });
    expect(query).not.toHaveProperty('model');
    expect(query).not.toHaveProperty('provider');
});

it('refreshes usage and heatmap together without fetching metadata on every tick', async () => {
    const { result } = renderHook(() => useDashboardData({ timeRange: 'today' }));
    await act(async () => { result.current.setAutoRefresh(true); });
    const hidden = vi.spyOn(document, 'hidden', 'get').mockReturnValue(true);
    document.dispatchEvent(new Event('visibilitychange'));
    await act(() => vi.advanceTimersByTimeAsync(60000));
    expect(stats).toHaveBeenCalledOnce();
    hidden.mockReturnValue(false);
    document.dispatchEvent(new Event('visibilitychange'));
    await act(() => vi.advanceTimersByTimeAsync(60000));
    expect(stats).toHaveBeenCalledTimes(2);
    expect(timeSeries).toHaveBeenCalledTimes(2);
    expect(result.current.heatmapRefresh).toBe(1);
    expect(providers).toHaveBeenCalledOnce();
    expect(scenarios).toHaveBeenCalledOnce();
    await act(async () => { result.current.handleRefresh(); });
    expect(providers).toHaveBeenLastCalledWith({ fresh: true });
    expect(result.current.heatmapRefresh).toBe(2);
});
