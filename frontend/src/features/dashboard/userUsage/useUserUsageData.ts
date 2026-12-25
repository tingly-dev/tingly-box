import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { computeUsageSummary } from '../RosterAxis';
import { orderTeams } from '@/utils/team';
import type { AggregatedStat } from '../ServiceStatsTable';
import { teamApi } from '@/services/teamApi';
import { loadUsageTokens } from '../usageTokens';
import { useLocalTeams } from '@/contexts/TeamContext';
import { usageAccountLabel } from '@/utils/usageAccountLabel';
import { buildTimeParams } from './userUsageModel';
import type { APITokenInfo, TimeRange, UserUsageRow } from './userUsageModel';

// The API returns one bucket for each (recorded team, account) pair. Never
// infer historical ownership from the key's current team or its display name.
async function loadTeamUsage(params: ReturnType<typeof buildTimeParams>, teamId?: string) {
    const rows: AggregatedStat[] = [];
    const limit = 1000;
    const pairs = new Set<string>();
    for (;;) {
        const result = await teamApi.memberUsageStats(teamId, { ...params, group_by: 'team_user', limit, offset: rows.length });
        if (!Array.isArray(result?.data)) {
            throw new Error(result?.error || 'Unable to load team usage');
        }
        // A server without this grouping falls back to model rows. Never
        // continue paging an endpoint that ignores offset.
        for (const row of result.data as AggregatedStat[]) {
            const pair = JSON.stringify([row.key, row.user_id]);
            if (pairs.has(pair) || (row.model && row.model === row.key)) throw new Error('Invalid team usage response');
            pairs.add(pair);
            rows.push(row);
        }
        if (result.data.length < limit) return rows;
    }
}

function aggregate(items: AggregatedStat[]) {
    const totals = computeUsageSummary(items);
    return {
        request_count: totals.requests, total_tokens: totals.tokens,
        total_input_tokens: totals.inputTokens, total_output_tokens: totals.outputTokens,
        cache_read_tokens: totals.cacheTokens, cache_write_tokens: totals.cacheWriteTokens,
        reasoning_tokens: items.reduce((sum, row) => sum + (row.reasoning_tokens ?? 0), 0),
        error_count: totals.errors, error_rate: totals.requests ? totals.errors / totals.requests : 0,
    };
}

export function useUserUsageData(range: TimeRange, teamId?: string) {
    const { t } = useTranslation();
    const teams = useLocalTeams();
    const [tokens, setTokens] = useState<APITokenInfo[]>([]);
    const [userStats, setUserStats] = useState<AggregatedStat[]>([]);
    const [modelRoster, setModelRoster] = useState<AggregatedStat[]>([]);
    const [providerRoster, setProviderRoster] = useState<AggregatedStat[]>([]);
    const [loading, setLoading] = useState(true);
    const [refreshing, setRefreshing] = useState(false);
    const [error, setError] = useState('');
    const requestSeq = useRef(0);

    const loadRosters = useCallback(async (selectedRange: TimeRange, manual = false) => {
        const seq = ++requestSeq.current;
        if (manual) setRefreshing(true);
        else {
            setLoading(true);
            setTokens([]);
            setUserStats([]);
            setModelRoster([]);
            setProviderRoster([]);
        }
        setError('');
        try {
            const timeParams = buildTimeParams(selectedRange);
            const [tokensResult, userStatsResult, modelStatsResult, providerStatsResult] = await Promise.all([
                loadUsageTokens(),
                loadTeamUsage(timeParams, teamId),
                teamApi.memberUsageStats(teamId, {
                    ...timeParams,
                    group_by: 'model',
                    sort_by: 'total_tokens',
                    sort_order: 'desc',
                    limit: 1000,
                }),
                teamApi.memberUsageStats(teamId, {
                    ...timeParams,
                    group_by: 'provider',
                    sort_by: 'total_tokens',
                    sort_order: 'desc',
                    limit: 200,
                }),
            ]);
            if (seq !== requestSeq.current) return;
            for (const result of [modelStatsResult, providerStatsResult]) {
                if (!Array.isArray(result?.data)) throw new Error(result?.error || 'Unable to load team usage');
            }
            const sharingUsers: APITokenInfo[] = tokensResult
                .filter((token: APITokenInfo) => token.user_id !== 'admin')
                .map((token: APITokenInfo) => ({ ...token, account_type: 'sharing' }));
            setTokens([
                {
                    key_id: 'primary-account',
                    user_id: 'admin',
                    display_name: '',
                    enabled: true,
                    account_type: 'primary',
                },
                ...sharingUsers,
            ]);
            setUserStats(userStatsResult);
            setModelRoster(modelStatsResult.data);
            setProviderRoster(providerStatsResult.data);
        } catch (loadError) {
            if (seq === requestSeq.current) {
                setError(loadError instanceof Error ? loadError.message : 'Unable to load team usage');
            }
        } finally {
            if (seq === requestSeq.current) {
                setLoading(false);
                setRefreshing(false);
            }
        }
    }, [teamId]);

    useEffect(() => {
        loadRosters(range);
    }, [loadRosters, range]);

    const { rows, teamRoster } = useMemo(() => {
        const registered = new Map(tokens.map(token => [token.user_id, token]));
        const byUser = new Map<string, AggregatedStat[]>();
        const byTeam = new Map<string, AggregatedStat[]>(orderTeams(teams).map(team => [team.id, []]));
        for (const stat of userStats) {
            const user = stat.user_id;
            if (!user || (teamId && stat.key !== teamId)) continue;
            // Deleting a key must not remove its usage from historical totals.
            if (!registered.has(user)) {
                registered.set(user, {key_id: '', user_id: user, display_name: user, enabled: false, team_id: teamId});
            }
            const accounts = byUser.get(user) ?? [];
            accounts.push(stat);
            byUser.set(user, accounts);
            // Primary and historical requests without a visible team still
            // count towards the all-accounts total, never the default team.
            const key = byTeam.has(stat.key) ? stat.key : '';
            const bucket = byTeam.get(key) ?? [];
            bucket.push(stat);
            byTeam.set(key, bucket);
        }
        const rows: UserUsageRow[] = [];
        for (const token of registered.values()) {
            const stats = byUser.get(token.user_id) ?? [];
            if (teamId && token.team_id !== teamId && !stats.length) continue;
            const team_id = teamId ?? token.team_id;
            rows.push({
                ...token, team_id,
                display_name: token.account_type === 'primary'
                    ? t('dashboard.userUsage.primaryAccount', { defaultValue: 'Primary account' })
                    : usageAccountLabel(token.display_name, team_id, teams),
                ...aggregate(stats),
            });
        }
        const names = new Map(teams.map(team => [team.id, team.name || team.slug]));
        const teamRoster = Array.from(byTeam, ([key, stats]) => ({
            key, name: names.get(key) ?? t('dashboard.userUsage.unassigned', { defaultValue: 'Unassigned' }),
            ...aggregate(stats),
        }));
        return { rows, teamRoster };
    }, [t, teamId, teams, tokens, userStats]);

    const tokenByUserID = useMemo(
        () => new Map(tokens.map((token) => [token.user_id, token])),
        [tokens],
    );
    const accountDisplayName = useCallback((userID: string) => {
        const token = tokenByUserID.get(userID);
        if (token?.account_type === 'primary') {
            return t('dashboard.userUsage.primaryAccount', { defaultValue: 'Primary account' });
        }
        return token ? usageAccountLabel(token.display_name || userID, teamId ?? token.team_id, teams) : userID;
    }, [t, teamId, teams, tokenByUserID]);

    return {
        loadRosters,
        rows,
        teamRoster,
        modelRoster,
        providerRoster,
        loading,
        refreshing,
        error,
        accountDisplayName,
    };
}
