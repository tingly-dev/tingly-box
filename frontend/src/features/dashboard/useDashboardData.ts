import { useAutoRefresh } from '@/hooks/useAutoRefresh';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { getTotalTokens } from './chartStyles';
import type { TimeSeriesData } from './TokenHistoryChart/types';
import type { AggregatedStat } from './ServiceStatsTable';
import api from '@/services/api';
import { loadUsageTokens } from './usageTokens';
import { useLocalTeams } from '@/contexts/TeamContext';
import { usageAccountLabel } from '@/utils/usageAccountLabel';
import { toLocalISOString, getLocalMidnight } from '@/utils/datetime';
import { identityQuery, teamScopeId } from './identityScope';
import { scopedUsage } from './usageScope';

export interface Provider {
    uuid: string;
    name: string;
    auth_type?: string;
}

export interface APIToken {
    user_id?: string;
    display_name?: string;
    enabled?: boolean;
    team_id?: string;
}

export interface UsageIdentity {
    userId: string;
    label: string;
    type: 'owner' | 'sharing_key';
    enabled: boolean;
    /** Owning Team of a sharing key; used to group the identity picker by Team. */
    teamId?: string;
}

export type TimeRange = 'today' | 'yesterday' | '3d' | '7d' | '30d' | '90d';

// `5m` is the resolution both one-day charts draw (they bucket to five
// minutes); asking for minute data only made them fold it down themselves.
export const TIME_RANGE_CONFIG: Record<TimeRange, { labelKey: string; days: number; interval: string }> = {
    today: { labelKey: 'dashboard.overview.range.today', days: 1, interval: '5m' },
    yesterday: { labelKey: 'dashboard.overview.range.yesterday', days: 1, interval: '5m' },
    '3d': { labelKey: 'dashboard.overview.range.3d', days: 3, interval: 'day' },
    '7d': { labelKey: 'dashboard.overview.range.7d', days: 7, interval: 'day' },
    '30d': { labelKey: 'dashboard.overview.range.30d', days: 30, interval: 'day' },
    '90d': { labelKey: 'dashboard.overview.range.90d', days: 90, interval: 'day' },
};

export const shortenUserId = (userId: string): string => {
    if (userId.length <= 12) return userId;
    return `${userId.slice(0, 4)}…${userId.slice(-4)}`;
};

export interface DashboardRecordsParams {
    start_time: string;
    end_time: string;
    provider: string;
    model: string;
    user: string;
    /** Agent (usage-record scenario), or 'all'. */
    scenario: string;
}

/** An agent that has usage in the current range, for the Agent filter. */
export interface ScenarioOption {
    scenario: string;
    requests: number;
}

export interface ProviderOptionGroup {
    authType: string;
    label: string;
    providers: Provider[];
}

const MAIN_ACCOUNT_USER_ID = 'admin';

function modelsByUsage(rows: AggregatedStat[]) {
    const usage = new Map<string, number>();
    for (const row of rows) {
        const name = row.model || row.key || 'Unknown';
        usage.set(name, Math.max(usage.get(name) ?? 0, getTotalTokens(row)));
    }
    return Array.from(usage).sort((a, b) => b[1] - a[1]).map(([name]) => name);
}

/**
 * Data layer of the usage dashboard: seq-guarded stat/time-series loads,
 * one-shot filter-option metadata (providers + sharing keys), auto-refresh, and the filter-option
 * snapshots (providers/models currently in the data). Filter/UI state that
 * only shapes rendering (view mode) stays with the page.
 */
export function useDashboardData({
    timeRange,
    initialScenario = 'all',
    initialUser = 'all',
}: {
    timeRange: TimeRange;
    /** Account (a key's user_id or a `team:<id>` scope) to start filtered to — a link from Team usage. */
    initialUser?: string;
    /** Agent to start filtered to (a deep link from an agent page). */
    initialScenario?: string;
}) {
    const { t } = useTranslation();
    const teams = useLocalTeams();

    const [loading, setLoading] = useState(true);
    const [refreshing, setRefreshing] = useState(false);
    const [autoRefresh, setAutoRefresh] = useState(false);
    const [stats, setStats] = useState<AggregatedStat[]>([]);
    const [timeSeries, setTimeSeries] = useState<TimeSeriesData[]>([]);
    const [providers, setProviders] = useState<Provider[]>([]);
    const [tokens, setTokens] = useState<APIToken[]>([]);
    const [providerUuidsInData, setProviderUuidsInData] = useState<Set<string>>(() => new Set());
    const [modelOptions, setModelOptions] = useState<string[]>([]);
    const [selectedProvider, setSelectedProvider] = useState<string>('all');
    const [selectedModel, setSelectedModel] = useState<string>('all');
    const [selectedUser, setSelectedUser] = useState<string>(initialUser);
    const [selectedScenario, setSelectedScenario] = useState<string>(initialScenario);
    const [scenarioOptions, setScenarioOptions] = useState<ScenarioOption[]>([]);
    // Reset range-specific filters before issuing a query. User and agent scopes persist.
    const [filterRange, setFilterRange] = useState(timeRange);
    if (filterRange !== timeRange) {
        setFilterRange(timeRange);
        setSelectedProvider('all');
        setSelectedModel('all');
    }

    // Manual and timed refreshes also update the fixed-window activity heatmap.
    const [heatmapRefresh, setHeatmapRefresh] = useState(0);
    // Full parameter set for the records query (time window + filters),
    // written by loadData after each load. The requests view and the
    // performance card page/query from it themselves; a fresh object per load
    // makes them refetch exactly once per dashboard load.
    const [recordsParams, setRecordsParams] = useState<DashboardRecordsParams | null>(null);

    const buildTimeParams = useCallback((provider: string, model: string, user: string, scenario: string, range: TimeRange) => {
        const now = new Date();
        const config = TIME_RANGE_CONFIG[range];
        const todayStart = getLocalMidnight(now);
        const startTime = new Date(todayStart);
        let endTime: Date;

        if (range === 'today') {
            endTime = now;
        } else if (range === 'yesterday') {
            startTime.setDate(startTime.getDate() - 1);
            endTime = new Date(todayStart);
        } else {
            startTime.setDate(startTime.getDate() - (config.days - 1));
            endTime = new Date(todayStart);
            endTime.setDate(endTime.getDate() + 1);
        }

        const params: Record<string, string> = {
            start_time: toLocalISOString(startTime),
            end_time: toLocalISOString(endTime),
        };
        if (provider && provider !== 'all') {
            params.provider = provider;
        }
        if (model && model !== 'all') {
            params.model = model;
        }
        // One key (user_id) or a whole Team (team_id).
        Object.assign(params, identityQuery(user));
        if (scenario && scenario !== 'all') {
            params.scenario = scenario;
        }
        return params;
    }, []);

    // Monotonic sequence used to drop out-of-order responses when filters
    // change faster than requests complete.
    const requestSeq = useRef(0);

    // Providers and API tokens are filter metadata that doesn't depend on the
    // selected time range or filters — fetch them once (and on manual
    // refresh) instead of on every filter change / auto-refresh tick.
    const loadFilterOptions = useCallback(async (force = false) => {
        try {
            const [providersResult, tokensResult] = await Promise.all([
                api.getProviders({ fresh: force }),
                loadUsageTokens().catch((error) => {
                    console.error('Failed to load dashboard accounts:', error);
                    return null;
                }),
            ]);

            if (providersResult?.success && providersResult?.data) {
                const list: Provider[] = providersResult.data;
                setProviders(list);
                if (list.length) {
                    setSelectedProvider(id => id === 'all' || list.some(p => p.uuid === id) ? id : 'all');
                }
            }
            if (tokensResult) setTokens(tokensResult);
        } catch (error) {
            console.error('Failed to load dashboard filter options:', error);
        }
    }, []);

    const usageIdentities = useMemo<UsageIdentity[]>(() => {
        const keys = new Map<string, UsageIdentity>();
        for (const token of tokens) {
            if (!token.user_id) continue;
            keys.set(token.user_id, {
                userId: token.user_id,
                label: token.display_name?.trim() || t('dashboard.overview.unnamedSharingKey', { defaultValue: 'Unnamed Team Key' }),
                type: 'sharing_key',
                enabled: token.enabled !== false,
                teamId: token.team_id,
            });
        }
        return [
            { userId: MAIN_ACCOUNT_USER_ID, label: t('dashboard.overview.mainAccount', { defaultValue: 'Main account' }), type: 'owner', enabled: true },
            ...Array.from(keys.values()).sort((a, b) => a.label.localeCompare(b.label)),
        ];
    }, [tokens, t]);

    const loadData = useCallback(async () => {
        const provider = selectedProvider;
        const model = selectedModel;
        const user = selectedUser;
        const scenario = selectedScenario;
        const seq = ++requestSeq.current;
        try {
            const config = TIME_RANGE_CONFIG[timeRange];
            const params = buildTimeParams(provider, model, user, scenario, timeRange);

            const [statsResult, timeSeriesResult] = await Promise.all([
                // limit is the server-side max (1000): the stat-card totals are
                // summed from these groups, so a low limit silently under-counts.
                scopedUsage.stats({ ...params, group_by: 'model', limit: 1000 }),
                scopedUsage.timeSeries({ ...params, interval: config.interval }),
            ]);

            // A newer request was issued while this one was in flight —
            // discard the stale response instead of overwriting fresh data.
            if (seq !== requestSeq.current) {
                return;
            }

            if (statsResult?.data) {
                const rows: AggregatedStat[] = statsResult.data;
                setStats(rows);
                // Keep sibling options available while a provider or model is selected.
                if (provider === 'all') {
                    setProviderUuidsInData(new Set(rows.flatMap(row => row.provider_uuid ? [row.provider_uuid] : [])));
                }
                if (model === 'all') setModelOptions(modelsByUsage(rows));
            }
            if (timeSeriesResult?.data) {
                setTimeSeries(timeSeriesResult.data);
            }

            // Store the records query params for the requests view
            setRecordsParams({ start_time: params.start_time, end_time: params.end_time, provider, model, user, scenario });
        } catch (error) {
            console.error('Failed to load dashboard data:', error);
        } finally {
            if (seq === requestSeq.current) {
                setLoading(false);
                setRefreshing(false);
            }
        }
    }, [buildTimeParams, selectedProvider, selectedModel, selectedUser, selectedScenario, timeRange]);

    useEffect(() => {
        loadFilterOptions();
    }, [loadFilterOptions]);

    useEffect(() => {
        void loadData();
    }, [loadData]);

    // Agents with usage in this range. Asked for on its own, over the time
    // range only: deriving it from the filtered stats would shrink the list
    // to the selected agent (same trap as the provider options above). An
    // agent picked from a link stays in the list even if it has no usage in
    // this range, so the select never shows a value it doesn't offer.
    const scenarioSeq = useRef(0);
    const loadScenarioOptions = useCallback(async () => {
        const seq = ++scenarioSeq.current;
        const { start_time, end_time } = buildTimeParams('all', 'all', 'all', 'all', timeRange);
        try {
            const result: any = await api.getUsageStats({ start_time, end_time, group_by: 'scenario', limit: 1000 });
            if (seq !== scenarioSeq.current || !Array.isArray(result?.data)) return;
            setScenarioOptions(
                result.data
                    .map((row: any) => ({ scenario: row.scenario || row.key || '', requests: row.request_count || 0 }))
                    .filter((o: ScenarioOption) => o.scenario !== '')
                    .sort((a: ScenarioOption, b: ScenarioOption) => b.requests - a.requests),
            );
        } catch (error) {
            console.error('Failed to load agent options:', error);
        }
    }, [buildTimeParams, timeRange]);
    useEffect(() => { void loadScenarioOptions(); }, [loadScenarioOptions]);

    const refreshUsage = () => {
        setHeatmapRefresh(n => n + 1);
        return loadData();
    };
    useAutoRefresh(autoRefresh && !loading && !refreshing, refreshUsage, { intervalMs: 60_000, restartKey: loadData });

    const handleRefresh = () => {
        setRefreshing(true);
        loadFilterOptions(true);
        void loadScenarioOptions();
        void refreshUsage();
    };

    const groupedProviderOptions = useMemo<ProviderOptionGroup[]>(() => {
        const authTypeLabel = (authType: string): string => {
            switch (authType) {
                case 'oauth': return 'OAuth';
                case 'api_key': return t('dashboard.overview.authType.apiKey', { defaultValue: 'API Key' });
                case 'bearer_token': return t('dashboard.overview.authType.bearerToken', { defaultValue: 'Bearer Token' });
                case 'basic_auth': return t('dashboard.overview.authType.basicAuth', { defaultValue: 'Basic Auth' });
                case 'vmodel': return t('dashboard.overview.authType.vmodel', { defaultValue: 'Virtual Model' });
                case 'infer': return 'Infer';
                default: return authType || t('dashboard.overview.authType.other', { defaultValue: 'Other' });
            }
        };

        const AUTH_TYPE_ORDER = ['infer', 'oauth', 'api_key', 'bearer_token', 'basic_auth', 'vmodel'];

        const groups: Record<string, Provider[]> = {};
        providers
            .filter(p => providerUuidsInData.has(p.uuid))  // Only include providers in current data
            .forEach((p) => {
                const authType = p.auth_type || 'api_key';
                if (!groups[authType]) groups[authType] = [];
                groups[authType].push(p);
            });
        // Sort providers within each group by name
        Object.values(groups).forEach((list) => list.sort((a, b) => a.name.localeCompare(b.name)));

        // Return in predefined order, skip empty groups
        return AUTH_TYPE_ORDER
            .filter((t) => groups[t]?.length)
            .map((authType) => ({
                authType,
                label: authTypeLabel(authType),
                providers: groups[authType],
            }));
    }, [providers, providerUuidsInData, t]);

    const hasActiveFilters = selectedProvider !== 'all' || selectedModel !== 'all' || selectedUser !== 'all' || selectedScenario !== 'all';

    // Owner label is rendered through t() so a live language switch updates it;
    // sharing-key labels carry their own display name instead.
    const identityLabel = (identity: UsageIdentity): string =>
        identity.type === 'owner'
            ? t('dashboard.overview.mainAccount', { defaultValue: 'Main account' })
            : usageAccountLabel(identity.label, identity.teamId, teams);

    // The account column of the request table: a key's name (with its Team), or
    // the shortened id of a key that no longer exists.
    const accountLabel = (userId: string, recordedTeamId?: string): string => {
        const identity = usageIdentities.find((i) => i.userId === userId);
        const label = identity?.type === 'owner'
            ? identityLabel(identity)
            : identity?.label ?? shortenUserId(userId);
        return usageAccountLabel(label, recordedTeamId, teams);
    };

    const scopedUserId = identityQuery(selectedUser).user_id;
    const selectedIdentity = usageIdentities.find((i) => i.userId === scopedUserId);
    const scopedTeamId = teamScopeId(selectedUser);
    const selectedIdentityLabel = selectedUser === 'all'
        ? t('dashboard.overview.allIdentities', { defaultValue: 'All accounts' })
        : scopedTeamId && scopedUserId
            ? usageAccountLabel(selectedIdentity?.label ?? shortenUserId(scopedUserId), scopedTeamId, teams)
        : scopedTeamId
            ? t('dashboard.overview.scopeTeam', { team: teams.find((team) => team.id === scopedTeamId)?.name ?? scopedTeamId })
        : selectedIdentity
            ? identityLabel(selectedIdentity)
            : shortenUserId(selectedUser);

    const handleClearFilters = () => {
        setSelectedProvider('all');
        setSelectedModel('all');
        setSelectedUser('all');
        setSelectedScenario('all');
    };

    return {
        // load state
        loading,
        refreshing,
        autoRefresh,
        setAutoRefresh,
        handleRefresh,
        // data
        stats,
        timeSeries,
        recordsParams,
        heatmapRefresh,
        // filters
        selectedProvider,
        setSelectedProvider,
        selectedModel,
        setSelectedModel,
        selectedUser,
        setSelectedUser,
        selectedScenario,
        setSelectedScenario,
        scenarioOptions,
        hasActiveFilters,
        handleClearFilters,
        // filter options
        groupedProviderOptions,
        modelOptions,
        usageIdentities,
        selectedIdentityLabel,
        accountLabel,
    };
}
