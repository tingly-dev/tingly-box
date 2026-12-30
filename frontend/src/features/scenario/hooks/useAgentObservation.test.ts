import {act, cleanup, renderHook, waitFor} from '@testing-library/react';
import {afterEach, expect, it, vi} from 'vitest';
import {teamApi} from '@/services/teamApi';
import {useAgentObservation} from './useAgentObservation';

vi.mock('@/services/teamApi', () => ({teamApi: {getActivity: vi.fn()}}));
vi.mock('@/services/api', () => ({api: {}}));
import {teamScope, useScopeApi} from '@/services/scopeApi';
vi.mock('@/services/scopeApi', async (orig) => ({
    ...(await orig<typeof import('@/services/scopeApi')>()), useScopeApi: vi.fn(),
}));

afterEach(cleanup);

it('fetches one summary per switch and ignores stale replies', async () => {
    const pending = Promise.withResolvers<unknown>();
    const activity = vi.mocked(teamApi.getActivity);
    activity.mockReturnValueOnce(pending.promise).mockResolvedValueOnce({
        last_request_at: '2026-03-01T12:00:00Z', request_count: 5, error_count: 1,
    });
    vi.mocked(useScopeApi).mockReturnValue(teamScope('default-id', 'team'));
    const {result, rerender} = renderHook(() => useAgentObservation('team'));
    vi.mocked(useScopeApi).mockReturnValue(teamScope('other-id', 'team:other-id', 'remote'));
    rerender();
    await waitFor(() => expect(result.current.data?.requestsToday).toBe(5));
    await act(async () => {
        pending.resolve({last_request_at: null, request_count: 0, error_count: 0});
        await pending.promise;
    });
    expect(result.current.data).toEqual({
        lastRequestAt: '2026-03-01T12:00:00Z', requestsToday: 5, errorsToday: 1,
    });
    expect(activity.mock.calls.map(([id]) => id)).toEqual(['default-id', 'other-id']);
    expect(activity.mock.calls[1][1]._background).toBe('1');
});
