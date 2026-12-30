import { useCallback, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import ErrorState from '@tingly/ui/components/ErrorState';
import {
    Alert,
    Box,
    Button,
    CircularProgress,
    Grid,
    IconButton,
    Paper,
    Skeleton,
    ToggleButton,
    ToggleButtonGroup,
    Tooltip,
} from '@mui/material';
import { ArrowForward, Refresh } from '@/components/icons';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { visuallyHidden } from '../visuallyHidden';
import { getCacheHitRateColor, formatCacheBreakdown, hasCacheWrites, getErrorRateColor } from '../chartStyles';
import { formatNumber } from '@/utils/formatNumber';
import StatCard from '../StatCard';
import { getUsageMetricColumns } from '../usageMetricColumns';
import { computeUsageSummary, useRosterAxis } from '../RosterAxis';
import type { AggregatedStat } from '../ServiceStatsTable';
import type { SortField } from '../RosterAxis';
import type { UsageMetricLabels } from '../usageMetricColumns';
import RosterTable from './RosterTable';
import RosterDetailSection from './RosterDetailSection';
import { useUserUsageData } from './useUserUsageData';
import {
    getModelKey,
    getProviderKey,
    accountKey,
    accountName,
    accountSearchText,
    modelName,
    modelSearchText,
    providerName,
    providerSearchText,
    fetchModelsForAccount,
    fetchAccountsForModel,
    fetchAccountsForProvider,
} from './userUsageModel';
import type { TimeRange, ViewMode, UserUsageRow, TeamUsageRow, PrimaryColumn } from './userUsageModel';
import { radius } from '@tingly/ui/theme/radius';
import { Link as RouterLink, Navigate, useNavigate, useParams, useSearchParams } from 'react-router-dom';
import TimeRangeControl, { TOOLBAR_CONTROL_HEIGHT } from '@tingly/ui/components/TimeRangeControl';
import { USAGE_MORE_RANGES, USAGE_PRESET_RANGES, usageRangeOption } from '../usageRanges';
import { TIME_RANGE_CONFIG } from '../useDashboardData';
import { useLocalTeams, useTeamContext } from '@/contexts/TeamContext';
import { teamScopeValue } from '../identityScope';

const UserUsageSkeleton = () => (
    <Box sx={{ display: 'flex', flexDirection: 'column', gap: 3 }}>
        <Skeleton variant="rounded" height={72} />
        <Grid container spacing={2}>
            {Array.from({ length: 5 }).map((_, index) => (
                <Grid key={index} size={{ xs: 6, sm: 4, md: 2.4 }}>
                    <Skeleton variant="rounded" height={118} />
                </Grid>
            ))}
        </Grid>
        <Grid container spacing={2}>
            <Grid size={{ xs: 12, lg: 7, xl: 5 }}><Skeleton variant="rounded" height={520} /></Grid>
            <Grid size={{ xs: 12, lg: 5, xl: 7 }}><Skeleton variant="rounded" height={520} /></Grid>
        </Grid>
    </Box>
);

export default function UserUsagePage() {
    const { teamId } = useParams();
    const { loading, error, refresh } = useTeamContext();
    const teams = useLocalTeams();
    const { t } = useTranslation();
    const [params] = useSearchParams();
    if (loading && !teams.length) return <UserUsageSkeleton />;
    if (error) return <ErrorState retrying={loading} onRetry={() => void refresh()} retryLabel={t('health.retry', { defaultValue: 'Retry' })}>{error}</ErrorState>;
    if (teamId && !teams.some(team => team.id === teamId)) {
        if (loading) return <UserUsageSkeleton />;
        return <Navigate replace to={{ pathname: '/dashboard/users', search: params.toString() }} />;
    }
    // Drop the previous roster, selection and in-flight detail on scope changes.
    return <UsageScope key={teamId ?? ''} teamId={teamId} />;
}

function UsageScope({ teamId }: { teamId?: string }) {
    const { t } = useTranslation();
    const navigate = useNavigate();
    const [params, setParams] = useSearchParams();
    const requested = params.get('range') as TimeRange;
    const range = Object.hasOwn(TIME_RANGE_CONFIG, requested) ? requested : 'today';
    const view = params.get('view');
    const viewMode: ViewMode = view === 'model' || view === 'provider' || (view === 'team' && !teamId) ? view : 'account';
    const setViewMode = (mode: ViewMode) => {
        const next = new URLSearchParams(params);
        if (mode === 'account') next.delete('view');
        else next.set('view', mode);
        setParams(next);
    };
    const setRange = (value: TimeRange) => setParams({ ...Object.fromEntries(params), range: value });
    const [rowsPerPage, setRowsPerPage] = useState(10);
    const detailPanelRef = useRef<HTMLDivElement>(null);
    const teams = useLocalTeams();

    const {
        loadRosters,
        rows,
        teamRoster,
        modelRoster,
        providerRoster,
        loading,
        refreshing,
        error,
        accountDisplayName,
    } = useUserUsageData(range, teamId);

    // Each axis owns its own search/sort/pagination/selection/detail-load
    // lifecycle via the shared hook — see features/dashboard/RosterAxis.tsx.
    // Team rows drill into a scoped page instead of loading another detail table.
    const teamAxis = useRosterAxis<TeamUsageRow, AggregatedStat, TimeRange>({
        roster: teamRoster,
        getKey: row => row.key,
        nameOf: row => row.name,
        searchText: row => [row.name, row.key],
        rowsPerPage, range, enabled: false, loadDetail: async () => [],
    });
    const accountAxis = useRosterAxis<UserUsageRow, AggregatedStat, TimeRange>({
        roster: rows,
        getKey: accountKey,
        nameOf: accountName,
        searchText: accountSearchText,
        rowsPerPage,
        range,
        loadDetail: useCallback((row: UserUsageRow | undefined, value: TimeRange) =>
            fetchModelsForAccount(row, value, teamId), [teamId]),
        enabled: viewMode === 'account',
    });
    const modelAxis = useRosterAxis<AggregatedStat, AggregatedStat, TimeRange>({
        roster: modelRoster,
        getKey: getModelKey,
        nameOf: modelName,
        searchText: modelSearchText,
        rowsPerPage,
        range,
        loadDetail: useCallback((row: AggregatedStat | undefined, value: TimeRange) =>
            fetchAccountsForModel(row, value, teamId), [teamId]),
        enabled: viewMode === 'model',
    });
    const providerAxis = useRosterAxis<AggregatedStat, AggregatedStat, TimeRange>({
        roster: providerRoster,
        getKey: getProviderKey,
        nameOf: providerName,
        searchText: providerSearchText,
        rowsPerPage,
        range,
        loadDetail: useCallback((row: AggregatedStat | undefined, value: TimeRange) =>
            fetchAccountsForProvider(row, value, teamId), [teamId]),
        enabled: viewMode === 'provider',
    });
    // Fields common to every axis (search/sort/page/handleSort/detailLoading)
    // are safe to read off this union without a three-way ternary at every
    // use site; axis-specific fields (selected/pagedRows/detail) are read
    // off the specific axis in the branch that renders them.
    const activeAxis = viewMode === 'team' ? teamAxis : viewMode === 'account' ? accountAxis : viewMode === 'model' ? modelAxis : providerAxis;

    const selectedUser = accountAxis.selected;
    const selectedModel = modelAxis.selected;
    const selectedProvider = providerAxis.selected;
    const detailSubject = viewMode === 'account'
        ? selectedUser
        : viewMode === 'model'
        ? selectedModel
        : selectedProvider;

    // Single pass over the active axis' rows for every summary aggregate.
    const summary = useMemo(() => {
        const source = viewMode === 'team' ? teamRoster : viewMode === 'account' ? rows : viewMode === 'model' ? modelRoster : providerRoster;
        return computeUsageSummary(source);
    }, [rows, teamRoster, modelRoster, providerRoster, viewMode]);
    const {
        tokens: totalTokens,
        inputTokens: totalInputTokens,
        outputTokens: totalOutputTokens,
        cacheTokens: totalCacheTokens,
        cacheWriteTokens: totalCacheWriteTokens,
        requests: totalRequests,
        errors: totalErrors,
        cacheHitRate,
        errorRate,
    } = summary;
    const activeAccounts = useMemo(() => rows.filter((row) => row.request_count > 0).length, [rows]);
    const providerCount = useMemo(
        () => new Set(modelRoster.map((row) => row.provider_uuid || row.provider_name || row.key)).size,
        [modelRoster],
    );
    const showAccountCacheWrite = hasCacheWrites(rows);
    const showModelRosterCacheWrite = hasCacheWrites(modelRoster);
    const showProviderRosterCacheWrite = hasCacheWrites(providerRoster);

    const primarySummaryItem = viewMode === 'team'
        ? {
            label: t('dashboard.userUsage.activeTeams'),
            value: String(teamRoster.filter(row => row.key && row.request_count > 0).length),
            hint: t('dashboard.userUsage.teamCount', { count: teams.length }),
            color: 'secondary' as const,
        }
        : viewMode === 'account'
        ? {
            label: t('dashboard.userUsage.registeredUsers', { defaultValue: 'Registered users' }),
            value: String(rows.filter(row => row.key_id).length),
            hint: t('dashboard.userUsage.activeUsers', {
                count: activeAccounts,
                defaultValue: `${activeAccounts} active in this period`,
            }),
            color: 'secondary' as const,
        }
        : viewMode === 'model'
        ? {
            label: t('dashboard.userUsage.modelsUsed', { defaultValue: 'Models used' }),
            value: String(modelRoster.length),
            hint: t('dashboard.userUsage.acrossProviders', {
                count: providerCount,
                defaultValue: `Across ${providerCount} provider${providerCount === 1 ? '' : 's'}`,
            }),
            color: 'secondary' as const,
        }
        : {
            label: t('dashboard.userUsage.providersUsed', { defaultValue: 'Providers used' }),
            value: String(providerRoster.length),
            hint: t('dashboard.userUsage.acrossModels', {
                count: modelRoster.length,
                defaultValue: `Across ${modelRoster.length} model${modelRoster.length === 1 ? '' : 's'}`,
            }),
            color: 'secondary' as const,
        };
    const summaryItems = [
        primarySummaryItem,
        {
            label: t('dashboard.userUsage.totalTokens', { defaultValue: 'Total tokens' }),
            value: formatNumber(totalTokens),
            hint: t('dashboard.userUsage.tokenBreakdown', {
                cache: formatNumber(totalCacheTokens),
                input: formatNumber(totalInputTokens),
                output: formatNumber(totalOutputTokens),
                defaultValue: `Cache: ${formatNumber(totalCacheTokens)} · Input: ${formatNumber(totalInputTokens)} · Output: ${formatNumber(totalOutputTokens)}`,
            }),
            color: 'secondary' as const,
        },
        {
            label: t('dashboard.userUsage.cacheHitRate', { defaultValue: 'Cache hit rate' }),
            value: `${cacheHitRate.toFixed(1)}%`,
            // Already a fully composed string; wrapping it in t() would be an
            // identity call against a key that does not exist.
            hint: formatCacheBreakdown(totalCacheTokens, totalCacheWriteTokens, formatNumber),
            statusDot: true,
            color: getCacheHitRateColor(cacheHitRate),
        },
        {
            label: t('dashboard.userUsage.requests', { defaultValue: 'Requests' }),
            value: formatNumber(totalRequests),
            hint: t('dashboard.userUsage.averagePerUser', {
                value: activeAccounts ? formatNumber(Math.round(totalRequests / activeAccounts)) : '0',
                defaultValue: `${activeAccounts ? formatNumber(Math.round(totalRequests / activeAccounts)) : '0'} per active user`,
            }),
            color: 'secondary' as const,
        },
        {
            label: t('dashboard.userUsage.errors', { defaultValue: 'Errors' }),
            value: formatNumber(totalErrors),
            hint: `${errorRate.toFixed(1)}%`,
            statusDot: true,
            color: getErrorRateColor(errorRate),
        },
    ];

    const usageMetricLabels: UsageMetricLabels = {
        requests: t('dashboard.userUsage.requests', { defaultValue: 'Requests' }),
        total: t('dashboard.userUsage.total', { defaultValue: 'Total' }),
        cacheRead: t('dashboard.userUsage.cacheRead', { defaultValue: 'Cache Read' }),
        cacheWrite: t('dashboard.userUsage.cacheWrite', { defaultValue: 'Cache Write' }),
        cacheHit: t('dashboard.userUsage.cacheHit', { defaultValue: 'Cache Hit' }),
        input: t('dashboard.userUsage.input', { defaultValue: 'Input' }),
        output: t('dashboard.userUsage.output', { defaultValue: 'Output' }),
        reasoning: t('dashboard.userUsage.reasoning', { defaultValue: 'Reasoning' }),
        errorRate: t('dashboard.userUsage.errorRate', { defaultValue: 'Error rate' }),
    };
    const metricColumns = (showCacheWrite: boolean): PrimaryColumn[] => getUsageMetricColumns({
        showTotal: true,
        showCacheWrite,
    }, usageMetricLabels).map((column) => ({
        kind: 'sort' as const,
        field: column.key as SortField,
        label: column.label,
        align: 'right' as const,
        defaultDir: 'desc' as const,
    }));
    const accountColumns: PrimaryColumn[] = [
        { kind: 'sort', field: 'name', label: t('dashboard.userUsage.user', { defaultValue: 'User' }), defaultDir: 'asc' },
        ...metricColumns(showAccountCacheWrite),
    ];
    const modelColumns: PrimaryColumn[] = [
        { kind: 'label', label: t('dashboard.userUsage.provider', { defaultValue: 'Provider' }) },
        { kind: 'sort', field: 'name', label: t('dashboard.userUsage.model', { defaultValue: 'Model' }), defaultDir: 'asc' },
        ...metricColumns(showModelRosterCacheWrite),
    ];
    const providerColumns: PrimaryColumn[] = [
        { kind: 'sort', field: 'name', label: t('dashboard.userUsage.provider', { defaultValue: 'Provider' }), defaultDir: 'asc' },
        ...metricColumns(showProviderRosterCacheWrite),
    ];
    const teamColumns: PrimaryColumn[] = [
        { kind: 'sort', field: 'name', label: t('dashboard.userUsage.team'), defaultDir: 'asc' },
        ...metricColumns(showAccountCacheWrite),
    ];
    const primaryColumns = viewMode === 'team' ? teamColumns : viewMode === 'account' ? accountColumns : viewMode === 'model' ? modelColumns : providerColumns;

    const scrollDetailIntoView = () => {
        requestAnimationFrame(() => {
            detailPanelRef.current?.scrollIntoView({ behavior: 'smooth', block: 'start' });
        });
    };

    // This page answers "who used it"; the requests behind an account live in
    // the Usage dashboard, scoped to that key or to its whole Team.
    const selectedTeam = viewMode === 'account' && selectedUser?.team_id
        ? teams.find((team) => team.id === selectedUser.team_id)
        : undefined;
    const requestsLink = (scope: string) =>
        `/dashboard/${range}?user=${encodeURIComponent(scope)}&view=requests`;
    const detailActions = viewMode === 'account' && selectedUser ? (
        <>
            {selectedTeam && (
                <Button size="small" component={RouterLink} to={requestsLink(teamScopeValue(selectedTeam.id))}>
                    {t('dashboard.overview.scopeTeam', { team: selectedTeam.name })}
                </Button>
            )}
            <Button size="small" variant="outlined" endIcon={<ArrowForward />} component={RouterLink} to={requestsLink(teamId ? teamScopeValue(teamId, selectedUser.user_id) : selectedUser.user_id)}>
                {t('dashboard.overview.viewRequests', { defaultValue: 'View requests' })}
            </Button>
        </>
    ) : undefined;

    if (loading) return <UserUsageSkeleton />;

    return (
        <Box sx={{ display: 'flex', flexDirection: 'column', gap: 3 }}>
            {/* Same shape as the Usage page: no second title (the sidebar says where
                you are), one bordered toolbar with the range and refresh. */}
            <Box component="h1" sx={visuallyHidden}>
                {t('dashboard.userUsage.title', { defaultValue: 'Team usage' })}
            </Box>
            <Paper variant="outlined" sx={{ px: 1.5, py: 1, borderRadius: radius.card, display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 1.5 }}>
                    <ToggleButtonGroup
                            size="small"
                            exclusive
                            value={viewMode}
                            onChange={(_, value: ViewMode | null) => value && setViewMode(value)}
                            aria-label={t('dashboard.userUsage.viewMode', { defaultValue: 'View' })}
                            sx={{
                                minHeight: TOOLBAR_CONTROL_HEIGHT,
                                maxWidth: '100%',
                                overflowX: 'auto',
                                '& .MuiToggleButton-root': {
                                    whiteSpace: 'nowrap',
                                    px: { xs: 1, sm: 1.5 },
                                    py: 0.25,
                                    fontSize: fontSizes.md,
                                    textTransform: 'none',
                                },
                            }}
                        >
                            <ToggleButton value="account">
                                {t('dashboard.userUsage.byAccount', { defaultValue: 'By account' })}
                            </ToggleButton>
                            {!teamId && <ToggleButton value="team">{t('dashboard.userUsage.byTeam')}</ToggleButton>}
                            <ToggleButton value="model">
                                {t('dashboard.userUsage.byModel', { defaultValue: 'By model' })}
                            </ToggleButton>
                            <ToggleButton value="provider">
                                {t('dashboard.userUsage.byProvider', { defaultValue: 'By provider' })}
                            </ToggleButton>
                        </ToggleButtonGroup>
                <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
                        <TimeRangeControl
                            value={range}
                            onChange={setRange}
                            ariaLabel={t('dashboard.userUsage.timeRange', { defaultValue: 'Time range' })}
                            moreLabel={t('dashboard.overview.rangeMore', { defaultValue: 'More' })}
                            presets={USAGE_PRESET_RANGES.map((value) => usageRangeOption(t, value))}
                            more={USAGE_MORE_RANGES.map((value) => usageRangeOption(t, value))}
                        />
                        <Tooltip title={t('common.refresh', { defaultValue: 'Refresh' })}>
                            <span>
                                <IconButton
                                    onClick={() => loadRosters(range, true)}
                                    disabled={refreshing}
                                    aria-label={t('common.refresh', { defaultValue: 'Refresh' })}
                                >
                                    {refreshing ? <CircularProgress size={20} /> : <Refresh />}
                                </IconButton>
                            </span>
                        </Tooltip>
                </Box>
            </Paper>

            {error && <Alert severity="error">{error}</Alert>}

            <Grid container spacing={{ xs: 1.5, sm: 2 }}>
                {summaryItems.map((item) => (
                    <Grid key={item.label} size={{ xs: 6, sm: 4, md: 2.4 }}>
                        <StatCard
                            title={item.label}
                            value={item.value}
                            subtitle={item.hint}
                            statusDot={'statusDot' in item && item.statusDot}
                            color={item.color}
                        />
                    </Grid>
                ))}
            </Grid>

            {/* Roster table, full width — the ranked Top list that used to sit
                beside it duplicated the table's own rows (same data, same
                default total-desc order); the unique share % is now a column
                on the table itself. */}
            <Grid container spacing={2} sx={{ alignItems: 'stretch' }}>
                <Grid size={{ xs: 12 }} sx={{ display: 'flex', minWidth: 0 }}>
                    <RosterTable
                        viewMode={viewMode}
                        onViewModeChange={setViewMode}
                        activeAxis={activeAxis}
                        primaryColumns={primaryColumns}
                        showCacheWrite={viewMode === 'account' || viewMode === 'team'
                            ? showAccountCacheWrite
                            : viewMode === 'model'
                            ? showModelRosterCacheWrite
                            : showProviderRosterCacheWrite}
                        rowsPerPage={rowsPerPage}
                        onRowsPerPageChange={(newRowsPerPage) => {
                            setRowsPerPage(newRowsPerPage);
                            teamAxis.setPage(0);
                            accountAxis.setPage(0);
                            modelAxis.setPage(0);
                            providerAxis.setPage(0);
                        }}
                        onSelectRow={(key) => {
                            if (viewMode === 'team') {
                                navigate(`/dashboard/users/${encodeURIComponent(key)}?range=${range}`);
                                return;
                            }
                            activeAxis.setSelectedKey(key);
                            scrollDetailIntoView();
                        }}
                    />
                </Grid>
            </Grid>

            {viewMode !== 'team' && <RosterDetailSection
                panelRef={detailPanelRef}
                viewMode={viewMode}
                detailSubject={detailSubject}
                activeAxis={activeAxis}
                selectedUser={selectedUser}
                selectedModel={selectedModel}
                selectedProvider={selectedProvider}
                usageMetricLabels={usageMetricLabels}
                accountDisplayName={accountDisplayName}
                headerActions={detailActions}
            />}
        </Box>
    );
}
