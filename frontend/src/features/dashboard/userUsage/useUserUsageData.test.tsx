import { renderHook, waitFor, cleanup } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { useUserUsageData } from './useUserUsageData';
import { accountKey, accountSearchText, fetchModelsForAccount } from './userUsageModel';

const state = vi.hoisted(() => ({teams: [{id: 'a', name: 'Project A'}, {id: 'b', name: 'Project B'}]}));
vi.mock('@/contexts/TeamContext', () => ({useTeamContext: () => state, useLocalTeams: () => state.teams}));
vi.mock('react-i18next', () => ({useTranslation: () => ({t: (_: string, options: {defaultValue: string}) => options.defaultValue})}));
// Member usage and the key roster are Team's (T6); the test keeps one
// stats function, called with the Team the path names as team_id.
const mocked = vi.hoisted(() => ({ listTeamKeys: vi.fn(), getUsageStats: vi.fn() }));
vi.mock('@/services/api', () => ({ default: { listTeamKeys: (_team: unknown, params: unknown) => mocked.listTeamKeys(params) } }));
vi.mock('@/services/teamApi', () => ({ teamApi: { memberUsageStats: (team_id: string | undefined, query: object) => mocked.getUsageStats({ ...query, team_id }) } }));
const api = { listTeamKeys: mocked.listTeamKeys, getUsageStats: mocked.getUsageStats };

afterEach(cleanup);
beforeEach(() => {
    vi.clearAllMocks();
    state.teams = [{id: 'a', name: 'Project A'}, {id: 'b', name: 'Project B'}];
    vi.mocked(api.listTeamKeys).mockResolvedValue({success: true, data: {tokens: [
        {key_id: '1', user_id: 'user-a', display_name: 'alex', team_id: 'a', enabled: true},
        {key_id: '2', user_id: 'user-b', display_name: 'alex', team_id: 'b', enabled: true},
    ]}});
    vi.mocked(api.getUsageStats).mockImplementation(async (params) => ({data: params?.group_by === 'team_user' ? [
        {key: 'a', user_id: 'user-a', request_count: 11},
        {key: 'b', user_id: 'user-b', request_count: 22},
    ] : []}));
});

describe('Team-qualified usage accounts', () => {
    it('labels lists and drilldowns while preserving independent counts and user filters', async () => {
        const {result, rerender} = renderHook(() => useUserUsageData('7d'));
        await waitFor(() => expect(result.current.loading).toBe(false));
        const a = result.current.rows.find((r) => r.user_id === 'user-a')!;
        const b = result.current.rows.find((r) => r.user_id === 'user-b')!;
        expect(a.display_name).toBe('alex · Project A');
        expect(b.display_name).toBe('alex · Project B');
        expect(a.request_count).toBe(11); expect(b.request_count).toBe(22);
        expect(accountKey(a)).not.toBe(accountKey(b));
        expect(accountSearchText(b).join(' ')).toContain('Project B');
        expect(result.current.accountDisplayName('user-b')).toBe('alex · Project B');
        expect(result.current.accountDisplayName('admin')).toBe('Primary account');
        expect(result.current.accountDisplayName('deleted-user')).toBe('deleted-user');
        await fetchModelsForAccount(b, '7d');
        expect(api.getUsageStats).toHaveBeenLastCalledWith(expect.objectContaining({user_id: 'user-b', group_by: 'model'}));
        state.teams = [{id: 'a', name: 'new-project'}, {id: 'b', name: 'Project B'}];
        rerender();
        expect(result.current.accountDisplayName('user-a')).toBe('alex · new-project');
        expect(result.current.rows.find((r) => r.user_id === 'user-a')?.display_name).toBe('alex · new-project');
    });
});

it('keeps a moved key in each recorded team once, including later pages and the unassigned primary', async () => {
    const token = { key_id: '3', user_id: 'same', display_name: 'alex', team_id: 'b', enabled: true };
    vi.mocked(api.listTeamKeys).mockImplementation(async ({ offset } = {}) => ({ success: true, data: {
        tokens: offset ? [token] : [{ ...token, user_id: 'idle' }], total: 2,
    }}));
    const stat = { user_id: 'same', total_input_tokens: 5, total_output_tokens: 3, cache_read_tokens: 2, request_count: 1 };
    vi.mocked(api.getUsageStats).mockImplementation(async (params) => ({ data: params?.group_by === 'team_user' ? [
        { ...stat, key: 'a' }, { ...stat, key: 'b', request_count: 3 }, { ...stat, key: '', user_id: 'admin' },
    ] : [] }));
    const {result} = renderHook(() => useUserUsageData('7d'));
    await waitFor(() => expect(result.current.loading).toBe(false));
    expect(result.current.rows.map(r => r.request_count)).toEqual([1, 0, 4]);
    expect(result.current.teamRoster.map(r => [r.key, r.request_count])).toEqual([['a', 1], ['b', 3], ['', 1]]);
    for (const rows of [result.current.rows, result.current.teamRoster]) {
        expect(rows.reduce((sum, r) => sum + r.cache_read_tokens!, 0)).toBe(6);
    }
});

it('includes the last stats page before computing totals, shares or search results', async () => {
    const tokens = Array.from({length: 1001}, (_, i) => ({user_id: `u${i}`, team_id: 'a', display_name: 'same'}));
    vi.mocked(api.listTeamKeys).mockResolvedValue({success: true, data: {tokens}});
    vi.mocked(api.getUsageStats).mockImplementation(async ({group_by, offset = 0, limit = 1000} = {}) => ({
        data: group_by === 'team_user' ? tokens.slice(offset, offset + limit).map(token => ({
            key: 'a', user_id: token.user_id, request_count: 2, total_input_tokens: 3, total_output_tokens: 4,
            cache_read_tokens: 2, cache_write_tokens: 7, error_count: 1,
        })) : [],
    }));
    const {result} = renderHook(() => useUserUsageData('today'));
    await waitFor(() => expect(result.current.loading).toBe(false));
    expect(result.current.teamRoster[0]).toMatchObject({request_count: 2002, total_tokens: 9009, error_rate: 0.5, cache_write_tokens: 7007});
    expect(result.current.rows.reduce((sum, row) => sum + row.total_tokens, 0)).toBe(9009);
});


it('does not show old totals or treat a failed provider load as an empty range', async () => {
    const { result, rerender } = renderHook((range: 'today' | '7d') => useUserUsageData(range), { initialProps: 'today' as 'today' | '7d' });
    await waitFor(() => expect(result.current.loading).toBe(false));
    expect(result.current.rows.length).toBeGreaterThan(0);
    vi.mocked(api.getUsageStats).mockImplementation(async params => params?.group_by === 'provider'
        ? { success: false, error: 'provider failed' } : { data: [] });
    rerender('7d');
    expect(result.current.loading).toBe(true);
    await waitFor(() => expect(result.current.error).toBe('provider failed'));
    expect(result.current.rows).toEqual([]);
});

it('keeps usage from removed keys in the recorded team without counting them as registered', async () => {
    vi.mocked(api.getUsageStats).mockImplementation(async params => ({data: params?.group_by === 'team_user' ? [
        {key: 'a', user_id: 'removed', request_count: 7},
        {key: 'b', user_id: 'removed', request_count: 11},
    ] : []}));
    const {result} = renderHook(() => useUserUsageData('today', 'a'));
    await waitFor(() => expect(result.current.loading).toBe(false));
    expect(result.current.rows.find(row => row.user_id === 'removed')).toMatchObject({
        team_id: 'a', request_count: 7, enabled: false, key_id: '',
    });
    expect(result.current.teamRoster.find(team => team.key === 'a')?.request_count).toBe(7);
});
