import { useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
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
import { visuallyHidden } from '@/components/dashboard/visuallyHidden';
import {
    formatNumber,
    StatCard,
    getCacheHitRateColor,
    formatCacheBreakdown,
    hasCacheWrites,
    getErrorRateColor,
    getUsageMetricColumns,
    computeUsageSummary,
    useRosterAxis,
} from '@/components/dashboard';
import type { AggregatedStat, SortField, UsageMetricLabels } from '@/components/dashboard';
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
import type { TimeRange, ViewMode, UserUsageRow, PrimaryColumn } from './userUsageModel';
import { radius } from '@tingly/ui/theme/radius';
import { Link as RouterLink } from 'react-router-dom';
import TimeRangeControl, { TOOLBAR_CONTROL_HEIGHT } from '@/components/TimeRangeControl';
import { USAGE_MORE_RANGES, USAGE_PRESET_RANGES, usageRangeOption } from '@/components/dashboard/usageRanges';
import { useTeamContext } from '@/contexts/TeamContext';
import { teamScopeValue } from '@/features/dashboard/identityScope';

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
    const { t } = useTranslation();
    const [range, setRange] = useState<TimeRange>('today');
    const [viewMode, setViewMode] = useState<ViewMode>('account');
    const [rowsPerPage, setRowsPerPage] = useState(10);
    const detailPanelRef = useRef<HTMLDivElement>(null);
    const { teams } = useTeamContext();

    const {
        loadRosters,
        rows,
        modelRoster,
        providerRoster,
        loading,
        refreshing,
        error,
        accountDisplayName,
    } = useUserUsageData(range);

    // Each axis owns its own search/sort/pagination/selection/detail-load
    // lifecycle via the shared hook — see components/dashboard/RosterAxis.tsx.
    // All three run unconditionally (fixed hook-call count), but only the axis
    // on screen loads its detail; the others load it when first shown.
    const accountAxis = useRosterAxis<UserUsageRow, AggregatedStat, TimeRange>({
        roster: rows,
        getKey: accountKey,
        nameOf: accountName,
        searchText: accountSearchText,
        rowsPerPage,
        range,
        loadDetail: fetchModelsForAccount,
        enabled: viewMode === 'account',
    });
    const modelAxis = useRosterAxis<AggregatedStat, AggregatedStat, TimeRange>({
        roster: modelRoster,
        getKey: getModelKey,
        nameOf: modelName,
        searchText: modelSearchText,
        rowsPerPage,
        range,
        loadDetail: fetchAccountsForModel,
        enabled: viewMode === 'model',
    });
    const providerAxis = useRosterAxis<AggregatedStat, AggregatedStat, TimeRange>({
        roster: providerRoster,
        getKey: getProviderKey,
        nameOf: providerName,
        searchText: providerSearchText,
        rowsPerPage,
        range,
        loadDetail: fetchAccountsForProvider,
        enabled: viewMode === 'provider',
    });
    // Fields common to every axis (search/sort/page/handleSort/detailLoading)
    // are safe to read off this union without a three-way ternary at every
    // use site; axis-specific fields (selected/pagedRows/detail) are read
    // off the specific axis in the branch that renders them.
    const activeAxis = viewMode === 'account' ? accountAxis : viewMode === 'model' ? modelAxis : providerAxis;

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
        const source = viewMode === 'account' ? rows : viewMode === 'model' ? modelRoster : providerRoster;
        return computeUsageSummary(source);
    }, [rows, modelRoster, providerRoster, viewMode]);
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

    const primarySummaryItem = viewMode === 'account'
        ? {
            label: t('dashboard.userUsage.registeredUsers', { defaultValue: 'Registered users' }),
            value: String(rows.length),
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
    const primaryColumns = viewMode === 'account' ? accountColumns : viewMode === 'model' ? modelColumns : providerColumns;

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
            <Button size="small" variant="outlined" endIcon={<ArrowForward />} component={RouterLink} to={requestsLink(selectedUser.user_id)}>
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
                                height: TOOLBAR_CONTROL_HEIGHT,
                                '& .MuiToggleButton-root': {
                                    px: 1.5,
                                    py: 0.25,
                                    fontSize: fontSizes.md,
                                    textTransform: 'none',
                                },
                            }}
                        >
                            <ToggleButton value="account">
                                {t('dashboard.userUsage.byAccount', { defaultValue: 'By account' })}
                            </ToggleButton>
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
                        showCacheWrite={viewMode === 'account'
                            ? showAccountCacheWrite
                            : viewMode === 'model'
                            ? showModelRosterCacheWrite
                            : showProviderRosterCacheWrite}
                        rowsPerPage={rowsPerPage}
                        onRowsPerPageChange={(newRowsPerPage) => {
                            setRowsPerPage(newRowsPerPage);
                            accountAxis.setPage(0);
                            modelAxis.setPage(0);
                            providerAxis.setPage(0);
                        }}
                        onSelectRow={(key) => { activeAxis.setSelectedKey(key); scrollDetailIntoView(); }}
                    />
                </Grid>
            </Grid>

            <RosterDetailSection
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
            />
        </Box>
    );
}
